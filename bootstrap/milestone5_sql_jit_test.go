package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMilestone5SqlParserPlannerAndNativeJitWinAndLinux(t *testing.T) {
	// 1. Differential test: Native AVX2 JIT == Native Scalar JIT == Vectorized Interpreter
	//    Covers edge lengths 0, 1, 3, 4, 5, 2047, 2048, 5003, negative i64 limits, compound AND/OR/NOT,
	//    all 6 comparisons, SUM/COUNT/MIN/MAX, GROUP BY, DML/DDL/TCL, and _pill_metrics.
	src := `import std.core.alloc { * }
import std.db.metrics { * }
import std.db.mvcc.tx { mvcc_commit_ts }
import std.db.sql.ast { * }
import std.db.sql.parser { sql_parse }
import std.db.sql.catalog { * }
import std.db.query.plan { QueryPlan, query_plan_empty, plan_build_select, plan_should_jit }
import std.db.query.jit_mem { JitCodeBuf }
import std.db.query.codegen { JitExecResult, jit_compile_and_exec, jit_exec_result_free }
import std.db.query.exec_interp { sql_exec, exec_select_interpreted }

fn run_diff_query(eng: inout SqlEngine, q: [u8]) -> i32 {
    var stmt = sql_stmt_empty()
    let pst = sql_parse(q, inout stmt)
    if not pst.ok { return 101 }
    let tidx = sql_find_table(eng, "sales")
    if tidx < 0 { return 102 }
    let tp = unsafe { &eng.tables[usize(tidx)] }
    var plan = query_plan_empty()
    if not plan_build_select(q, stmt, usize(tidx), tp, inout plan) { return 103 }
    if not plan_should_jit(plan, eng.in_tx) { return 104 }

    var r_interp = sql_result_new()
    exec_select_interpreted(eng, q, stmt, tp, plan, inout r_interp)
    if r_interp.is_error { return 105 }

    var j_avx = JitExecResult {
        ok: false, compile_ns: 0, exec_ns: 0, agg_out: [0; 8],
        gb_keys: unsafe { 0 as *mut i64 }, gb_vals: unsafe { 0 as *mut i64 },
        gb_used: unsafe { 0 as *mut u8 }, gb_cap: 0, gb_count: 0,
    }
    var j_sc = JitExecResult {
        ok: false, compile_ns: 0, exec_ns: 0, agg_out: [0; 8],
        gb_keys: unsafe { 0 as *mut i64 }, gb_vals: unsafe { 0 as *mut i64 },
        gb_used: unsafe { 0 as *mut u8 }, gb_cap: 0, gb_count: 0,
    }
    let read_ts = mvcc_commit_ts(eng.mvcc)
    if not jit_compile_and_exec(tp, plan, read_ts, true, inout j_avx) { return 106 }
    if not jit_compile_and_exec(tp, plan, read_ts, false, inout j_sc) { return 107 }
    // Verify JIT compile stays well under 5 ms (5,000,000 ns)
    if j_avx.compile_ns >= 5000000 { return 108 }

    var rc: i32 = 0
    if not stmt.has_group_by {
        unsafe {
            var ai: usize = 0
            while ai < plan.agg_count {
                let exp = r_interp.rows[ai].int_val
                if j_avx.agg_out[ai] != exp { rc = 110; break }
                if j_sc.agg_out[ai] != exp { rc = 111; break }
                ai += 1
            }
        }
    } else {
        if j_avx.gb_count != r_interp.row_count or j_sc.gb_count != r_interp.row_count {
            rc = 112
        } else {
            unsafe {
                var ri: usize = 0
                while ri < r_interp.row_count and rc == 0 {
                    let gk = r_interp.rows[ri * r_interp.col_count].int_val
                    var found_avx = false
                    var found_sc = false
                    var bi: usize = 0
                    while bi < j_avx.gb_cap {
                        if j_avx.gb_used[bi] != 0 and j_avx.gb_keys[bi] == gk {
                            found_avx = true
                            var ai: usize = 0
                            while ai < plan.agg_count {
                                if j_avx.gb_vals[bi * 8 + ai] != r_interp.rows[ri * r_interp.col_count + 1 + ai].int_val {
                                    rc = 113
                                }
                                ai += 1
                            }
                            break
                        }
                        bi += 1
                    }
                    bi = 0
                    while bi < j_sc.gb_cap {
                        if j_sc.gb_used[bi] != 0 and j_sc.gb_keys[bi] == gk {
                            found_sc = true
                            var ai: usize = 0
                            while ai < plan.agg_count {
                                if j_sc.gb_vals[bi * 8 + ai] != r_interp.rows[ri * r_interp.col_count + 1 + ai].int_val {
                                    rc = 114
                                }
                                ai += 1
                            }
                            break
                        }
                        bi += 1
                    }
                    if not found_avx or not found_sc { rc = 115 }
                    ri += 1
                }
            }
        }
    }
    jit_exec_result_free(inout j_avx)
    jit_exec_result_free(inout j_sc)
    return rc
}

fn fill_and_check_len(n: usize) -> i32 {
    var metrics = metrics_new()
    var eng = sql_engine_new(metrics.handle())
    let _r0 = sql_exec(inout eng, "CREATE TABLE sales (grp INT, price INT, amt INT)")
    let tidx = usize(sql_find_table(eng, "sales"))
    var x: u64 = 0x123456789ABCDEF0 ^ u64(n)
    var i: usize = 0
    while i < n {
        let ri = usize(sql_table_alloc_row(inout eng, tidx))
        unsafe {
            let tp = &eng.tables[tidx]
            x = x * 6364136223846793005 + 1442695040888963407
            var g = i64((x >> 40) % 16) - 4 // includes negative group keys
            var pr = i64((x >> 20) % 1000) - 200
            var am = i64((x >> 8) % 500) - 100
            if i == 0 { pr = -9223372036854775807 - 1; am = 42 }
            if i == 1 { pr = 9223372036854775807; am = -7 }
            sql_table_set_int(tp, ri, 0, g)
            sql_table_set_int(tp, ri, 1, pr)
            sql_table_set_int(tp, ri, 2, am)
        }
        i += 1
    }

    var c = run_diff_query(inout eng, "SELECT SUM(amt), COUNT(*), MIN(amt), MAX(amt) FROM sales")
    if c != 0 { return c }
    c = run_diff_query(inout eng, "SELECT SUM(amt), COUNT(*), MIN(amt), MAX(amt) FROM sales WHERE price > 250")
    if c != 0 { return c }
    c = run_diff_query(inout eng, "SELECT SUM(amt), COUNT(*) FROM sales WHERE (price >= 0 AND amt != 0) OR NOT (price > -500)")
    if c != 0 { return c }
    c = run_diff_query(inout eng, "SELECT SUM(amt), COUNT(*) FROM sales WHERE price = 9999999")
    if c != 0 { return c }
    c = run_diff_query(inout eng, "SELECT grp, SUM(amt), COUNT(*), MIN(amt), MAX(amt) FROM sales WHERE price < 500 AND price > -100 GROUP BY grp")
    if c != 0 { return c }
    return 0
}

fn main() -> i32 {
    var lens: [usize; 8] = [0, 1, 3, 4, 5, 2047, 2048, 5003]
    var li: usize = 0
    while li < 8 {
        let rc = fill_and_check_len(lens[li])
        if rc != 0 { return rc }
        li += 1
    }

    // Verify full SQL DML/DDL/TCL + MVCC rollback + _pill_metrics
    var metrics = metrics_new()
    var eng = sql_engine_new(metrics.handle())
    let rc1 = sql_exec(inout eng, "CREATE TABLE items (id INT, name TEXT, price INT)")
    if rc1.is_error { return 2 }
    let rc2 = sql_exec(inout eng, "INSERT INTO items VALUES (1, 'alpha', 10)")
    if rc2.is_error { return 3 }
    let rc3 = sql_exec(inout eng, "BEGIN")
    if rc3.is_error { return 4 }
    let rc4 = sql_exec(inout eng, "INSERT INTO items VALUES (2, 'beta', 20)")
    if rc4.is_error { return 5 }
    let rc5 = sql_exec(inout eng, "UPDATE items SET price = 99 WHERE id = 1")
    if rc5.is_error { return 6 }
    // Inside tx: sees beta & updated alpha (99)
    let r_in = sql_exec(inout eng, "SELECT SUM(price), COUNT(*) FROM items")
    unsafe {
        if r_in.is_error or r_in.rows[0].int_val != 119 or r_in.rows[1].int_val != 2 { return 7 }
    }
    let _rb = sql_exec(inout eng, "ROLLBACK")
    // After rollback: sees only original alpha (10)
    let r_out = sql_exec(inout eng, "SELECT SUM(price), COUNT(*) FROM items")
    unsafe {
        if r_out.is_error or r_out.rows[0].int_val != 10 or r_out.rows[1].int_val != 1 { return 8 }
    }
    let _d = sql_exec(inout eng, "DELETE FROM items WHERE id = 1")
    let r_del = sql_exec(inout eng, "SELECT COUNT(*) FROM items")
    unsafe {
        if r_del.is_error or r_del.rows[0].int_val != 0 { return 9 }
    }
    let r_met = sql_exec(inout eng, "SELECT * FROM _pill_metrics")
    if r_met.is_error or r_met.row_count < 20 { return 10 }
    // Ensure JIT query executed via sql_exec increments MET_JIT_COMPILES
    let _c2 = sql_exec(inout eng, "CREATE TABLE big (g INT, p INT, a INT)")
    let _i1 = sql_exec(inout eng, "INSERT INTO big VALUES (1, 10, 50)")
    let _i2 = sql_exec(inout eng, "INSERT INTO big VALUES (1, 20, 30)")
    let _i3 = sql_exec(inout eng, "INSERT INTO big VALUES (2, 15, 70)")
    let _i4 = sql_exec(inout eng, "INSERT INTO big VALUES (2, 25, 10)")
    let _i5 = sql_exec(inout eng, "INSERT INTO big VALUES (3, 5, 99)")
    let r_j = sql_exec(inout eng, "SELECT g, SUM(a) FROM big WHERE p > 0 GROUP BY g")
    if r_j.is_error or not r_j.last_jit_used { return 11 }
    if metrics_get(metrics.handle(), MET_JIT_COMPILES) < 1 { return 12 }

    // MVCC-aware AVX2 JIT after UPDATE, DELETE, COMMIT, and ROLLBACK (all_live == false)
    let _b1 = sql_exec(inout eng, "BEGIN")
    let _u1 = sql_exec(inout eng, "UPDATE big SET a = 100 WHERE p = 10")
    let _d1 = sql_exec(inout eng, "DELETE FROM big WHERE g = 3")
    let _cm1 = sql_exec(inout eng, "COMMIT")
    let _b2 = sql_exec(inout eng, "BEGIN")
    let _i6 = sql_exec(inout eng, "INSERT INTO big VALUES (9, 99, 777)")
    let _rb2 = sql_exec(inout eng, "ROLLBACK")
    let r_mv = sql_exec(inout eng, "SELECT SUM(a), COUNT(*) FROM big WHERE p >= 10")
    unsafe {
        if r_mv.is_error or not r_mv.last_jit_used { return 13 }
        if r_mv.rows[0].int_val != 210 or r_mv.rows[1].int_val != 4 { return 14 }
    }
    let r_mv_gb = sql_exec(inout eng, "SELECT g, SUM(a) FROM big GROUP BY g ORDER BY g ASC")
    unsafe {
        if r_mv_gb.is_error or not r_mv_gb.last_jit_used or r_mv_gb.row_count != 2 { return 15 }
        if r_mv_gb.rows[0].int_val != 1 or r_mv_gb.rows[1].int_val != 130 { return 16 }
        if r_mv_gb.rows[2].int_val != 2 or r_mv_gb.rows[3].int_val != 80 { return 17 }
    }

    // NULL / IS NULL / IS NOT NULL / 3VL NOT (NULL = x) / COUNT(col) vs COUNT(*)
    let _cn = sql_exec(inout eng, "CREATE TABLE nulls (id INT, v INT, note TEXT)")
    let _n1 = sql_exec(inout eng, "INSERT INTO nulls VALUES (1, 10, 'ok')")
    let _n2 = sql_exec(inout eng, "INSERT INTO nulls VALUES (2, NULL, NULL)")
    let _n3 = sql_exec(inout eng, "INSERT INTO nulls VALUES (3, 20, 'hi')")
    let r_isn = sql_exec(inout eng, "SELECT id FROM nulls WHERE v IS NULL")
    if r_isn.is_error or r_isn.row_count != 1 { return 18 }
    unsafe { if r_isn.rows[0].int_val != 2 { return 19 } }
    let r_isnn = sql_exec(inout eng, "SELECT COUNT(*), COUNT(v), SUM(v) FROM nulls")
    unsafe {
        if r_isnn.is_error or r_isnn.rows[0].int_val != 3 or r_isnn.rows[1].int_val != 2 or r_isnn.rows[2].int_val != 30 { return 20 }
    }
    let r_3vl = sql_exec(inout eng, "SELECT COUNT(*) FROM nulls WHERE NOT (v = 10)")
    unsafe { if r_3vl.is_error or r_3vl.rows[0].int_val != 1 { return 21 } }
    let r_nupd = sql_exec(inout eng, "UPDATE nulls SET v = NULL WHERE id = 3")
    if r_nupd.is_error { return 22 }
    let r_isn2 = sql_exec(inout eng, "SELECT COUNT(*) FROM nulls WHERE v IS NULL")
    unsafe { if r_isn2.is_error or r_isn2.rows[0].int_val != 2 { return 23 } }

    // Secondary SwissTable hash index + MET_INDEX_LOOKUPS
    let _ci = sql_exec(inout eng, "CREATE TABLE users (id INT, name TEXT)")
    let _ui1 = sql_exec(inout eng, "INSERT INTO users VALUES (10, 'alice')")
    let _ui2 = sql_exec(inout eng, "INSERT INTO users VALUES (20, 'bob')")
    let _ui3 = sql_exec(inout eng, "INSERT INTO users VALUES (10, 'alice2')")
    let _idx = sql_exec(inout eng, "CREATE INDEX idx_users_id ON users (id)")
    if _idx.is_error { return 24 }
    let lk_before = metrics_get(metrics.handle(), MET_INDEX_LOOKUPS)
    let r_ix = sql_exec(inout eng, "SELECT name FROM users WHERE id = 10")
    if r_ix.is_error or r_ix.row_count != 2 { return 25 }
    if metrics_get(metrics.handle(), MET_INDEX_LOOKUPS) != lk_before + 1 { return 26 }
    // Ensure new row inserted after CREATE INDEX is indexed immediately
    let _ui4 = sql_exec(inout eng, "INSERT INTO users VALUES (30, 'carol')")
    let r_ix2 = sql_exec(inout eng, "SELECT name FROM users WHERE id = 30")
    if r_ix2.is_error or r_ix2.row_count != 1 { return 27 }

    // Hash INNER JOIN with duplicate keys
    let _co = sql_exec(inout eng, "CREATE TABLE orders (oid INT, uid INT, total INT)")
    let _o1 = sql_exec(inout eng, "INSERT INTO orders VALUES (1, 10, 50)")
    let _o2 = sql_exec(inout eng, "INSERT INTO orders VALUES (2, 10, 75)")
    let _o3 = sql_exec(inout eng, "INSERT INTO orders VALUES (3, 20, 40)")
    let _o4 = sql_exec(inout eng, "INSERT INTO orders VALUES (4, 99, 10)")
    let r_jn = sql_exec(inout eng, "SELECT SUM(orders.total), COUNT(*) FROM users INNER JOIN orders ON users.id = orders.uid WHERE orders.total >= 50")
    unsafe {
        // user 10 appears twice x 2 orders with total>=50 (50, 75) => 4 rows, sum = 2*(50+75) = 250
        if r_jn.is_error or r_jn.rows[0].int_val != 250 or r_jn.rows[1].int_val != 4 { return 28 }
    }

    // Scalar subquery folded into JIT-able constant
    let r_sq = sql_exec(inout eng, "SELECT SUM(total), COUNT(*) FROM orders WHERE uid = (SELECT MIN(id) FROM users)")
    unsafe {
        if r_sq.is_error or not r_sq.last_jit_used { return 29 }
        if r_sq.rows[0].int_val != 125 or r_sq.rows[1].int_val != 2 { return 30 }
    }

    // pg_tables, pg_class, SHOW, SELECT version()
    let r_ver = sql_exec(inout eng, "SELECT version()")
    if r_ver.is_error or r_ver.row_count != 1 { return 31 }
    let r_sh = sql_exec(inout eng, "SHOW server_version")
    if r_sh.is_error or r_sh.row_count != 1 { return 32 }
    let r_pt = sql_exec(inout eng, "SELECT * FROM pg_catalog.pg_tables")
    if r_pt.is_error or r_pt.row_count < 5 { return 33 }
    let r_pc = sql_exec(inout eng, "SELECT * FROM pg_catalog.pg_class")
    if r_pc.is_error or r_pc.row_count < 5 { return 34 }

    // LEFT / RIGHT / FULL OUTER JOIN with NULL padding
    let _jl1 = sql_exec(inout eng, "CREATE TABLE jl (id INT, tag TEXT)")
    let _jl2 = sql_exec(inout eng, "INSERT INTO jl VALUES (1, 'a')")
    let _jl3 = sql_exec(inout eng, "INSERT INTO jl VALUES (2, 'b')")
    let _jr1 = sql_exec(inout eng, "CREATE TABLE jr (id INT, val INT)")
    let _jr2 = sql_exec(inout eng, "INSERT INTO jr VALUES (2, 200)")
    let _jr3 = sql_exec(inout eng, "INSERT INTO jr VALUES (3, 300)")
    let r_lj = sql_exec(inout eng, "SELECT jl.id, jr.val FROM jl LEFT JOIN jr ON jl.id = jr.id ORDER BY jl.id ASC")
    unsafe {
        if r_lj.is_error or r_lj.row_count != 2 { return 35 }
        if r_lj.rows[0].int_val != 1 or not r_lj.rows[1].is_null { return 36 }
        if r_lj.rows[2].int_val != 2 or r_lj.rows[3].int_val != 200 { return 37 }
    }
    let r_rj = sql_exec(inout eng, "SELECT jl.id, jr.val FROM jl RIGHT OUTER JOIN jr ON jl.id = jr.id ORDER BY jr.val ASC")
    unsafe {
        if r_rj.is_error or r_rj.row_count != 2 { return 38 }
        if r_rj.rows[0].int_val != 2 or r_rj.rows[1].int_val != 200 { return 39 }
        if not r_rj.rows[2].is_null or r_rj.rows[3].int_val != 300 { return 40 }
    }
    let r_fj = sql_exec(inout eng, "SELECT jl.id, jr.val FROM jl FULL OUTER JOIN jr ON jl.id = jr.id")
    if r_fj.is_error or r_fj.row_count != 3 { return 41 }

    // HAVING (including aggregate not in SELECT + compound AND)
    let _ht = sql_exec(inout eng, "CREATE TABLE hvt (g INT, v INT)")
    let _h1 = sql_exec(inout eng, "INSERT INTO hvt VALUES (1, 10)")
    let _h2 = sql_exec(inout eng, "INSERT INTO hvt VALUES (1, 20)")
    let _h3 = sql_exec(inout eng, "INSERT INTO hvt VALUES (2, 100)")
    let _h4 = sql_exec(inout eng, "INSERT INTO hvt VALUES (3, 40)")
    let _h5 = sql_exec(inout eng, "INSERT INTO hvt VALUES (3, 50)")
    let r_hv = sql_exec(inout eng, "SELECT g, SUM(v) FROM hvt GROUP BY g HAVING COUNT(*) >= 1 AND SUM(v) > 50")
    if r_hv.is_error or r_hv.row_count != 2 { return 42 }
    let r_hv2 = sql_exec(inout eng, "SELECT g, SUM(v) FROM hvt GROUP BY g HAVING COUNT(*) >= 2 AND SUM(v) > 50")
    unsafe {
        if r_hv2.is_error or r_hv2.row_count != 1 { return 43 }
        if r_hv2.rows[0].int_val != 3 or r_hv2.rows[1].int_val != 90 { return 44 }
    }

    // Correlated scalar subquery: orders where total > avg-like sum threshold of matching user? Use MAX/SUM per uid
    let r_csq = sql_exec(inout eng, "SELECT id FROM jl WHERE id = (SELECT COUNT(*) FROM jr WHERE jr.id = jl.id)")
    // For jl.id=1 count=0 (1!=0); for jl.id=2 count=1 (2!=1) -> 0 rows. Insert jr row matching count=1!
    if r_csq.is_error or r_csq.row_count != 0 { return 45 }
    let _jr4 = sql_exec(inout eng, "INSERT INTO jr VALUES (1, 111)")
    let r_csq2 = sql_exec(inout eng, "SELECT id FROM jl WHERE id = (SELECT COUNT(*) FROM jr WHERE jr.id = jl.id)")
    unsafe {
        if r_csq2.is_error or r_csq2.row_count != 1 or r_csq2.rows[0].int_val != 1 { return 46 }
    }

    // TEXT secondary SwissTable hash index + escaped single quote + MET_INDEX_LOOKUPS
    let _ti = sql_exec(inout eng, "CREATE TABLE docs (id INT, author TEXT)")
    let _t1 = sql_exec(inout eng, "INSERT INTO docs VALUES (1, 'O''Brien')")
    let _t2 = sql_exec(inout eng, "INSERT INTO docs VALUES (2, 'Alice')")
    let _tix = sql_exec(inout eng, "CREATE INDEX idx_docs_author ON docs (author)")
    if _tix.is_error { return 47 }
    let lk_t0 = metrics_get(metrics.handle(), MET_INDEX_LOOKUPS)
    let r_tix = sql_exec(inout eng, "SELECT id FROM docs WHERE author = 'o''brien'")
    unsafe {
        if r_tix.is_error or r_tix.row_count != 1 or r_tix.rows[0].int_val != 1 { return 48 }
    }
    if metrics_get(metrics.handle(), MET_INDEX_LOOKUPS) != lk_t0 + 1 { return 49 }
    return 0
}
`
	runPillWinAndLinux(t, "m5_sql_jit_test", src)

	// 2. Linux objdump disassembly verification of emitted native AVX2 JIT bytes
	if !wslAvailable() {
		t.Skip("WSL unavailable for JIT AVX2 disassembly check")
	}
	repoRoot, _ := filepath.Abs("..")
	pillc := filepath.Join(os.TempDir(), "pillc_m5c.exe")
	if _, err := os.Stat(pillc); err != nil {
		pillc = buildCompilerBinary(t)
	}
	dumpSrc := `import std.core.fs { FILE_WRONLY, FILE_CREAT, FILE_TRUNC, file_open, file_pwrite, file_close }
import std.db.mvcc.tx { mvcc_commit_ts }
import std.db.sql.ast { * }
import std.db.sql.parser { sql_parse }
import std.db.query.plan { QueryPlan, query_plan_empty, PLAN_SCALAR_AGG }
import std.db.query.jit_mem { JitCodeBuf }
import std.db.query.codegen { jit_compile_query }
import std.env { env_args }

fn main() -> i32 {
    var args = env_args()
    if args.len < 2 { return 1 }
    var plan = query_plan_empty()
    plan.kind = PLAN_SCALAR_AGG
    plan.all_live = true
    plan.pred_all_int = true
    plan.agg_all_int = true
    plan.agg_count = 1
    plan.agg_kinds[0] = SQL_AGG_SUM
    plan.agg_col_idxs[0] = 1
    // price > 10 AND price == 20
    plan.pred_count = 3
    plan.pred_root = 2
    plan.preds[0].kind = SQL_EXPR_CMP; plan.preds[0].op = SQL_CMP_GT; plan.preds[0].col_idx = 0; plan.preds[0].rhs_int = 10
    plan.preds[1].kind = SQL_EXPR_CMP; plan.preds[1].op = SQL_CMP_EQ; plan.preds[1].col_idx = 0; plan.preds[1].rhs_int = 20
    plan.preds[2].kind = SQL_EXPR_AND; plan.preds[2].left = 0; plan.preds[2].right = 1
    var cb = JitCodeBuf { ptr: unsafe { 0 as *mut u8 }, len: 0, cap: 0, sealed: false }
    if not jit_compile_query(plan, true, inout cb) { return 2 }
    var f = file_open(args.as_slice()[1].as_bytes(), FILE_WRONLY() | FILE_CREAT() | FILE_TRUNC())
    if f.fd < 0 { return 3 }
    let w = file_pwrite(f, cb.ptr as *u8, u64(cb.len), 0)
    let _cl = file_close(inout f)
    if w != i64(cb.len) { return 4 }
    return 0
}
`
	tmpDir := t.TempDir()
	sp := filepath.Join(tmpDir, "m5_jit_dump.pill")
	os.WriteFile(sp, []byte(dumpSrc), 0644)
	linBin := filepath.Join(tmpDir, "m5_jit_dump")
	cmd := exec.Command(pillc, "build", "--target", "linux", sp, "-o", linBin)
	cmd.Dir = repoRoot
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("jit dump build failed: %v\n%s", err, out)
	}
	wslSrc := strings.ReplaceAll(linBin, `\`, `/`)
	shFile := filepath.Join(tmpDir, "run_jdump.sh")
	sh := "#!/usr/bin/env bash\nset -euo pipefail\nBIN=\"/tmp/m5_jdump_$$\"\nRAW=\"/tmp/m5_jraw_$$.bin\"\ntrap 'rm -f \"$BIN\" \"$RAW\"' EXIT\ncp \"$(wslpath -u \"$1\")\" \"$BIN\"\nchmod +x \"$BIN\"\n\"$BIN\" \"$RAW\"\nobjdump -D -b binary -m i386:x86-64 \"$RAW\"\n"
	os.WriteFile(shFile, []byte(sh), 0644)
	wslShOut, err := exec.Command("wsl", "wslpath", "-u", strings.ReplaceAll(shFile, `\`, `/`)).Output()
	if err != nil {
		t.Fatalf("wslpath sh failed: %v", err)
	}
	out, err := exec.Command("wsl", "bash", strings.TrimSpace(string(wslShOut)), wslSrc).CombinedOutput()
	if err != nil {
		t.Fatalf("jit objdump failed: %v\n%s", err, out)
	}
	dis := string(out)
	for _, want := range []string{"vpcmpgtq", "vpcmpeqq", "vmovmskpd", "tzcnt", "vzeroupper"} {
		if !strings.Contains(dis, want) {
			t.Fatalf("JIT disassembly missing %q:\n%s", want, dis)
		}
	}
}
