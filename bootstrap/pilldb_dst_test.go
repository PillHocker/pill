package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runMilestone3Targets(t *testing.T, pillc, root, srcPath string, runMemChk bool) string {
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
			t.Fatalf("win --check-memory build failed: %v\n%s", err, out)
		}
		if out, err := exec.Command(winChk).CombinedOutput(); err != nil {
			t.Fatalf("win --check-memory run failed: %v\n%s", err, out)
		}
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

func TestMilestone3SuperblockAndTornWalRecoveryWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.io.block { * }
import std.sim.disk { * }
import std.db.format { * }
import std.db.wal { * }
import std.db.pool { * }
import std.db.db { * }

fn test_sb_fallback() -> i32 {
    // 1. Corrupt Superblock 1 (gen=3) -> fallback to Superblock 0 (gen=2).
    var s1 = sim_disk_init(101, fault_config_none())
    let h1 = s1.handle()
    let r1 = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h1, 16)
        var code: i32 = 0
        if not db.ok { code = 1 }
        else {
            var k: u64 = 1
            while k <= 20 and code == 0 {
                if not io_is_ok(db_put_uncommitted(inout db, k, k * 11)) { code = 2 }
                k += 1
            }
            if code == 0 and not io_is_ok(db_commit(inout db)) { code = 3 }
            if code == 0 and not io_is_ok(db_checkpoint(inout db)) { code = 4 }
            if code == 0 and db_generation(db) != 3 { code = 5 }
            // Write post-checkpoint committed batch under wal_epoch=2.
            if code == 0 {
                if not io_is_ok(db_put(inout db, 999, 7777)) { code = 6 }
            }
        }
        code
    }
    if r1 != 0 { return r1 }
    var pg = page_buf_zero()
    if not io_is_ok(s1.read_page(1, inout pg)) { return 7 }
    pg.data[10] = pg.data[10] ^ 0xFF
    if not io_is_ok(s1.write_page(1, pg)) { return 8 }
    if not io_is_ok(s1.sync()) { return 9 }

    let r1b = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h1, 16)
        var code: i32 = 0
        if not db.ok { code = 10 }
        else if db_generation(db) != 2 { code = 11 }
        else if not db_verify(inout db) { code = 12 }
        else {
            // SB0 (gen=2, wal_epoch=1) must see empty/pre-checkpoint state and ignore wal_epoch=2 frames.
            var v: u64 = 0
            var found = false
            let _e = db_get(inout db, 999, inout v, inout found)
            if found { code = 13 }
        }
        code
    }
    return r1b
}

fn test_torn_wal() -> i32 {
    // 2. Torn WAL tail: 20 committed frames + 5 uncommitted frames with mid-frame bit corruption.
    var s2 = sim_disk_init(202, fault_config_none())
    let h2 = s2.handle()
    let r2 = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h2, 16)
        var code: i32 = 0
        if not db.ok { code = 20 }
        else {
            var k: u64 = 1
            while k <= 20 and code == 0 {
                if not io_is_ok(db_put_uncommitted(inout db, k, k * 100)) { code = 21 }
                k += 1
            }
            if code == 0 and not io_is_ok(db_commit(inout db)) { code = 22 }
            // Append 5 uncommitted PUTs and flush page 2 directly without COMMIT.
            k = 901
            while k <= 905 and code == 0 {
                if not io_is_ok(db_put_uncommitted(inout db, k, 55555)) { code = 23 }
                k += 1
            }
            if code == 0 {
                // Corrupt byte inside uncommitted slot 23 (frame 21..25 are uncommitted).
                db.wal.buf.data[23 * 32 + 5] = db.wal.buf.data[23 * 32 + 5] ^ 0xAA
                if not io_is_ok(wal_flush_and_sync(inout db.wal, h2)) { code = 24 }
            }
        }
        code
    }
    if r2 != 0 { return r2 }

    let r2b = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h2, 16)
        var code: i32 = 0
        if not db.ok { code = 25 }
        else if db_wal_replayed(db) != 20 { code = 26 }
        else if not db_verify(inout db) { code = 27 }
        else {
            var k: u64 = 1
            while k <= 20 {
                var v: u64 = 0
                var found = false
                let _e = db_get(inout db, k, inout v, inout found)
                if not found or v != k * 100 { code = 28; break }
                k += 1
            }
            k = 901
            while k <= 905 and code == 0 {
                var v: u64 = 0
                var found = false
                let _e = db_get(inout db, k, inout v, inout found)
                if found { code = 29; break }
                k += 1
            }
        }
        code
    }
    return r2b
}

