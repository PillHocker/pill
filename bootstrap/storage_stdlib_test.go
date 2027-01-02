package main

import (
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runMilestone2Targets(t *testing.T, pillc, root, srcPath string) string {
	t.Helper()
	dir := filepath.Dir(srcPath)
	base := strings.TrimSuffix(filepath.Base(srcPath), ".pill")

	runPillc := func(args ...string) ([]byte, error) {
		c := exec.Command(pillc, args...)
		c.Dir = root
		return c.CombinedOutput()
	}

	winExe := filepath.Join(dir, base+"_win.exe")
	if out, err := runPillc("build", srcPath, "-o", winExe); err != nil {
		t.Fatalf("win build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win run failed: %v\n%s", err, out)
	}

	winChk := filepath.Join(dir, base+"_chk.exe")
	if out, err := runPillc("build", "--check-memory", srcPath, "-o", winChk); err != nil {
		t.Fatalf("win --check-memory build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win --check-memory run failed: %v\n%s", err, out)
	}

	linBin := ""
	if wslAvailable() {
		linBin = filepath.Join(dir, base+"_linux")
		if out, err := runPillc("build", "--target=linux", srcPath, "-o", linBin); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exit=%d\n%s", rc, out)
		}
	} else {
		t.Logf("WSL unavailable; skipping Linux run for %s", base)
	}
	return linBin
}

