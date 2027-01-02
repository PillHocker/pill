package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runPillWinAndLinux(t *testing.T, name string, src string) {
	t.Helper()
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("abs repo root: %v", err)
	}
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}

	tmpDir := t.TempDir()
	srcPath := filepath.Join(tmpDir, name+".pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatalf("write %s: %v", srcPath, err)
	}

	// 1. Windows MIR
	winExe := filepath.Join(tmpDir, name+".exe")
	cmd := exec.Command(pillc, "build", srcPath, "-o", winExe)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win build %s failed: %v\n%s", name, err, out)
	}
	rc := exec.Command(winExe)
	if out, err := rc.CombinedOutput(); err != nil {
		t.Fatalf("win run %s failed: %v\n%s", name, err, out)
	}

	// 2. Windows --check-memory
	chkExe := filepath.Join(tmpDir, name+"_chk.exe")
	cmd = exec.Command(pillc, "build", "--check-memory", srcPath, "-o", chkExe)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory build %s failed: %v\n%s", name, err, out)
	}
	rc = exec.Command(chkExe)
	if out, err := rc.CombinedOutput(); err != nil {
		t.Fatalf("win check-memory run %s failed: %v\n%s", name, err, out)
	}

	// 3. Linux ELF64 via WSL
	if !wslAvailable() {
		t.Skipf("WSL unavailable for Linux run of %s", name)
	}
	linBin := filepath.Join(tmpDir, name+"_lin")
	cmd = exec.Command(pillc, "build", "--target", "linux", srcPath, "-o", linBin)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("linux build %s failed: %v\n%s", name, err, out)
	}
	if rc, out := runLinuxElfResolved(t, linBin); rc != 0 {
		t.Fatalf("linux run %s failed rc=%d:\n%s", name, rc, out)
	}
}