fn test_corrupt_btree_page() -> i32 {
    // 3. Corrupt committed B+Tree page -> detected as Corrupt (db.ok == false).
    var s3 = sim_disk_init(303, fault_config_none())
    let h3 = s3.handle()
    var root_pid: u64 = 0
    let r3 = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h3, 16)
        var code: i32 = 0
        if not db.ok { code = 30 }
        else if not io_is_ok(db_put(inout db, 42, 1337)) { code = 31 }
        else if not io_is_ok(db_checkpoint(inout db)) { code = 32 }
        else { root_pid = db.sb.root_page_id }
        code
    }
    if r3 != 0 { return r3 }
    var pg = page_buf_zero()
    if not io_is_ok(s3.read_page(root_pid, inout pg)) { return 33 }
    pg.data[100] = pg.data[100] ^ 0x01
    if not io_is_ok(s3.write_page(root_pid, pg)) { return 34 }
    if not io_is_ok(s3.sync()) { return 35 }
    let r3b = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h3, 16)
        var code: i32 = 0
        if db.ok { code = 36 }
        code
    }
    return r3b
}

fn main() -> i32 {
    let a = test_sb_fallback()
    if a != 0 { return a }
    let b = test_torn_wal()
    if b != 0 { return b }
    return test_corrupt_btree_page()
}
`
	srcPath := filepath.Join(dir, "sb_wal.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone3Targets(t, pillc, root, srcPath, true)
}

func TestMilestone3BufferPoolAnd100kBtreeWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	winPath := strings.ReplaceAll(filepath.Join(dir, "btree100k.db"), "\\", "/")
	linPath := fmt.Sprintf("/tmp/pill_m3_btree_%d.db", os.Getpid())

	makeSrc := func(dbPath string, count uint64) string {
		return fmt.Sprintf(`
import std.core.fs { * }
import std.io.block { * }
import std.db.db { * }