func TestMilestone2Crc32cAndWireWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	tbl := crc32.MakeTable(crc32.Castagnoli)
	payload := make([]byte, 200)
	for i := range payload {
		payload[i] = byte((i*53 + 19) & 255)
	}
	wantFull := crc32.Checksum(payload, tbl)

	src := fmt.Sprintf(`
import std.crypto.crc32c { * }
import std.io.wire { * }

fn bytes_lt(a: *u8, b: *u8, n: usize) -> bool {
    unsafe {
        var i: usize = 0
        while i < n {
            if a[i] < b[i] { return true }
            if a[i] > b[i] { return false }
            i += 1
        }
    }
    return false
}

fn check_streaming(buf: *u8, len: u64, want: u32) -> i32 {
    let whole = crc32c_bytes(buf, len)
    if whole != want { return 1 }
    let masked = crc32c_mask(whole)
    if masked == whole { return 2 }
    if crc32c_unmask(masked) != whole { return 3 }

    // Split at arbitrary chunk sizes to exercise head-align, 4x unroll, 8B, and tail loops.
    var s: u64 = 1
    while s <= 65 {
        var acc = crc32c_init()
        var pos: u64 = 0
        while pos < len {
            var take = s
            if take > len - pos { take = len - pos }
            unsafe {
                acc = crc32c_update(acc, ((buf as usize) + usize(pos)) as *u8, take)
            }
            pos += take
        }
        if crc32c_finish(acc) != want { return 4 }
        s += 1
    }
    return 0
}

fn main() -> i32 {
    var big: [u8; 216] = [0; 216]
    var shift: usize = 0
    while shift < 8 {
        var i: usize = 0
        while i < 200 {
            big[shift + i] = u8((i * 53 + 19) & 255)
            i += 1
        }
        unsafe {
            let r = check_streaming(&big[shift], 200, 0x%08X)
            if r != 0 { return r + i32(shift * 10) }
        }
        shift += 1
    }

    // Endian LE/BE round-trips + big-endian sort order.
    var scratch: [u8; 64] = [0; 64]
    unsafe {
        write_u16_le(&scratch[0], 0xBEEF)
        if read_u16_le(&scratch[0]) != 0xBEEF { return 101 }
        if read_u16_be(&scratch[0]) != 0xEFBE { return 102 }

        write_u32_le(&scratch[0], 0x12345678)
        if read_u32_le(&scratch[0]) != 0x12345678 { return 103 }
        if read_u32_be(&scratch[0]) != 0x78563412 { return 104 }

        write_u64_le(&scratch[0], 0x0102030405060708)
        if read_u64_le(&scratch[0]) != 0x0102030405060708 { return 105 }
        if read_u64_be(&scratch[0]) != 0x0807060504030201 { return 106 }

        var ka: [u8; 8] = [0; 8]
        var kb: [u8; 8] = [0; 8]
        let vals: [u64; 9] = [0, 1, 255, 256, 65535, 65536, 0x7FFFFFFF, 0x80000000, 0xFFFFFFFFFFFFFFFF]
        var vi: usize = 0
        while vi + 1 < 9 {
            write_u64_be(&ka[0], vals[vi])
            write_u64_be(&kb[0], vals[vi + 1])
            if not bytes_lt(&ka[0], &kb[0], 8) { return 110 + i32(vi) }
            if read_u64_be(&ka[0]) != vals[vi] { return 120 + i32(vi) }
            vi += 1
        }
        if read_u64_be(&kb[0]) != 0xFFFFFFFFFFFFFFFF { return 129 }

        // Varint round-trips & malformed rejection.
        let vvals: [u64; 8] = [0, 1, 127, 128, 16383, 16384, 0xFFFFFFFF, 0xFFFFFFFFFFFFFFFF]
        var wi: usize = 0
        while wi < 8 {
            let n = encode_varint_u64(&scratch[0], 16, vvals[wi])
            if n <= 0 or u64(n) != varint_u64_len(vvals[wi]) { return 130 + i32(wi) }
            var outv: u64 = 0
            let m = decode_varint_u64(&scratch[0], u64(n), inout outv)
            if m != n or outv != vvals[wi] { return 140 + i32(wi) }
            if n > 1 {
                if decode_varint_u64(&scratch[0], u64(n - 1), inout outv) != -1 { return 150 + i32(wi) }
            }
            wi += 1
        }
        if encode_varint_u64(&scratch[0], 2, 16384) != -1 { return 160 }
        // 10th byte == 2 overflows u64.
        var ov: [u8; 10] = [0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x02]
        var dummy: u64 = 0
        if decode_varint_u64(&ov[0], 10, inout dummy) != -1 { return 161 }

        // SliceCursor bounds-checked encode/decode.
        var wcur = cursor_from_raw(&scratch[0], 20)
        if not cursor_write_u8(inout wcur, 0x5A) { return 170 }
        if not cursor_write_u16_le(inout wcur, 0x1234) { return 171 }
        if not cursor_write_u32_be(inout wcur, 0xCAFEBABE) { return 172 }
        if not cursor_write_u64_le(inout wcur, 0x1122334455667788) { return 173 }
        if not cursor_write_varint_u64(inout wcur, 300) { return 174 }
        // 17 bytes used; 4-byte write must fail cleanly.
        if cursor_write_u32_le(inout wcur, 1) { return 175 }

        var rcur = cursor_from_raw(&scratch[0], wcur.pos)
        var b0: u8 = 0
        var b16: u16 = 0
        var b32: u32 = 0
        var b64: u64 = 0
        var bv: u64 = 0
        if not cursor_read_u8(inout rcur, inout b0) or b0 != 0x5A { return 176 }
        if not cursor_read_u16_le(inout rcur, inout b16) or b16 != 0x1234 { return 177 }
        if not cursor_read_u32_be(inout rcur, inout b32) or b32 != 0xCAFEBABE { return 178 }
        if not cursor_read_u64_le(inout rcur, inout b64) or b64 != 0x1122334455667788 { return 179 }
        if not cursor_read_varint_u64(inout rcur, inout bv) or bv != 300 { return 180 }
        if cursor_read_u8(inout rcur, inout b0) { return 181 }
    }
    return 0
}
`, wantFull)

	srcPath := filepath.Join(dir, "crc_wire.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone2Targets(t, pillc, root, srcPath)
}

