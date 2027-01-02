package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runMilestone4Targets(t *testing.T, pillc, root, srcPath string, runMemChk bool) {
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

	if runMemChk {
		winChk := filepath.Join(dir, base+"_chk.exe")
		if out, err := runPillc("build", "--check-memory", srcPath, "-o", winChk); err != nil {
			t.Fatalf("win --check-memory build failed: %v\n%v\n%s", srcPath, err, out)
		}
		if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
			t.Fatalf("win --check-memory run failed: %v\n%s", err, out)
		}
	}

	if wslAvailable() {
		linBin := filepath.Join(dir, base+"_linux")
		if out, err := runPillc("build", "--target=linux", srcPath, "-o", linBin); err != nil {
			t.Fatalf("linux build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux run exit=%d\n%s", rc, out)
		}
	} else {
		t.Logf("WSL unavailable; skipping Linux run for %s", base)
	}
}

func TestMilestone4OlcLinearizabilityAndScalingWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.sync.atomic { * }
import std.sync.cache_padded { * }
import std.sync.mutex { SharedAtomicI64 }
import std.thread { * }
import std.io.block { * }
import std.sim.disk { * }
import std.db.concurrency.latch { * }
import std.db.concurrency.olc_tree { * }

const CP_SZ: usize = @size_of(CachePadded[u64])
const CP_AL: usize = @align_of(CachePadded[u64])
const OL_SZ: usize = @size_of(OlcLatch)
const OL_AL: usize = @align_of(OlcLatch)
const ASSERT_CP_SZ: [u8; CP_SZ - 64] = [0; 0]
const ASSERT_CP_SZ2: [u8; 64 - CP_SZ] = [0; 0]
const ASSERT_CP_AL: [u8; CP_AL - 64] = [0; 0]
const ASSERT_CP_AL2: [u8; 64 - CP_AL] = [0; 0]
const ASSERT_OL_SZ: [u8; OL_SZ - 64] = [0; 0]
const ASSERT_OL_SZ2: [u8; 64 - OL_SZ] = [0; 0]
const ASSERT_OL_AL: [u8; OL_AL - 64] = [0; 0]
const ASSERT_OL_AL2: [u8; 64 - OL_AL] = [0; 0]

@unsafe_send
@unsafe_sync
struct SharedErr {
    ptr: *mut i32,
}

fn record_err(se: SharedErr, code: i32) {
    unsafe {
        let _old = atomic_i32_ptr_cas(se.ptr, 0, code, ORDER_SEQ_CST())
    }
}