fn main() -> i32 {
    let p = "%s"
    let n: u64 = %d
    var dev = direct_file_open(p, FILE_RDWR() | FILE_CREAT() | FILE_TRUNC())
    if not dev.is_valid() { return 1 }
    let h = dev.handle()
    let rc = ply BlockDevice(direct_read_page, direct_write_page, direct_sync, direct_num_pages, direct_truncate_pages) {
        var db = db_open(h, 16)
        var code: i32 = 0
        if not db.ok { code = 2 }
        else {
            var i: u64 = 0
            while i < n and code == 0 {
                var key = i
                if i >= n / 2 {
                    // Scramble second half with coprime permutation to force random splits.
                    key = (n / 2) + (((i - n / 2) * 7919) %% (n / 2))
                }
                if not io_is_ok(db_put_uncommitted(inout db, key, key * 3 + 5)) { code = 3 }
                if ((i + 1) %% 1000) == 0 and code == 0 {
                    if not io_is_ok(db_commit(inout db)) { code = 4 }
                }
                i += 1
            }
            if code == 0 and not io_is_ok(db_commit(inout db)) { code = 5 }
            if code == 0 and db_key_count(db) != n { code = 6 }

            // Verify every key reads back accurately under heavy 16-frame eviction.
            i = 0
            while i < n and code == 0 {
                var v: u64 = 0
                var found = false
                if not io_is_ok(db_get(inout db, i, inout v, inout found)) { code = 7 }
                else if not found or v != i * 3 + 5 { code = 8 }
                i += 1
            }
            // Exercise pea zero-alloc cached lookup API.
            var cv: u64 = 0
            let _c = db_get_cached(db, 0, inout cv)

            // Delete 20%% of keys (i %% 5 == 0).
            i = 0
            while i < n and code == 0 {
                if (i %% 5) == 0 {
                    if not io_is_ok(db_delete_uncommitted(inout db, i)) { code = 9 }
                    if ((i + 5) %% 1000) == 0 and code == 0 {
                        if not io_is_ok(db_commit(inout db)) { code = 10 }
                    }
                }
                i += 1
            }
            if code == 0 and not io_is_ok(db_commit(inout db)) { code = 11 }
            if code == 0 and not io_is_ok(db_checkpoint(inout db)) { code = 12 }
            if code == 0 and not db_verify(inout db) { code = 13 }
        }
        code
    }
    if rc != 0 { return rc }
    let _c1 = direct_file_close(inout dev)

    // Reopen and verify persisted state.
    var dev2 = direct_file_open(p, FILE_RDONLY())
    if not dev2.is_valid() { return 14 }
    let h2 = dev2.handle()
    let rc2 = ply BlockDevice(direct_read_page, direct_write_page, direct_sync, direct_num_pages, direct_truncate_pages) {
        var db = db_open(h2, 16)
        var code: i32 = 0
        if not db.ok { code = 15 }
        else if db_key_count(db) != n - (n / 5) { code = 16 }
        else if not db_verify(inout db) { code = 17 }
        else {
            var i: u64 = 0
            while i < n {
                var v: u64 = 0
                var found = false
                let _e = db_get(inout db, i, inout v, inout found)
                if (i %% 5) == 0 {
                    if found { code = 18; break }
                } else {
                    if not found or v != i * 3 + 5 { code = 19; break }
                }
                i += 1
            }
        }
        code
    }
    let _c2 = direct_file_close(inout dev2)
    return rc2
}
`, dbPath, count)
	}

	// Full 100K keys on Windows MIR and Linux ELF64; 5K keys on --check-memory guard-page mode.
	winSrc := filepath.Join(dir, "btree_win.pill")
	if err := os.WriteFile(winSrc, []byte(makeSrc(winPath, 100000)), 0644); err != nil {
		t.Fatal(err)
	}
	winExe := filepath.Join(dir, "btree_win.exe")
	cw := exec.Command(pillc, "build", winSrc, "-o", winExe)
	cw.Dir = root
	if out, err := cw.CombinedOutput(); err != nil {
		t.Fatalf("win 100k btree build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(winExe).CombinedOutput(); err != nil {
		t.Fatalf("win 100k btree run failed: %v\n%s", err, out)
	}

	chkPath := strings.ReplaceAll(filepath.Join(dir, "btree5k_chk.db"), "\\", "/")
	chkSrc := filepath.Join(dir, "btree_chk.pill")
	if err := os.WriteFile(chkSrc, []byte(makeSrc(chkPath, 5000)), 0644); err != nil {
		t.Fatal(err)
	}
	chkExe := filepath.Join(dir, "btree_chk.exe")
	cc := exec.Command(pillc, "build", "--check-memory", chkSrc, "-o", chkExe)
	cc.Dir = root
	if out, err := cc.CombinedOutput(); err != nil {
		t.Fatalf("win --check-memory btree build failed: %v\n%s", err, out)
	}
	if out, err := exec.Command(chkExe).CombinedOutput(); err != nil {
		t.Fatalf("win --check-memory btree run failed: %v\n%s", err, out)
	}

	if wslAvailable() {
		t.Cleanup(func() {
			_ = exec.Command("wsl", "bash", "-lc", fmt.Sprintf("rm -f '%s'", linPath)).Run()
		})
		linSrc := filepath.Join(dir, "btree_lin.pill")
		if err := os.WriteFile(linSrc, []byte(makeSrc(linPath, 100000)), 0644); err != nil {
			t.Fatal(err)
		}
		linBin := filepath.Join(dir, "btree_lin")
		cl := exec.Command(pillc, "build", "--target=linux", linSrc, "-o", linBin)
		cl.Dir = root
		if out, err := cl.CombinedOutput(); err != nil {
			t.Fatalf("linux 100k btree build failed: %v\n%s", err, out)
		}
		if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
			t.Fatalf("linux 100k btree run exit=%d\n%s", rc, out)
		}
	} else {
		t.Logf("WSL unavailable; skipping Linux 100k btree test")
	}
}

func TestMilestone3VectorizedScanAndAvx2DisasmWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.io.block { * }
import std.sim.disk { * }
import std.db.scan { * }
import std.db.db { * }

fn main() -> i32 {
    // 1. Direct kernel checks including MSB-set u64 boundaries and lengths 0..250.
    var vals: [u64; 250] = [0; 250]
    vals[0] = 0
    vals[1] = 1
    vals[2] = 0x7FFFFFFFFFFFFFFF
    vals[3] = 0x8000000000000000
    vals[4] = 0xFFFFFFFFFFFFFFFE
    vals[5] = 0xFFFFFFFFFFFFFFFF
    var i: usize = 6
    while i < 250 {
        vals[i] = u64(i * 10007 + 13)
        i += 1
    }
    let thresholds: [u64; 6] = [0, 1, 0x7FFFFFFFFFFFFFFF, 0x8000000000000000, 0xFFFFFFFFFFFFFFFE, 0xFFFFFFFFFFFFFFFF]
    let lens: [usize; 8] = [0, 1, 3, 4, 5, 7, 16, 250]
    var li: usize = 0
    while li < 8 {
        let n = lens[li]
        unsafe {
            if leaf_sum_vals_plow(&vals[0], n) != leaf_sum_vals_scalar(&vals[0], n) { return 1 }
            var ti: usize = 0
            while ti < 6 {
                let th = thresholds[ti]
                if leaf_count_gt_plow(&vals[0], n, th) != leaf_count_gt_scalar(&vals[0], n, th) {
                    return 2 + i32(ti)
                }
                ti += 1
            }
        }
        li += 1
    }

    // 2. Full B+Tree range scan parity across 20 sub-ranges over 10,000 keys.
    var sim = sim_disk_init(314159, fault_config_none())
    let h = sim.handle()
    let rc = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var db = db_open(h, 32)
        var code: i32 = 0
        if not db.ok { code = 10 }
        else {
            var k: u64 = 0
            while k < 10000 and code == 0 {
                if not io_is_ok(db_put_uncommitted(inout db, k, k * 7 + 3)) { code = 11 }
                if ((k + 1) % 500) == 0 and code == 0 {
                    if not io_is_ok(db_commit(inout db)) { code = 12 }
                }
                k += 1
            }
            if code == 0 and not io_is_ok(db_commit(inout db)) { code = 13 }

            var r: u64 = 0
            while r < 20 and code == 0 {
                let lo = r * 493
                var hi = lo + (r * 719)
                if hi > 10500 { hi = 10500 }
                if r == 19 {
                    // Empty inverted range check.
                    var es: u64 = 99
                    if not io_is_ok(db_range_sum(inout db, 500, 100, inout es)) or es != 0 { code = 14 }
                } else {
                    var s_plow: u64 = 0
                    var s_scal: u64 = 0
                    var c_plow: u64 = 0
                    var c_scal: u64 = 0
                    let th = lo * 7 + 500
                    if not io_is_ok(db_range_sum(inout db, lo, hi, inout s_plow)) { code = 15 }
                    if not io_is_ok(db_range_sum_scalar(inout db, lo, hi, inout s_scal)) { code = 16 }
                    if s_plow != s_scal { code = 17 }
                    if not io_is_ok(db_range_count_gt(inout db, lo, hi, th, inout c_plow)) { code = 18 }
                    if not io_is_ok(db_range_count_gt_scalar(inout db, lo, hi, th, inout c_scal)) { code = 19 }
                    if c_plow != c_scal { code = 20 }
                }
                r += 1
            }
        }
        code
    }
    return rc
}
`
	srcPath := filepath.Join(dir, "scan_avx2.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	linBin := runMilestone3Targets(t, pillc, root, srcPath, true)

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
		for _, want := range []string{"vpaddq", "vmovdqu", "vpsrlq", "vpand", "vpxor"} {
			if !strings.Contains(dis, want) {
				t.Fatalf("objdump -D missing expected AVX2 scan instruction %q", want)
			}
		}
	}
}

func TestMilestone3DstCrashFuzzerWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `
import std.db.fuzz_dst { * }

fn main() -> i32 {
    let res = dst_run_many(1, 100, 150, 16)
    if not res.ok {
        return res.err_code
    }
    return 0
}
`
	srcPath := filepath.Join(dir, "dst_ci.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	runMilestone3Targets(t, pillc, root, srcPath, true)
}