func TestMilestone2BlockDeviceAndPlyDevirtWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	winPath := strings.ReplaceAll(filepath.Join(dir, "pages.db"), "\\", "/")
	linPath := fmt.Sprintf("/tmp/pill_m2_block_%d.db", os.Getpid())

	makeSrc := func(dbPath string) string {
		return fmt.Sprintf(`
import std.core.fs { * }
import std.crypto.crc32c { * }
import std.io.wire { * }
import std.io.block { * }

fn fill_page(p: inout PageBuf, pid: u64) {
    unsafe {
        write_u64_le(&p.data[0], 0x504147454D414749)
        write_u64_le(&p.data[8], pid)
        var i: usize = 20
        while i < 4096 {
            p.data[i] = u8((pid * 31 + u64(i) * 17) & 255)
            i += 1
        }
        let c = crc32c_bytes(&p.data[20], 4076)
        write_u32_le(&p.data[16], c)
    }
}

fn check_page(p: let PageBuf, pid: u64) -> bool {
    unsafe {
        if read_u64_le(&p.data[0]) != 0x504147454D414749 { return false }
        if read_u64_le(&p.data[8]) != pid { return false }
        let want = read_u32_le(&p.data[16])
        return crc32c_bytes(&p.data[20], 4076) == want
    }
}

fn run_write_phase(handle: u64) -> i32 / BlockDevice {
    var buf = page_buf_zero()
    var i: u64 = 0
    while i < 100 {
        let pid = (i * 37) %% 100
        fill_page(inout buf, pid)
        if not io_is_ok(BlockDevice.write_page(handle, pid, buf)) { return 10 }
        i += 1
    }
    if not io_is_ok(BlockDevice.sync(handle)) { return 11 }
    if BlockDevice.num_pages(handle) != 100 { return 12 }
    return 0
}

fn run_lexical_ply(handle: u64) -> i32 {
    return ply BlockDevice(direct_read_page, direct_write_page, direct_sync, direct_num_pages, direct_truncate_pages) {
        var buf = page_buf_zero()
        fill_page(inout buf, 3)
        if not io_is_ok(BlockDevice.write_page(handle, 3, buf)) { 20 }
        else if not io_is_ok(BlockDevice.sync(handle)) { 21 }
        else if not io_is_ok(BlockDevice.read_page(handle, 3, inout buf)) { 22 }
        else if not check_page(buf, 3) { 23 }
        else { 0 }
    }
}

fn main() -> i32 {
    let p = "%s"
    var dev = direct_file_open(p, FILE_RDWR() | FILE_CREAT() | FILE_TRUNC())
    if not dev.is_valid() { return 1 }
    let h = dev.handle()
    let wr = ply BlockDevice(direct_read_page, direct_write_page, direct_sync, direct_num_pages, direct_truncate_pages) {
        run_write_phase(h)
    }
    if wr != 0 { return wr }
    if not io_is_ok(direct_file_close(inout dev)) { return 2 }

    // Reopen read-only and verify all 100 pages + CRC32C.
    var ro = direct_file_open(p, FILE_RDONLY())
    if not ro.is_valid() { return 3 }
    var buf = page_buf_zero()
    var i: u64 = 0
    while i < 100 {
        if not io_is_ok(ro.read_page(i, inout buf)) { return 4 }
        if not check_page(buf, i) { return 5 }
        i += 1
    }
    if ro.num_pages() != 100 { return 6 }
    let _c1 = direct_file_close(inout ro)

    // Reopen RW, exercise lexical ply devirtualized path, truncate to 50, verify Eof at 50.
    var rw = direct_file_open(p, FILE_RDWR())
    if not rw.is_valid() { return 7 }
    let lr = run_lexical_ply(rw.handle())
    if lr != 0 { return lr }
    if not io_is_ok(rw.truncate_pages(50)) { return 8 }
    if rw.num_pages() != 50 { return 9 }
    let e = rw.read_page(50, inout buf)
    if e != IoError.Eof { return 13 }
    let _c2 = direct_file_close(inout rw)
    return 0
}
`, dbPath)
	}

	winSrc := filepath.Join(dir, "block_win.pill")
	if err := os.WriteFile(winSrc, []byte(makeSrc(winPath)), 0644); err != nil {
		t.Fatal(err)
	}
	winExe := filepath.Join(dir, "block_win.exe")
	c := exec.Command(pillc, "build", winSrc, "-o", winExe)
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("win block build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win block run failed: %v\n%s", err, out)
	}

	winChk := filepath.Join(dir, "block_chk.exe")
	cc := exec.Command(pillc, "build", "--check-memory", winSrc, "-o", winChk)
	cc.Dir = root
	if out, err := cc.CombinedOutput(); err != nil {
		t.Fatalf("win block --check-memory build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
		t.Fatalf("win block --check-memory run failed: %v\n%s", err, out)
	}

	// Verify lexical `ply BlockDevice(...)` devirtualizes with zero call_indirect in run_lexical_ply.
	cm := exec.Command(pillc, "mir", winSrc)
	cm.Dir = root
	mirOut, err := cm.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir failed: %v\n%s", err, mirOut)
	}
	inLex := false
	foundLex := false
	for _, line := range strings.Split(string(mirOut), "\n") {
		if strings.HasPrefix(line, "fn ") {
			inLex = strings.Contains(line, "run_lexical_ply")
			if inLex {
				foundLex = true
			}
		}
		if inLex && strings.Contains(line, "call_indirect") {
			t.Fatalf("expected lexical ply in run_lexical_ply to devirtualize (no call_indirect), found: %s", line)
		}
	}
	if !foundLex {
		t.Fatalf("did not find run_lexical_ply in pillc mir output")
	}

	if wslAvailable() {
		t.Cleanup(func() {
			_ = exec.Command("wsl", "bash", "-lc", fmt.Sprintf("rm -f '%s'", linPath)).Run()
		})
		linSrc := filepath.Join(dir, "block_lin.pill")
		if err := os.WriteFile(linSrc, []byte(makeSrc(linPath)), 0644); err != nil {
			t.Fatal(err)
		}
		linBin := filepath.Join(dir, "block_lin")
		cl := exec.Command(pillc, "build", "--target=linux", linSrc, "-o", linBin)
		cl.Dir = root
		if out, err := cl.CombinedOutput(); err != nil {
			t.Fatalf("linux block build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux block run exit=%d\n%s", rc, out)
		}
	} else {
		t.Logf("WSL unavailable; skipping Linux block test")
	}
}

