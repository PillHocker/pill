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

func winToWslPath(p string) string {
	ap, err := filepath.Abs(p)
	if err != nil {
		ap = p
	}
	if len(ap) >= 2 && ap[1] == ':' {
		drive := strings.ToLower(ap[:1])
		rest := strings.ReplaceAll(ap[2:], "\\", "/")
		return "/mnt/" + drive + rest
	}
	return strings.ReplaceAll(ap, "\\", "/")
}

func runMilestone1Targets(t *testing.T, pillc, root, srcPath string) string {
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

func TestMilestone1BinaryLayoutsWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
@packed
struct PackedRec {
    tag: u8,
    id: u64,
    kind: u16,
    crc: u32,
    tail: u8,
}

@align(64)
struct CacheLine {
    v: u64,
}

@align(4096)
struct AlignedPage {
    magic: u64,
}

@packed
@align(4096)
struct DiskPage {
    magic: u64,
    flag: u8,
    seq: u64,
    crc: u32,
}

struct Wrap[T] {
    lead: u8,
    inner: T,
}

fn check_local_align(seed: u64) -> i32 {
    @align(16) var a16: u64 = seed + 1
    @align(64) var a64: u64 = seed + 2
    @align(4096) var a4096: u64 = seed + 3
    @align(4096) var dp = DiskPage { magic: 0x50494C4C50414745, flag: 7, seq: seed, crc: 0x12345678 }
    unsafe {
        if ((&a16 as usize) % 16) != 0 { return 21 }
        if ((&a64 as usize) % 64) != 0 { return 22 }
        if ((&a4096 as usize) % 4096) != 0 { return 23 }
        if ((&dp as usize) % 4096) != 0 { return 24 }
        if a16 != seed + 1 or a64 != seed + 2 or a4096 != seed + 3 { return 25 }
        if dp.magic != 0x50494C4C50414745 or dp.flag != 7 or dp.seq != seed or dp.crc != 0x12345678 { return 26 }
    }
    return 0
}

fn main() -> i32 {
    comptime {
        if @size_of(PackedRec) != 16 { }
    }
    if @size_of(PackedRec) != 16 { return 1 }
    if @align_of(PackedRec) != 1 { return 2 }
    if @offset_of(PackedRec, tag) != 0 { return 3 }
    if @offset_of(PackedRec, id) != 1 { return 4 }
    if @offset_of(PackedRec, kind) != 9 { return 5 }
    if @offset_of(PackedRec, crc) != 11 { return 6 }
    if @offset_of(PackedRec, tail) != 15 { return 7 }

    if @align_of(CacheLine) != 64 { return 8 }
    if @size_of(CacheLine) != 64 { return 9 }
    if @align_of(AlignedPage) != 4096 { return 10 }
    if @size_of(AlignedPage) != 4096 { return 11 }
    if @align_of(DiskPage) != 4096 { return 12 }
    if @size_of(DiskPage) != 4096 { return 13 }
    if @offset_of(DiskPage, magic) != 0 { return 14 }
    if @offset_of(DiskPage, flag) != 8 { return 15 }
    if @offset_of(DiskPage, seq) != 9 { return 16 }
    if @offset_of(DiskPage, crc) != 17 { return 17 }

    const OFF_CRC: usize = @offset_of(PackedRec, crc)
    if OFF_CRC != 11 { return 27 }
    var hdr: [u8; @offset_of(DiskPage, crc)] = [0; @offset_of(DiskPage, crc)]
    if hdr.len != 17 { return 28 }

    if @size_of(Wrap[PackedRec]) != 17 { return 18 }
    if @offset_of(Wrap[PackedRec], inner) != 1 { return 19 }

    var pr = PackedRec { tag: 0xAA, id: 0x0102030405060708, kind: 0xBEEF, crc: 0xCAFEBABE, tail: 0x55 }
    pr.id = pr.id ^ 0xFF
    pr.crc = 0x11223344
    if pr.tag != 0xAA or pr.id != 0x01020304050607F7 or pr.kind != 0xBEEF or pr.crc != 0x11223344 or pr.tail != 0x55 {
        return 20
    }

    let r = check_local_align(42)
    if r != 0 { return r }
    return 0
}
`
	srcPath := filepath.Join(dir, "layouts.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone1Targets(t, pillc, root, srcPath)

	// Negative compile tests.
	expectPillCheckFail(t, pillc, root, dir, "bad_align_0", `@align(0) struct S { x: u64 } fn main() -> i32 { return 0 }`, "power-of-two")
	expectPillCheckFail(t, pillc, root, dir, "bad_align_3", `@align(3) struct S { x: u64 } fn main() -> i32 { return 0 }`, "power-of-two")
	expectPillCheckFail(t, pillc, root, dir, "bad_align_big", `@align(131072) struct S { x: u64 } fn main() -> i32 { return 0 }`, "power-of-two")
	expectPillCheckFail(t, pillc, root, dir, "bad_align_local", `fn main() -> i32 { @align(3) var x: u64 = 0; return 0 }`, "power-of-two")
	expectPillCheckFail(t, pillc, root, dir, "bad_offset_nonstruct", `fn main() -> i32 { let x = @offset_of(u64, foo); return i32(x) }`, "struct")
	expectPillCheckFail(t, pillc, root, dir, "bad_offset_missing", `struct S { a: u64 } fn main() -> i32 { let x = @offset_of(S, missing); return i32(x) }`, "field")
	expectPillCheckFail(t, pillc, root, dir, "bad_packed_inout", `
@packed
struct P { tag: u8, val: u64 }
fn bump(x: inout u64) { x += 1 }
fn main() -> i32 {
    var p = P { tag: 1, val: 2 }
    bump(inout p.val)
    return 0
}
`, "packed")
}

func TestMilestone1HardwareIntrinsicsAndDisasmWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Precompute Castagnoli CRC32C reference values for lengths 0..65 using Go stdlib.
	tbl := crc32.MakeTable(crc32.Castagnoli)
	var refCases strings.Builder
	for n := 0; n <= 65; n++ {
		buf := make([]byte, n)
		for i := 0; i < n; i++ {
			buf[i] = byte((i*37 + 13) & 255)
		}
		want := crc32.Checksum(buf, tbl)
		fmt.Fprintf(&refCases, "        if check_seq_crc(%d) != 0x%08X { return %d }\n", n, want, 100+n)
	}

	src := fmt.Sprintf(`
import std.crypto.crc32c { * }
import std.core.math { * }

fn check_seq_crc(n: usize) -> u32 {
    var buf: [u8; 66] = [0; 66]
    var i: usize = 0
    while i < n {
        buf[i] = u8((i * 37 + 13) & 255)
        i += 1
    }
    return crc32c_slice(buf[0..n])
}

fn hw_pressure(a: u64, b: u64, c: u64, d: u64, e: u64, f: u64, g: u64, h: u64, k: u8) -> u32 {
    var acc: u32 = crc32c_init()
    acc = crc32c_u64(acc, a)
    acc = crc32c_u64(acc, b)
    acc = crc32c_u64(acc, c)
    acc = crc32c_u64(acc, d)
    acc = crc32c_u64(acc, e)
    acc = crc32c_u64(acc, f)
    acc = crc32c_u64(acc, g)
    acc = crc32c_u64(acc, h)
    acc = crc32c_u32(acc, u32(a ^ e))
    acc = crc32c_u8(acc, k)
    return crc32c_finish(acc)
}

fn check_bswap(x32: u32, x64: u64) -> i32 {
    if bswap32(0) != 0 { return 40 }
    if bswap32(0xFFFFFFFF) != 0xFFFFFFFF { return 41 }
    if bswap32(0x12345678) != 0x78563412 { return 42 }
    if bswap32(bswap32(x32)) != x32 { return 43 }
    if bswap64(0) != 0 { return 44 }
    if bswap64(0x0102030405060708) != 0x0807060504030201 { return 45 }
    if bswap64(0xDEADBEEFCAFEBABE) != 0xBEBAFECAEFBEADDE { return 46 }
    if bswap64(bswap64(x64)) != x64 { return 47 }
    return 0
}

fn main() -> i32 {
    if crc32c_slice("") != 0x00000000 { return 1 }
    if crc32c_slice("123456789") != 0xE3069283 { return 2 }

    var z32: [u8; 32] = [0; 32]
    if crc32c_slice(z32[0..32]) != 0x8A9136AA { return 3 }

    var f32: [u8; 32] = [0xFF; 32]
    if crc32c_slice(f32[0..32]) != 0x62A8AB43 { return 4 }

    var inc: [u8; 32] = [0; 32]
    var i: usize = 0
    while i < 32 { inc[i] = u8(i); i += 1 }
    if crc32c_slice(inc[0..32]) != 0x46DD794E { return 5 }

    // Direct u32 / u8 step check + self-same operand crc32c_u32(c, c).
    var c1 = crc32c_u32(crc32c_init(), 0x34333231)
    c1 = crc32c_u32(c1, 0x38373635)
    c1 = crc32c_u8(c1, 0x39)
    if crc32c_finish(c1) != 0xE3069283 { return 6 }

    let self_crc = crc32c_u32(0x12345678, 0x12345678)
    let _p = hw_pressure(1, 2, 3, 4, 5, 6, 7, 8, 9)
    if self_crc != 0 { return 7 }
    if crc32c_u32(0x12345678, 0x87654321) != 0x56D72B93 { return 8 }

%s
    let br = check_bswap(0xA1B2C3D4, 0x1122334455667788)
    if br != 0 { return br }

    // Prefetch valid and null addresses must not fault.
    unsafe {
        prefetch_t0(&inc[0])
        prefetch_t0(0 as *u8)
    }

    if popcnt(0xF0F0) != 8 { return 50 }
    if lzcnt(1) != 63 { return 51 }
    if tzcnt(8) != 3 { return 52 }
    return 0
}
`, refCases.String())

	srcPath := filepath.Join(dir, "intrinsics.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	linBin := runMilestone1Targets(t, pillc, root, srcPath)

	if linBin != "" {
		wBin := winToWslPath(linBin)
		// Pill's ELF64 writer omits section headers, so disassemble the executable PT_LOAD segment directly.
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
		hasCrc8, hasCrc32, hasCrc64, hasBswap32, hasBswap64, hasPrefetch := false, false, false, false, false, false
		for _, line := range strings.Split(dis, "\n") {
			if strings.Contains(line, "0f 38 f0") {
				if !strings.Contains(line, "f2 4") {
					t.Fatalf("crc32 r32,r8 missing REX prefix (risk of AH/CH/DH/BH collision): %s", line)
				}
				hasCrc8 = true
			}
			if strings.Contains(line, "0f 38 f1") && strings.Contains(line, "crc32") {
				if strings.Contains(line, "f2 48 0f 38 f1") || strings.Contains(line, "f2 49 0f 38 f1") ||
					strings.Contains(line, "f2 4c 0f 38 f1") || strings.Contains(line, "f2 4d 0f 38 f1") {
					hasCrc64 = true
				} else if strings.Contains(line, "f2 0f 38 f1") || strings.Contains(line, "f2 41 0f 38 f1") ||
					strings.Contains(line, "f2 44 0f 38 f1") || strings.Contains(line, "f2 45 0f 38 f1") {
					hasCrc32 = true
				}
			}
			if strings.Contains(line, "bswap") {
				if strings.Contains(line, "48 0f c8") || strings.Contains(line, "%rax") {
					hasBswap64 = true
				} else {
					hasBswap32 = true
				}
			}
			if strings.Contains(line, "prefetcht0") {
				hasPrefetch = true
			}
		}
		if !hasCrc8 || !hasCrc32 || !hasCrc64 || !hasBswap32 || !hasBswap64 || !hasPrefetch {
			t.Fatalf("disassembly missing expected instructions: crc8=%v crc32=%v crc64=%v bswap32=%v bswap64=%v prefetcht0=%v",
				hasCrc8, hasCrc32, hasCrc64, hasBswap32, hasBswap64, hasPrefetch)
		}
	}
}

func TestMilestone1PositionedDurableFileIoWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	winPath := strings.ReplaceAll(filepath.Join(dir, "page.dat"), "\\", "/")
	winRenamePath := strings.ReplaceAll(filepath.Join(dir, "page_renamed.dat"), "\\", "/")
	linPath := fmt.Sprintf("/tmp/pill_m1_io_%d.dat", os.Getpid())
	linRenamePath := fmt.Sprintf("/tmp/pill_m1_io_%d_renamed.dat", os.Getpid())

	makeSrc := func(p1, p2 string) string {
		return fmt.Sprintf(`
import std.core.fs { * }
import std.crypto.crc32c { * }

@packed
@align(4096)
struct DiskPage {
    magic: u64,
    seq: u64,
    crc: u32,
}

fn main() -> i32 {
    let p1 = "%s"
    let p2 = "%s"
    let bad_f = file_open(p1, 3)
    if bad_f.valid { return 20 }
    let flags = FILE_RDWR() | FILE_CREAT() | FILE_TRUNC()
    var f = file_open(p1, flags)
    if not f.valid { return 1 }

    if file_lock_exclusive(f) != 0 { let _c = file_close(inout f); return 2 }
    if file_allocate(f, 16384) != 0 { let _c = file_close(inout f); return 3 }
    if file_size(f) != 16384 { let _c = file_close(inout f); return 4 }

    @align(4096) var wpage = DiskPage { magic: 0x50494C4C4449534B, seq: 77, crc: 0 }
    var rpage = DiskPage { magic: 0, seq: 0, crc: 0 }
    unsafe {
        if ((&wpage as usize) %% 4096) != 0 { let _c = file_close(inout f); return 5 }
        let wp = (&wpage as usize) as *u8
        let c = crc32c_bytes(wp, 16)
        wpage.crc = c
        let wn = file_pwrite(f, wp, 4096, 8192)
        if wn != 4096 { let _c = file_close(inout f); return 6 }
        if file_sync_data(f) != 0 { let _c = file_close(inout f); return 7 }
        if file_sync_all(f) != 0 { let _c = file_close(inout f); return 8 }

        let rp = (&rpage as usize) as *mut u8
        let rn = file_pread(f, rp, 4096, 8192)
        if rn != 4096 { let _c = file_close(inout f); return 9 }
        if rpage.magic != 0x50494C4C4449534B or rpage.seq != 77 or rpage.crc != c {
            let _c = file_close(inout f)
            return 10
        }
        if crc32c_bytes(rp as *u8, 16) != rpage.crc {
            let _c = file_close(inout f)
            return 11
        }
        let eof_n = file_pread(f, rp, 64, 32768)
        if eof_n != 0 { let _c = file_close(inout f); return 12 }
        let ov_n = file_pread(f, rp, 64, 0x7FFFFFFFFFFFFFE0)
        if ov_n != -22 { let _c = file_close(inout f); return 21 }
    }

    if file_truncate(f, 4096) != 0 { let _c = file_close(inout f); return 13 }
    if file_size(f) != 4096 { let _c = file_close(inout f); return 14 }
    if file_unlock(f) != 0 { let _c = file_close(inout f); return 15 }
    if file_close(inout f) != 0 { return 16 }

    if not fs_write_file(p2, "OLD_TARGET") { return 22 }
    if file_rename_atomic(p1, p2) != 0 { return 17 }
    if fs_exists(p1) { return 18 }
    if not fs_exists(p2) { return 19 }
    var f2 = file_open(p2, FILE_RDONLY())
    if not f2.valid { return 23 }
    if file_size(f2) != 4096 { let _c = file_close(inout f2); return 24 }
    let _c2 = file_close(inout f2)
    return 0
}
`, p1, p2)
	}

	winSrc := filepath.Join(dir, "fileio_win.pill")
	if err := os.WriteFile(winSrc, []byte(makeSrc(winPath, winRenamePath)), 0644); err != nil {
		t.Fatal(err)
	}
	winExe := filepath.Join(dir, "fileio_win.exe")
	c := exec.Command(pillc, "build", winSrc, "-o", winExe)
	c.Dir = root
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("win fileio build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win fileio run failed: %v\n%s", err, out)
	}

	if wslAvailable() {
		t.Cleanup(func() {
			_ = exec.Command("wsl", "bash", "-lc", fmt.Sprintf("rm -f '%s' '%s'", linPath, linRenamePath)).Run()
		})
		linSrc := filepath.Join(dir, "fileio_lin.pill")
		if err := os.WriteFile(linSrc, []byte(makeSrc(linPath, linRenamePath)), 0644); err != nil {
			t.Fatal(err)
		}
		linBin := filepath.Join(dir, "fileio_lin")
		cl := exec.Command(pillc, "build", "--target=linux", linSrc, "-o", linBin)
		cl.Dir = root
		if out, err := cl.CombinedOutput(); err != nil {
			t.Fatalf("linux fileio build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux fileio run exit=%d\n%s", rc, out)
		}
	} else {
		t.Logf("WSL unavailable; skipping Linux fileio run")
	}
}