fn main() -> i32 {
    if @size_of(CachePadded[u64]) != 64 or @align_of(CachePadded[u64]) != 64 { return 1 }
    if @size_of(OlcLatch) != 64 or @align_of(OlcLatch) != 64 { return 2 }

    var db = cdb_new(1024, 4096)
    if not db.is_valid() { return 3 }
    let h = db.handle()

    // Pre-populate 2,000 overlapping keys with invariant val == (key << 32) | tag (tag >= 1).
    var k: u64 = 0
    while k < 2000 {
        if not io_is_ok(cdb_put(h, k, (k << 32) | 1)) { return 4 }
        k += 1
    }
    if cdb_key_count(h) != 2000 { return 5 }

    var err_code: i32 = 0
    let se = SharedErr { ptr: unsafe { &err_code } }

    let next_wid = SharedAtomicI64.new(0)
    let next_rid = SharedAtomicI64.new(0)

    // 4 concurrent writers (overlapping updates + disjoint inserts/deletes) + 4 OLC readers.
    scope(|s: sink Scope| {
        var wi: u64 = 0
        while wi < 4 {
            s.spawn(|| {
                let tid = u64(next_wid.fetch_add(1, ORDER_ACQ_REL()))
                var i: u64 = 0
                while i < 8000 {
                    let key = (i * 131 + tid * 37) % 2000
                    let tag = 2 + ((tid * 100000 + i) & 0xFFFF)
                    if not io_is_ok(cdb_put(h, key, (key << 32) | tag)) {
                        record_err(se, 10 + i32(tid))
                        return
                    }
                    i += 1
                }
                // Disjoint inserts followed by deleting even entries.
                var d: u64 = 0
                while d < 400 {
                    let dk = 10000 + tid * 1000 + d
                    if not io_is_ok(cdb_put(h, dk, (dk << 32) | (77 + tid))) {
                        record_err(se, 20 + i32(tid))
                        return
                    }
                    d += 1
                }
                d = 0
                while d < 400 {
                    let dk = 10000 + tid * 1000 + d
                    if not cdb_delete(h, dk) {
                        record_err(se, 30 + i32(tid))
                        return
                    }
                    d += 2
                }
            })
            wi += 1
        }

        var ri: u64 = 0
        while ri < 4 {
            s.spawn(|| {
                let tid = u64(next_rid.fetch_add(1, ORDER_ACQ_REL()))
                var i: u64 = 0
                while i < 25000 {
                    let key = (i * 97 + tid * 53) % 2000
                    var v: u64 = 0
                    let rc = cdb_get_cached(h, key, inout v)
                    if rc != 1 {
                        record_err(se, 40 + i32(tid))
                        return
                    }
                    if (v >> 32) != key or (v & 0xFFFFFFFF) == 0 {
                        record_err(se, 50 + i32(tid))
                        return
                    }
                    i += 1
                }
            })
            ri += 1
        }
    })

    if err_code != 0 { return err_code }
    if not cdb_verify(h) { return 60 }
    // 2000 overlapping + 4 * 200 surviving disjoint keys = 2800.
    if cdb_key_count(h) != 2800 { return 61 }

    var tid: u64 = 0
    while tid < 4 {
        var d: u64 = 0
        while d < 400 {
            let dk = 10000 + tid * 1000 + d
            var v: u64 = 0
            let rc = cdb_get_cached(h, dk, inout v)
            if (d & 1) == 0 {
                if rc != 0 { return 62 }
            } else {
                if rc != 1 or v != ((dk << 32) | (77 + tid)) { return 63 }
            }
            d += 1
        }
        tid += 1
    }

    // Flush & checkpoint to FaultSimDevice, reopen via cdb_open, and verify persisted data.
    var sim = sim_disk_init(777, fault_config_none())
    let sh = sim.handle()
    let prc = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        if not io_is_ok(cdb_flush_and_checkpoint(inout db, sh)) { i32(70) }
        else {
            var db2 = cdb_open(sh, 16, 4096)
            var code: i32 = 0
            if not db2.is_valid() { code = 71 }
            else {
                let h2 = db2.handle()
                if cdb_key_count(h2) != 2800 { code = 72 }
                var v: u64 = 0
                var found = false
                if code == 0 {
                    let e1 = cdb_get(h2, sh, 1234, inout v, inout found)
                    if not io_is_ok(e1) or not found or (v >> 32) != 1234 or (v & 0xFFFFFFFF) == 0 { code = 73 }
                }
                if code == 0 {
                    let e2 = cdb_get(h2, sh, 12001, inout v, inout found)
                    if not io_is_ok(e2) or not found or v != ((12001 << 32) | 79) { code = 74 }
                }
                if code == 0 {
                    let e3 = cdb_get(h2, sh, 12000, inout v, inout found)
                    if not io_is_ok(e3) or found { code = 75 }
                }
            }
            code
        }
    }
    return prc
}
`
	srcPath := filepath.Join(dir, "m4_olc.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone4Targets(t, pillc, root, srcPath, true)
}

func TestMilestone4AsyncBlockIoUringIocpAndSimWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.core.alloc { * }
import std.core.fs { FILE_RDWR, FILE_CREAT, FILE_TRUNC }
import std.core.os { os_random_u64 }
import std.crypto.crc32c { * }
import std.fs { fs_temp_dir, fs_remove_file }
import std.string { String }
import std.io.block { * }
import std.io.async_block { * }
import std.async.io.block_device { * }
import std.async.runtime { * }
import std.async.completion { * }
import std.sim.disk { fault_config_none }
import std.sim.async_disk { * }

fn fill_page(p: inout PageBuf, pid: u64) {
    var i: usize = 4
    while i < 4096 {
        p.data[i] = u8(((pid * 37) + u64(i * 13)) & 255)
        i += 1
    }
    let crc = unsafe { crc32c_bytes((&p.data[4]) as *u8, 4092) }
    p.data[0] = u8(crc & 255)
    p.data[1] = u8((crc >> 8) & 255)
    p.data[2] = u8((crc >> 16) & 255)
    p.data[3] = u8((crc >> 24) & 255)
}

fn check_page(p: let PageBuf, pid: u64) -> bool {
    var i: usize = 4
    while i < 4096 {
        if p.data[i] != u8(((pid * 37) + u64(i * 13)) & 255) { return false }
        i += 1
    }
    let want = u32(p.data[0]) | (u32(p.data[1]) << 8) | (u32(p.data[2]) << 16) | (u32(p.data[3]) << 24)
    let got = unsafe { crc32c_bytes((&p.data[4]) as *u8, 4092) }
    return got == want
}

fn drain_all(dev: u64, want_n: u64, base_tag: u64, expected_bytes: u32, check_sync_id: u64, out_order: inout [u64; 64]) -> i32 / AsyncBlockDevice {
    var seen: [u8; 64] = [0; 64]
    var saw_sync = check_sync_id == 0
    var total: u64 = 0
    var order_len: usize = 0
    var comps: [IoCompletion; 64] = [io_completion_zero(); 64]
    while total < want_n {
        let got = AsyncBlockDevice.flush_and_poll(dev, inout comps, want_n - total)
        if got == 0 { return 1 }
        var i: u64 = 0
        while i < got {
            let c = comps[usize(i)]
            if not io_is_ok(c.err) { return 2 }
            if check_sync_id != 0 and c.req_id == check_sync_id {
                if saw_sync { return 3 }
                saw_sync = true
            } else {
                if c.bytes != expected_bytes { return 4 }
                let idx = c.req_id ^ base_tag
                if idx >= 64 { return 5 }
                if seen[usize(idx)] != 0 { return 6 }
                seen[usize(idx)] = 1
                if order_len < 64 {
                    out_order[order_len] = idx
                    order_len += 1
                }
            }
            total += 1
            i += 1
        }
    }
    if not saw_sync { return 7 }
    return 0
}

fn test_os_async(wbufs: *mut PageBuf, rbufs: *mut PageBuf) -> i32 {
    var path = fs_temp_dir()
    if path.len() > 0 {
        let last = path.as_bytes()[path.len() - 1]
        if last != b'/' and last != b'\\' { path.push_byte(b'/') }
    }
    path.push_str("pill_m4_async_")
    let rnd = os_random_u64()
    var nib: i32 = 0
    while nib < 16 {
        let d = u8((rnd >> u64(nib * 4)) & 15)
        if d < 10 { path.push_byte(b'0' + d) } else { path.push_byte(b'a' + (d - 10)) }
        nib += 1
    }
    path.push_str(".bin")

    var dev = async_file_open(path.as_bytes(), FILE_RDWR() | FILE_CREAT() | FILE_TRUNC(), 64)
    if not dev.is_valid() {
        let _rm0 = fs_remove_file(path.as_bytes())
        return 10
    }
    let dh = dev.handle()
    let base_tag: u64 = 0x1000000000000000
    let sync_id: u64 = 0x7000000000000001
    let rc = ply AsyncBlockDevice(async_os_submit_read, async_os_submit_write, async_os_submit_sync, async_os_flush_and_poll) {
        var code: i32 = 0
        var i: u64 = 0
        unsafe {
            while i < 64 and code == 0 {
                let p = ((wbufs as usize) + usize(i) * 4096) as *PageBuf
                if not io_is_ok(AsyncBlockDevice.submit_write(dh, base_tag ^ i, i, p)) { code = 11 }
                i += 1
            }
        }
        if code == 0 and not io_is_ok(AsyncBlockDevice.submit_sync(dh, sync_id)) { code = 12 }
        var dummy_order: [u64; 64] = [0; 64]
        if code == 0 {
            let dr = drain_all(dh, 65, base_tag, 4096, sync_id, inout dummy_order)
            if dr != 0 { code = 20 + dr }
        }
        if code == 0 {
            i = 0
            unsafe {
                while i < 64 and code == 0 {
                    let p = ((rbufs as usize) + usize(i) * 4096) as *mut PageBuf
                    if not io_is_ok(AsyncBlockDevice.submit_read(dh, base_tag ^ i, i, p)) { code = 31 }
                    i += 1
                }
            }
        }
        if code == 0 {
            let dr2 = drain_all(dh, 64, base_tag, 4096, 0, inout dummy_order)
            if dr2 != 0 { code = 40 + dr2 }
        }
        code
    }
    let _cl = async_file_close(inout dev)
    let _rm = fs_remove_file(path.as_bytes())
    if rc != 0 { return rc }

    var i: u64 = 0
    unsafe {
        while i < 64 {
            let p = ((rbufs as usize) + usize(i) * 4096) as *mut PageBuf
            if not check_page(p[0], i) { return 50 }
            i += 1
        }
    }
    return 0
}

fn run_sim_once(wbufs: *mut PageBuf, rbufs: *mut PageBuf, seed: u64, out_order: inout [u64; 64]) -> i32 {
    var sim = async_sim_disk_new(seed, fault_config_none())
    if not sim.is_valid() { return 60 }
    let sh = sim.handle()
    let base_tag: u64 = 0x2000000000000000
    let rc = ply AsyncBlockDevice(async_sim_submit_read, async_sim_submit_write, async_sim_submit_sync, async_sim_flush_and_poll) {
        var code: i32 = 0
        var i: u64 = 0
        var worder: [u64; 64] = [0; 64]
        unsafe {
            while i < 64 and code == 0 {
                let p = ((wbufs as usize) + usize(i) * 4096) as *PageBuf
                if not io_is_ok(AsyncBlockDevice.submit_write(sh, base_tag ^ i, i, p)) { code = 61 }
                i += 1
            }
        }
        if code == 0 {
            let dr = drain_all(sh, 64, base_tag, 4096, 0, inout worder)
            if dr != 0 { code = 62 }
        }
        if code == 0 {
            i = 0
            unsafe {
                while i < 64 and code == 0 {
                    let p = ((rbufs as usize) + usize(i) * 4096) as *mut PageBuf
                    if not io_is_ok(AsyncBlockDevice.submit_read(sh, base_tag ^ i, i, p)) { code = 63 }
                    i += 1
                }
            }
        }
        if code == 0 {
            let dr2 = drain_all(sh, 64, base_tag, 4096, 0, inout out_order)
            if dr2 != 0 { code = 64 }
        }
        // Test AsyncScope completion bridge on 8 reads.
        if code == 0 {
            var tasks: [AsyncTask; 8] = [AsyncTask { id: 0, state: 0, arg: 0, result: 0 }; 8]
            var scope = unsafe { async_scope_from_raw(&tasks[0], 8) }
            i = 0
            unsafe {
                while i < 8 {
                    let _tid = async_spawn(inout scope, i64(i))
                    let p = ((rbufs as usize) + usize(i) * 4096) as *mut PageBuf
                    let _se = AsyncBlockDevice.submit_read(sh, i, i, p)
                    i += 1
                }
            }
            let drained = async_poll_into_scope(sh, inout scope, 8)
            if drained != 8 or scope.completed != 8 { code = 65 }
        }
        code
    }
    if rc != 0 { return rc }
    var i: u64 = 0
    unsafe {
        while i < 64 {
            let p = ((rbufs as usize) + usize(i) * 4096) as *mut PageBuf
            if not check_page(p[0], i) { return 66 }
            i += 1
        }
    }
    return 0
}

fn main() -> i32 {
    unsafe {
        let wbufs = pill_alloc_zeroed(64 * 4096, 4096) as *mut PageBuf
        let rbufs = pill_alloc_zeroed(64 * 4096, 4096) as *mut PageBuf
        if (wbufs as usize) == 0 or (rbufs as usize) == 0 { return 9 }
        var i: u64 = 0
        while i < 64 {
            var wp = ((wbufs as usize) + usize(i) * 4096) as *mut PageBuf
            fill_page(inout wp[0], i)
            i += 1
        }

        let r_os = test_os_async(wbufs, rbufs)
        if r_os != 0 {
            pill_alloc_free(wbufs as *mut u8, 64 * 4096, 4096)
            pill_alloc_free(rbufs as *mut u8, 64 * 4096, 4096)
            return r_os
        }

        let rq = rbufs as *mut u64
        i = 0
        while i < 64 * 512 { rq[usize(i)] = 0; i += 1 }
        var order1: [u64; 64] = [0; 64]
        let r_s1 = run_sim_once(wbufs, rbufs, 42, inout order1)
        if r_s1 != 0 { return r_s1 }

        i = 0
        while i < 64 * 512 { rq[usize(i)] = 0; i += 1 }
        var order2: [u64; 64] = [0; 64]
        let r_s2 = run_sim_once(wbufs, rbufs, 42, inout order2)
        if r_s2 != 0 { return r_s2 }

        // Ensure deterministic replay AND actual out-of-order shuffling.
        var reordered = false
        i = 0
        while i < 64 {
            if order1[usize(i)] != order2[usize(i)] { return 70 }
            if order1[usize(i)] != i { reordered = true }
            i += 1
        }
        pill_alloc_free(wbufs as *mut u8, 64 * 4096, 4096)
        pill_alloc_free(rbufs as *mut u8, 64 * 4096, 4096)
        if not reordered { return 71 }
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "m4_async_io.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone4Targets(t, pillc, root, srcPath, true)

	// Verify lexical ply AsyncBlockDevice devirtualizes completely (zero call_indirect).
	devirtSrc := `
import std.io.block { PageBuf, page_buf_zero, IoError }
import std.io.async_block { IoCompletion, io_completion_zero, AsyncBlockDevice }
import std.sim.disk { fault_config_none }
import std.sim.async_disk { * }

fn main() -> i32 {
    var sim = async_sim_disk_new(99, fault_config_none())
    let h = sim.handle()
    var pg = page_buf_zero()
    var c: [IoCompletion; 64] = [io_completion_zero(); 64]
    let n = ply AsyncBlockDevice(async_sim_submit_read, async_sim_submit_write, async_sim_submit_sync, async_sim_flush_and_poll) {
        let _e = unsafe { AsyncBlockDevice.submit_read(h, 7, 0, &pg) }
        AsyncBlockDevice.flush_and_poll(h, inout c, 1)
    }
    if n == 1 { return 0 }
    return 1
}
`
	devirtPath := filepath.Join(dir, "m4_devirt.pill")
	if err := os.WriteFile(devirtPath, []byte(devirtSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "mir", devirtPath)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir devirt failed: %v\n%s", err, out)
	}
	if strings.Contains(string(out), "call_indirect") {
		t.Fatalf("expected zero call_indirect in ply AsyncBlockDevice MIR, got:\n%s", out)
	}
}