func TestMilestone2SimDiskDstWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.crypto.crc32c { * }
import std.io.wire { * }
import std.io.block { * }
import std.sim.disk { * }

fn run_workload(seed: u64) -> u64 {
    let cfg = FaultConfig {
        read_error_ppm: 20000,
        write_error_ppm: 20000,
        bitflip_ppm: 50000,
        torn_write_ppm: 300000,
        sync_error_ppm: 10000,
    }
    var d = sim_disk_init(seed, cfg)
    var buf = page_buf_zero()
    var r = seed ^ 0xA5A5A5A5A5A5A5A5
    var step: u64 = 0
    while step < 1000 {
        r = r * 6364136223846793005 + 1442695040888963407
        let op = (r >> 32) % 10
        let pid = (r >> 40) % 32
        if op < 5 {
            buf.data[0] = u8(step & 255)
            buf.data[512] = u8((step >> 4) & 255)
            let _e = d.write_page(pid, buf)
        } else if op < 7 {
            let _e = d.read_page(pid, inout buf)
        } else if op == 7 {
            let _e = d.sync()
        } else if op == 8 {
            sim_disk_crash(inout d)
        } else {
            let _e = d.truncate_pages((pid % 16) + 4)
        }
        step += 1
    }
    sim_disk_crash(inout d)
    return sim_disk_durable_hash(d)
}

fn fill_tagged(p: inout PageBuf, pid: u64, tag: u8) {
    var i: usize = 4
    while i < 4096 {
        p.data[i] = u8((pid + u64(tag) + u64(i)) & 255)
        i += 1
    }
    unsafe {
        let c = crc32c_bytes(&p.data[4], 4092)
        write_u32_le(&p.data[0], c)
    }
}

fn verify_tagged(p: let PageBuf) -> bool {
    unsafe {
        let want = read_u32_le(&p.data[0])
        return crc32c_bytes(&p.data[4], 4092) == want
    }
}