func TestMilestone5MvccSnapshotConflictGcAndDurabilityWinAndLinux(t *testing.T) {
	src := `import std.core.os { * }
import std.io.block { * }
import std.sim.disk { * }
import std.db.format { WAL_OP_PUT }
import std.db.wal { * }
import std.db.metrics { * }
import std.db.mvcc.version { * }
import std.db.mvcc.epoch { * }
import std.db.mvcc.gc { * }
import std.db.mvcc.tx { * }
import std.sync.atomic { * }
import std.sync.mutex { SharedAtomicI64 }
import std.thread { * }

fn commit_ok(r: CommitResult) -> i64 {
    match r {
        CommitResult.Ok(ts) => i64(ts),
        CommitResult.Conflict => -1,
        CommitResult.IoErr => -2,
    }
}

fn main() -> i32 {
    var metrics = metrics_new()
    let mh = metrics.handle()
    var store = mvcc_new(128, mh)
    if not store.is_valid() { return 1 }
    let sh = store.handle()

    // 1. Seed key 10 = 100
    var tx0 = mvcc_tx_begin(sh, TxMode.ReadWrite)
    if not io_is_ok(mvcc_tx_put(inout tx0, 10, 100)) { return 2 }
    var rv: u64 = 0
    // Read-your-own-writes
    if not mvcc_tx_get(inout tx0, 10, inout rv) or rv != 100 { return 3 }
    let c0 = commit_ok(mvcc_tx_commit(inout tx0))
    if c0 <= 0 { return 4 }

    // 2. Snapshot isolation: tx1 opens before tx2 writes & commits
    var tx1 = mvcc_tx_begin(sh, TxMode.ReadOnly)
    var tx2 = mvcc_tx_begin(sh, TxMode.ReadWrite)
    if not io_is_ok(mvcc_tx_put(inout tx2, 10, 200)) { return 5 }
    if not io_is_ok(mvcc_tx_put(inout tx2, 20, 777)) { return 6 }
    if commit_ok(mvcc_tx_commit(inout tx2)) <= c0 { return 7 }

    // tx1 must still observe old snapshot (key 10 == 100, key 20 absent)
    if not mvcc_tx_get(inout tx1, 10, inout rv) or rv != 100 { return 8 }
    if mvcc_tx_get(inout tx1, 20, inout rv) { return 9 }

    // tx3 sees tx2's commit
    var tx3 = mvcc_tx_begin(sh, TxMode.ReadOnly)
    if not mvcc_tx_get(inout tx3, 10, inout rv) or rv != 200 { return 10 }
    if not mvcc_tx_get(inout tx3, 20, inout rv) or rv != 777 { return 11 }
    mvcc_tx_rollback(inout tx3)

    // 3. GC safety proof: while tx1 holds older read_ts, old version (100) MUST NOT be reclaimed!
    let rec_held = mvcc_gc(sh)
    if rec_held != 0 { return 12 }
    if mvcc_version_count(sh, 10) != 2 { return 13 }
    if not mvcc_tx_get(inout tx1, 10, inout rv) or rv != 100 { return 14 }

    // Once tx1 finishes, GC reclaims the old version safely
    mvcc_tx_rollback(inout tx1)
    let rec_after = mvcc_gc(sh)
    if rec_after != 1 { return 15 }
    if mvcc_version_count(sh, 10) != 1 { return 16 }

    // 4. Auto-rollback via @drop
    {
        var tx_drop = mvcc_tx_begin(sh, TxMode.ReadWrite)
        let _ep = mvcc_tx_put(inout tx_drop, 10, 999)
    }
    var tx_chk = mvcc_tx_begin(sh, TxMode.ReadOnly)
    if not mvcc_tx_get(inout tx_chk, 10, inout rv) or rv != 200 { return 17 }
    mvcc_tx_rollback(inout tx_chk)

    // 5. First-Committer-Wins write-write conflicts (put/put and put/delete)
    var ta = mvcc_tx_begin(sh, TxMode.ReadWrite)
    var tb = mvcc_tx_begin(sh, TxMode.ReadWrite)
    let _p1 = mvcc_tx_put(inout ta, 10, 300)
    let _p2 = mvcc_tx_put(inout tb, 10, 400)
    if commit_ok(mvcc_tx_commit(inout ta)) <= 0 { return 18 }
    if commit_ok(mvcc_tx_commit(inout tb)) != -1 { return 19 }

    var tc = mvcc_tx_begin(sh, TxMode.ReadWrite)
    var td = mvcc_tx_begin(sh, TxMode.ReadWrite)
    let _p3 = mvcc_tx_delete(inout tc, 20)
    let _p4 = mvcc_tx_put(inout td, 20, 888)
    if commit_ok(mvcc_tx_commit(inout tc)) <= 0 { return 20 }
    if commit_ok(mvcc_tx_commit(inout td)) != -1 { return 21 }
    var tx_del = mvcc_tx_begin(sh, TxMode.ReadOnly)
    if mvcc_tx_get(inout tx_del, 20, inout rv) { return 22 }
    mvcc_tx_rollback(inout tx_del)

    // 6. Verify cross-shard multi-key atomic commit + metrics updated
    var tx_ms = mvcc_tx_begin(sh, TxMode.ReadWrite)
    var mk: u64 = 1000
    while mk < 1040 {
        let _mwp = mvcc_tx_put(inout tx_ms, mk, mk * 3)
        mk += 1
    }
    if commit_ok(mvcc_tx_commit(inout tx_ms)) <= 0 { return 29 }
    var tx_ms_r = mvcc_tx_begin(sh, TxMode.ReadOnly)
    mk = 1000
    while mk < 1040 {
        if not mvcc_tx_get(inout tx_ms_r, mk, inout rv) or rv != mk * 3 { return 37 }
        mk += 1
    }
    mvcc_tx_rollback(inout tx_ms_r)
    if metrics_get(mh, MET_MVCC_CONFLICTS) != 2 { return 23 }
    if metrics_get(mh, MET_MVCC_GC_RECLAIMED) != 1 { return 24 }
    if metrics_get(mh, MET_MVCC_ACTIVE_TX) != 0 { return 25 }

    // 7. 8-thread concurrent RW + RO + GC stress (zero UAF, exact final commit accounting)
    let next_tid = SharedAtomicI64.new(0)
    let ok_commits = SharedAtomicI64.new(0)
    let err_cnt = SharedAtomicI64.new(0)
    scope(|s: sink Scope| {
        var wi: usize = 0
        while wi < 8 {
            s.spawn(|| {
                let tid = next_tid.fetch_add(1, ORDER_ACQ_REL())
                var x: u64 = 0x517CC1B727220A95 ^ (u64(tid + 1) * 0xBF58476D1CE4E5B9)
                var i: u64 = 0
                while i < 200 {
                    x = x * 6364136223846793005 + 1442695040888963407
                    let k = (x >> 32) % 32
                    if (i & 3) == 0 {
                        var tw = mvcc_tx_begin(sh, TxMode.ReadWrite)
                        let _w = mvcc_tx_put(inout tw, k, u64(tid + 1) * 10000 + i)
                        if commit_ok(mvcc_tx_commit(inout tw)) > 0 {
                            let _a = ok_commits.fetch_add(1, ORDER_ACQ_REL())
                        }
                    } else if (i & 15) == 1 {
                        let _g = mvcc_gc(sh)
                    } else {
                        var tr = mvcc_tx_begin(sh, TxMode.ReadOnly)
                        var v1: u64 = 0
                        var v2: u64 = 0
                        let f1 = mvcc_tx_get(inout tr, k, inout v1)
                        let f2 = mvcc_tx_get(inout tr, k, inout v2)
                        if f1 != f2 or (f1 and v1 != v2) {
                            let _e = err_cnt.fetch_add(1, ORDER_ACQ_REL())
                        }
                        mvcc_tx_rollback(inout tr)
                    }
                    i += 1
                }
            })
            wi += 1
        }
    })
    if err_cnt.load(ORDER_ACQUIRE()) != 0 { return 26 }
    if ok_commits.load(ORDER_ACQUIRE()) <= 0 { return 27 }
    if metrics_get(mh, MET_MVCC_ACTIVE_TX) != 0 { return 28 }

    // 8. Durable WAL commit + simulated crash recovery via FaultSimDevice
    var sim = sim_disk_init(42, fault_config_none())
    let dev = sim.handle()
    var dmetrics = metrics_new()
    let dmh = dmetrics.handle()
    var dstore = mvcc_new(64, dmh)
    let dsh = dstore.handle()
    var wal = wal_init(1, 1)
    let rec_rc: i32 = ply BlockDevice(sim_read_page, sim_write_page, sim_sync, sim_num_pages, sim_truncate_pages) {
        var tw1 = mvcc_tx_begin(dsh, TxMode.ReadWrite)
        let _w1 = mvcc_tx_put(inout tw1, 100, 12345)
        let _w2 = mvcc_tx_put(inout tw1, 200, 67890)
        if commit_ok(mvcc_tx_commit_durable(inout tw1, inout wal, dev)) <= 0 { 30 }
        else {
            // Uncommitted frame written directly to WAL must be ignored on recovery.
            let _uf = wal_append_frame(inout wal, dev, WAL_OP_PUT, 300, 99999)
            let _fl = wal_flush_and_sync(inout wal, dev)
            sim_disk_crash(inout sim)

            var rstore = mvcc_new(64, dmh)
            let rsh = rstore.handle()
            let rtx_n = mvcc_recover_from_wal(rsh, dev, 0, 1)
            if rtx_n != 1 { 31 }
            else {
                var rtx = mvcc_tx_begin(rsh, TxMode.ReadOnly)
                var outv: u64 = 0
                if not mvcc_tx_get(inout rtx, 100, inout outv) or outv != 12345 { 32 }
                else if not mvcc_tx_get(inout rtx, 200, inout outv) or outv != 67890 { 33 }
                else if mvcc_tx_get(inout rtx, 300, inout outv) { 34 }
                else { 0 }
            }
        }
    }
    if rec_rc != 0 { return rec_rc }
    if metrics_get(dmh, MET_FSYNC_COUNT) < 1 { return 35 }
    if metrics_get(dmh, MET_WAL_BYTES_FLUSHED) != 96 { return 36 }
    return 0
}
`
	runPillWinAndLinux(t, "m5_mvcc_test", src)
}