fn main() -> i32 {
    // 1. Seed determinism
    let h1 = run_workload(0x123456789ABCDEF0)
    let h2 = run_workload(0x123456789ABCDEF0)
    let h3 = run_workload(0xCAFEBABE11223344)
    if h1 != h2 { return 1 }
    if h1 == h3 { return 2 }

    // 2. Durability invariant: synced [0..63] survive; unsynced [64..127] see drops
    var d = sim_disk_init(42, fault_config_none())
    var buf = page_buf_zero()
    let h = d.handle()
    let wr_ok = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var i: u64 = 0
        var ok = true
        while i < 64 {
            fill_tagged(inout buf, i, 1)
            if not io_is_ok(BlockDevice.write_page(h, i, buf)) { ok = false }
            i += 1
        }
        if not io_is_ok(BlockDevice.sync(h)) { ok = false }
        while i < 128 {
            fill_tagged(inout buf, i, 2)
            if not io_is_ok(BlockDevice.write_page(h, i, buf)) { ok = false }
            i += 1
        }
        ok
    }
    if not wr_ok { return 3 }
    sim_disk_crash(inout d)
    var i: u64 = 0
    while i < 64 {
        if not io_is_ok(d.read_page(i, inout buf)) { return 4 }
        if not verify_tagged(buf) { return 5 }
        i += 1
    }
    if sim_disk_stats(d).dropped_writes == 0 { return 6 }

    // 3. Exact 512-byte sector-boundary torn write
    var td = sim_disk_init(99, fault_config_none())
    var k: usize = 0
    while k < 4096 { buf.data[k] = 0x11; k += 1 }
    if not io_is_ok(td.write_page(0, buf)) { return 10 }
    if not io_is_ok(td.sync()) { return 11 }
    sim_disk_set_faults(inout td, FaultConfig {
        read_error_ppm: 0, write_error_ppm: 0, bitflip_ppm: 0,
        torn_write_ppm: 1000000, sync_error_ppm: 0,
    })
    k = 0
    while k < 4096 { buf.data[k] = 0x22; k += 1 }
    if not io_is_ok(td.write_page(0, buf)) { return 12 }
    sim_disk_crash(inout td)
    if sim_disk_stats(td).torn_writes != 1 { return 13 }
    if not io_is_ok(td.read_page(0, inout buf)) { return 14 }
    var split: usize = 0
    while split < 4096 and buf.data[split] == 0x22 { split += 1 }
    if split == 0 or split == 4096 or (split % 512) != 0 { return 15 }
    k = split
    while k < 4096 {
        if buf.data[k] != 0x11 { return 16 }
        k += 1
    }

    // 4. Bit-flip detection via CRC32C
    var bd = sim_disk_init(777, fault_config_none())
    i = 0
    while i < 64 {
        fill_tagged(inout buf, i, 9)
        if not io_is_ok(bd.write_page(i, buf)) { return 20 }
        i += 1
    }
    if not io_is_ok(bd.sync()) { return 21 }
    sim_disk_set_faults(inout bd, FaultConfig {
        read_error_ppm: 0, write_error_ppm: 0, bitflip_ppm: 500000,
        torn_write_ppm: 0, sync_error_ppm: 0,
    })
    var bad: u64 = 0
    i = 0
    while i < 64 {
        if not io_is_ok(bd.read_page(i, inout buf)) { return 22 }
        if not verify_tagged(buf) { bad += 1 }
        i += 1
    }
    let bstats = sim_disk_stats(bd)
    if bstats.bitflips == 0 or bad != bstats.bitflips { return 23 }
    return 0
}
`
	srcPath := filepath.Join(dir, "simdisk.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone2Targets(t, pillc, root, srcPath)
}

func TestMilestone2SwissTableAndDisasmWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.ds.swisstable { * }

fn main() -> i32 {
    // 1. Unaligned simd_match_byte16 / simd_match_highbit16 at offsets 0..15.
    var raw: [u8; 32] = [0; 32]
    var i: usize = 0
    while i < 32 {
        raw[i] = u8(i & 7)
        i += 1
    }
    raw[5] = 0x80
    raw[19] = 0xFE
    var off: usize = 0
    while off < 16 {
        unsafe {
            let p = &raw[off]
            let msb = simd_match_highbit16(p)
            var want_msb: u32 = 0
            var j: usize = 0
            while j < 16 {
                if (raw[off + j] & 0x80) != 0 {
                    want_msb = want_msb | (u32(1) << u32(j))
                }
                j += 1
            }
            if msb != want_msb { return 1 }
            let eq3 = simd_match_byte16(p, 3)
            var want_eq3: u32 = 0
            j = 0
            while j < 16 {
                if raw[off + j] == 3 {
                    want_eq3 = want_eq3 | (u32(1) << u32(j))
                }
                j += 1
            }
            if eq3 != want_eq3 { return 2 }
        }
        off += 1
    }

    // 2. 100,000-key insert / update / get / delete.
    var t = swiss_init(16)
    var k: u64 = 1
    while k <= 100000 {
        if not swiss_put(inout t, k, k * 3 + 7) { return 10 }
        k += 1
    }
    if swiss_len(t) != 100000 { return 11 }
    k = 1
    while k <= 100000 {
        var v: u64 = 0
        if not swiss_get(t, k, inout v) or v != k * 3 + 7 { return 12 }
        if (k & 1) == 0 {
            if swiss_put(inout t, k, k * 5 + 1) { return 13 } // update returns false
        }
        k += 1
    }
    k = 1
    while k <= 100000 {
        if (k % 3) == 0 {
            if not swiss_delete(inout t, k) { return 14 }
        }
        k += 1
    }
    k = 1
    while k <= 100000 {
        var v: u64 = 0
        let found = swiss_get(t, k, inout v)
        if (k % 3) == 0 {
            if found { return 15 }
        } else {
            var want = k * 3 + 7
            if (k & 1) == 0 { want = k * 5 + 1 }
            if not found or v != want { return 16 }
        }
        k += 1
    }

    // 3. Heavy tombstone churn (50,000 insert/delete cycles keeping len=2000; cap stays <= 8192).
    var ch = swiss_init(4096)
    k = 0
    while k < 2000 {
        let _i = swiss_put(inout ch, k, k + 10)
        k += 1
    }
    var step: u64 = 0
    while step < 50000 {
        if not swiss_delete(inout ch, step) { return 20 }
        if not swiss_put(inout ch, step + 2000, step + 2010) { return 21 }
        step += 1
    }
    if swiss_len(ch) != 2000 { return 22 }
    if swiss_cap(ch) > 8192 { return 23 }
    k = 50000
    while k < 52000 {
        var v: u64 = 0
        if not swiss_get(ch, k, inout v) or v != k + 10 { return 24 }
        k += 1
    }

    // 4. Forced h1+h2 collision chain (40 distinct keys with identical hash) + middle deletions.
    var col = swiss_init(64)
    let forced_h: u64 = 0x123456000000002A
    k = 1
    while k <= 40 {
        if not swiss_put_with_hash(inout col, k, forced_h, k * 100) { return 30 }
        k += 1
    }
    k = 1
    while k <= 40 {
        if (k & 1) == 1 {
            if not swiss_delete_with_hash(inout col, k, forced_h) { return 31 }
        }
        k += 1
    }
    k = 1
    while k <= 40 {
        var v: u64 = 0
        let found = swiss_get_with_hash(col, k, forced_h, inout v)
        if (k & 1) == 1 {
            if found { return 32 }
        } else {
            if not found or v != k * 100 { return 33 }
        }
        k += 1
    }
    return 0
}
`
	srcPath := filepath.Join(dir, "swisstable_test.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	linBin := runMilestone2Targets(t, pillc, root, srcPath)

	// Negative unsafe compile checks.
	expectPillCheckFail(t, pillc, root, dir, "bad_simd_eq_safe", `
fn main() -> i32 {
    var b: [u8; 16] = [0; 16]
    let m = simd_match_byte16(&b[0], 0)
    return i32(m)
}
`, "unsafe")
	expectPillCheckFail(t, pillc, root, dir, "bad_simd_msb_safe", `
fn main() -> i32 {
    var b: [u8; 16] = [0; 16]
    let m = simd_match_highbit16(&b[0])
    return i32(m)
}
`, "unsafe")

	// Verify Linux ELF64 emitted 128-bit VEX SIMD instructions, tzcnt, and prefetcht0.
	if linBin != "" {
		wBin := winToWslPath(linBin)
		sh := fmt.Sprintf(`set -euo pipefail
seg=$(readelf -lW '%s' | awk '/LOAD/ && /R E/ {print $2, $5; exit}')
off=$(echo "$seg" | awk '{print $1}')
sz=$(echo "$seg" | awk '{print $2}')
stop=$(printf '0x%%x' $((off + sz)))
objdump -D -b binary -m i386:x86-64 --start-address="$off" --stop-address="$stop" '%s'
`, wBin, wBin)
		shCmd := exec.Command("wsl", "bash", "-s")
		shCmd.Stdin = strings.NewReader(sh)
		out, err := shCmd.CombinedOutput()
		if err != nil {
			t.Fatalf("objdump -D failed: %v\n%s", err, out)
		}
		dis := string(out)
		for _, want := range []string{"vpbroadcastb", "vpcmpeqb", "vpmovmskb", "tzcnt", "prefetcht0"} {
			if !strings.Contains(dis, want) {
				t.Fatalf("objdump -D missing expected instruction %q", want)
			}
		}
	}
}
