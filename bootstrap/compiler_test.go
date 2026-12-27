package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildCompilerBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	entry, err := filepath.Abs(filepath.Join("..", "compiler", "main.pill"))
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "pillc.exe")
	if err := compileFile(entry, bin); err != nil {
		t.Fatalf("bootstrap failed to compile compiler: %v", err)
	}
	return bin
}

func TestCompilerSelfCheck(t *testing.T) {
	bin := buildCompilerBinary(t)
	entry, err := filepath.Abs(filepath.Join("..", "compiler", "main.pill"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "stats", entry)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("compiler self-check failed: %v\n%s", err, string(out))
	}
	s := string(out)
	if !strings.Contains(s, "errors: 0") {
		t.Fatalf("expected errors: 0, got:\n%s", s)
	}
	t.Logf("compiler self-check stats:\n%s", s)
}

const mvsPrelude = `
struct Res { v: i64 }
struct Pair { x: i64, y: i64 }
struct ResPair { x: Res, y: Res }
struct Mixed { n: i64, r: Res }
struct Inner { x: i64, y: i64 }
struct Outer { a: Inner, b: Inner }
struct RInner { x: Res, y: Res }
struct ROuter { a: RInner, b: RInner }
struct Deep3 { p: Outer }
enum State { Empty, Full(r: Res), Num(n: i64) }

fn make_res(v: i64) -> Res { return Res { v: v } }
fn make_pair(x: i64, y: i64) -> Pair { return Pair { x: x, y: y } }
fn make_rpair() -> ResPair { return ResPair { x: make_res(1), y: make_res(2) } }
fn make_outer() -> Outer { return Outer { a: Inner { x: 1, y: 2 }, b: Inner { x: 3, y: 4 } } }
fn make_router() -> ROuter { return ROuter { a: RInner { x: make_res(1), y: make_res(2) }, b: RInner { x: make_res(3), y: make_res(4) } } }

fn read_i(a: let i64) -> i64 { return a }
fn read_ii(a: let i64, b: let i64) {}
fn read_iii(a: let i64, b: let i64, c: let i64) {}
fn read_r(a: let Res) -> i64 { return a.v }
fn read_rr(a: let Res, b: let Res) {}
fn read_rrr(a: let Res, b: let Res, c: let Res) {}
fn read_p(p: let Pair) {}
fn read_pp(a: let Pair, b: let Pair) {}
fn read_rp(p: let ResPair) {}
fn read_pr(p: let Pair, x: let i64) {}
fn read_rp_pair(x: let i64, p: let Pair) {}
fn read_ri(r: let Res, x: let i64) {}
fn read_oi(o: let Outer, x: let i64) {}
fn read_ai(a: let [i64], x: let i64) {}
fn read_ro(o: let ROuter) {}
fn read_rin(a: let RInner) {}
fn read_mix(m: let Mixed) {}
fn read_st(s: let State) {}
fn read_b(b: let bool) {}
fn read_ptr(p: let *mut u8) {}
fn read_sl(s: let [u8]) {}

fn mut_i(a: inout i64) { a += 1 }
fn mut_ii(a: inout i64, b: inout i64) { a += 1; b += 1 }
fn mut_iii(a: inout i64, b: inout i64, c: inout i64) {}
fn mut_ri(a: inout i64, b: let i64) { a += b }
fn mut_ir(a: let i64, b: inout i64) { b += a }
fn mut_p(p: inout Pair) { p.x += 1 }
fn mut_pp(a: inout Pair, b: inout Pair) {}
fn mut_pi(p: inout Pair, x: let i64) {}
fn mut_ip(x: let i64, p: inout Pair) {}
fn mut_p_ix(p: inout Pair, x: inout i64) {}
fn mut_ix_p(x: inout i64, p: inout Pair) {}
fn mut_in(a: inout Inner) {}
fn mut_in_x(a: inout Inner, x: inout i64) {}
fn mut_x_in(x: inout i64, a: inout Inner) {}
fn mut_sl(s: inout [i64]) {}
fn mut_r(r: inout Res) { r.v += 1 }
fn mut_rp(p: inout ResPair) {}
fn mut_rp_r(p: inout ResPair, r: inout Res) {}
fn mut_r_r(a: inout Res, b: inout Res) {}
fn mut_o_in(o: inout Outer, a: inout Inner) {}
fn mut_i_r_i(a: let i64, b: inout i64, c: let i64) {}

fn take_i(a: sink i64) {}
fn take_b(a: sink bool) {}
fn take_ptr(p: sink *mut u8) {}
fn take_sl(s: sink [u8]) {}
fn take_r(r: sink Res) {}
fn take_rr(a: sink Res, b: sink Res) {}
fn take_r_read(a: sink Res, b: let Res) {}
fn take_read_r(a: let Res, b: sink Res) {}
fn take_r_mut(a: sink Res, b: inout Res) {}
fn take_mut_r(a: inout Res, b: sink Res) {}
fn take_r_i(a: sink Res, x: let i64) {}
fn take_i_r(x: let i64, a: sink Res) {}
fn take_r_mi(a: sink Res, x: inout i64) {}
fn take_rp_r(a: sink ResPair, b: let Res) {}
fn take_r_rp(a: sink Res, b: let ResPair) {}
fn take_rp_read(a: sink ResPair, b: let ResPair) {}
fn take_st(s: sink State) {}
fn take_rin(a: sink RInner) {}
fn take_r_r_pair(a: sink i64, b: sink Res) {}
`

type mvsCase struct {
	name   string
	body   string
	expect string // "" = valid (exit 0); otherwise substring expected in stderr
}

func TestCompilerMVSSuite100Plus(t *testing.T) {
	cases := []mvsCase{
		// ===== 1. Valid simultaneous READ (let) accesses (12) =====
		{"read_same_scalar_twice", `let x = 1; read_ii(x, x)`, ""},
		{"read_same_scalar_thrice", `let x = 1; read_iii(x, x, x)`, ""},
		{"read_same_res_twice", `let r = make_res(1); read_rr(r, r)`, ""},
		{"read_same_res_thrice", `let r = make_res(1); read_rrr(r, r, r)`, ""},
		{"read_same_field_twice", `let p = make_pair(1, 2); read_ii(p.x, p.x)`, ""},
		{"read_disjoint_fields", `let p = make_pair(1, 2); read_ii(p.x, p.y)`, ""},
		{"read_struct_and_field", `let p = make_pair(1, 2); read_pr(p, p.x)`, ""},
		{"read_field_and_struct", `let p = make_pair(1, 2); read_rp_pair(p.x, p)`, ""},
		{"read_slice_two_indices", `let a = unsafe { make_slice(0 as *mut i64, 4) }; read_ii(a[0], a[1])`, ""},
		{"read_slice_same_index", `let a = unsafe { make_slice(0 as *mut i64, 4) }; read_ii(a[0], a[0])`, ""},
		{"read_nested_same_field", `let o = make_outer(); read_ii(o.a.x, o.a.x)`, ""},
		{"read_nested_parent_and_child", `let o = make_outer(); read_oi(o, o.a.x)`, ""},

		// ===== 2. Valid disjoint field exclusivity (12) =====
		{"inout_disjoint_pair_xy", `var p = make_pair(1, 2); mut_ii(inout p.x, inout p.y)`, ""},
		{"read_x_inout_y", `var p = make_pair(1, 2); mut_ir(p.x, inout p.y)`, ""},
		{"inout_x_read_y", `var p = make_pair(1, 2); mut_ri(inout p.x, p.y)`, ""},
		{"inout_disjoint_nested_same_inner", `var o = make_outer(); mut_ii(inout o.a.x, inout o.a.y)`, ""},
		{"inout_disjoint_nested_diff_inner", `var o = make_outer(); mut_ii(inout o.a.x, inout o.b.x)`, ""},
		{"inout_disjoint_inners", `var o = make_outer(); mut_i_r_i(o.a.x, inout o.b.y, o.a.y)`, ""},
		{"sink_x_read_y", `var p = make_rpair(); take_r_read(sink p.x, p.y)`, ""},
		{"sink_x_inout_y", `var p = make_rpair(); take_r_mut(sink p.x, inout p.y)`, ""},
		{"partial_move_x_read_y", `var p = make_rpair(); take_r(sink p.x); read_r(p.y)`, ""},
		{"partial_move_x_mut_y", `var p = make_rpair(); take_r(sink p.x); mut_r(inout p.y)`, ""},
		{"partial_move_nested_x_read_b", `var o = make_router(); take_r(sink o.a.x); read_r(o.b.x)`, ""},
		{"mixed_read_copy_sink_res", `var m = Mixed { n: 1, r: make_res(2) }; take_r_r_pair(sink m.n, sink m.r); read_i(m.n)`, ""},

		// ===== 3. Aliasing / Exclusivity violations (25) =====
		{"err_inout_same_scalar", `var x = 1; mut_ii(inout x, inout x)`, "exclusivity violation"},
		{"err_inout_and_read_scalar", `var x = 1; mut_ri(inout x, x)`, "exclusivity violation"},
		{"err_read_and_inout_scalar", `var x = 1; mut_ir(x, inout x)`, "exclusivity violation"},
		{"err_inout_same_pair", `var p = make_pair(1, 2); mut_pp(inout p, inout p)`, "exclusivity violation"},
		{"err_inout_pair_read_field", `var p = make_pair(1, 2); mut_pi(inout p, p.x)`, "exclusivity violation"},
		{"err_read_field_inout_pair", `var p = make_pair(1, 2); mut_ip(p.x, inout p)`, "exclusivity violation"},
		{"err_inout_pair_inout_field", `var p = make_pair(1, 2); mut_p_ix(inout p, inout p.x)`, "exclusivity violation"},
		{"err_inout_field_inout_pair", `var p = make_pair(1, 2); mut_ix_p(inout p.x, inout p)`, "exclusivity violation"},
		{"err_inout_same_field", `var p = make_pair(1, 2); mut_ii(inout p.x, inout p.x)`, "exclusivity violation"},
		{"err_inout_nested_parent_child", `var o = make_outer(); mut_in_x(inout o.a, inout o.a.x)`, "exclusivity violation"},
		{"err_inout_nested_child_parent", `var o = make_outer(); mut_x_in(inout o.a.x, inout o.a)`, "exclusivity violation"},
		{"err_inout_outer_and_inner", `var o = make_outer(); mut_o_in(inout o, inout o.a)`, "exclusivity violation"},
		{"err_inout_slice_same_idx", `var a = unsafe { make_slice(0 as *mut i64, 4) }; mut_ii(inout a[0], inout a[0])`, "exclusivity violation"},
		{"err_inout_slice_diff_idx", `var a = unsafe { make_slice(0 as *mut i64, 4) }; mut_ii(inout a[0], inout a[1])`, "exclusivity violation"},
		{"err_inout_and_read_slice_elem", `var a = unsafe { make_slice(0 as *mut i64, 4) }; mut_ri(inout a[0], a[1])`, "exclusivity violation"},
		{"err_read_and_inout_slice_elem", `var a = unsafe { make_slice(0 as *mut i64, 4) }; mut_ir(a[0], inout a[1])`, "exclusivity violation"},
		{"err_sink_and_read_res", `var r = make_res(1); take_r_read(sink r, r)`, "exclusivity violation"},
		{"err_read_and_sink_res", `var r = make_res(1); take_read_r(r, sink r)`, "exclusivity violation"},
		{"err_sink_and_inout_res", `var r = make_res(1); take_r_mut(sink r, inout r)`, "exclusivity violation"},
		{"err_inout_and_sink_res", `var r = make_res(1); take_mut_r(inout r, sink r)`, "exclusivity violation"},
		{"err_sink_and_sink_res", `var r = make_res(1); take_rr(sink r, sink r)`, "exclusivity violation"},
		{"err_sink_parent_read_child", `var p = make_rpair(); take_rp_r(sink p, p.x)`, "exclusivity violation"},
		{"err_sink_child_read_parent", `var p = make_rpair(); take_r_rp(sink p.x, p)`, "exclusivity violation"},
		{"err_inout_res_pair_and_field", `var p = make_rpair(); mut_rp_r(inout p, inout p.x)`, "exclusivity violation"},
		{"err_three_arg_first_third_conflict", `var x = 1; var y = 2; mut_i_r_i(x, inout x, y)`, "exclusivity violation"},

		// ===== 4. Immutable binding mutation violations (10) =====
		{"err_assign_let_scalar", `let x = 1; x = 2`, "immutable"},
		{"err_assign_let_struct_field", `let p = make_pair(1, 2); p.x = 3`, "immutable"},
		{"err_compound_let_scalar", `let x = 1; x += 2`, "immutable"},
		{"err_pass_let_as_inout", `let x = 1; mut_i(inout x)`, "immutable"},
		{"err_pass_let_struct_as_inout", `let p = make_pair(1, 2); mut_p(inout p)`, "immutable"},
		{"err_pass_let_field_as_inout", `let p = make_pair(1, 2); mut_i(inout p.x)`, "immutable"},
		{"err_pass_let_slice_as_inout", `let s = unsafe { make_slice(0 as *mut i64, 4) }; mut_sl(inout s)`, "immutable"},
		{"err_write_const_ptr_elem", `unsafe { let p = 0 as *u8; p[0] = 1 }`, "immutable"},
		{"err_assign_let_param", `let p = make_pair(1, 2); let q = p; q.y = 9`, "immutable"},
		{"err_nested_let_field_inout", `let o = make_outer(); mut_i(inout o.a.x)`, "immutable"},

		// ===== 5. Valid mutability / inout forwarding / raw *mut ptr (8) =====
		{"ok_assign_var_scalar", `var x = 1; x = 2; read_i(x)`, ""},
		{"ok_compound_var_scalar", `var x = 1; x += 2; read_i(x)`, ""},
		{"ok_var_as_inout", `var x = 1; mut_i(inout x)`, ""},
		{"ok_var_struct_field_assign", `var p = make_pair(1, 2); p.x = 5; read_p(p)`, ""},
		{"ok_var_struct_field_inout", `var p = make_pair(1, 2); mut_i(inout p.x)`, ""},
		{"ok_let_mut_ptr_write", `unsafe { let p = 0 as *mut u8; p[0] = 1 }`, ""},
		{"ok_var_slice_assign", `var s = unsafe { make_slice(0 as *mut i64, 4) }; s = unsafe { make_slice(0 as *mut i64, 8) }`, ""},
		{"ok_var_res_inout", `var r = make_res(1); mut_r(inout r); read_r(r)`, ""},

		// ===== 6. Use-after-move violations (18) =====
		{"err_uam_read_after_sink", `var r = make_res(1); take_r(sink r); read_r(r)`, "use of moved value"},
		{"err_uam_inout_after_sink", `var r = make_res(1); take_r(sink r); mut_r(inout r)`, "use of moved value"},
		{"err_uam_double_sink", `var r = make_res(1); take_r(sink r); take_r(sink r)`, "use of moved value"},
		{"err_uam_field_after_sink", `var r = make_res(1); take_r(sink r); read_i(r.v)`, "use of moved value"},
		{"err_uam_compound_after_sink", `var r = make_res(1); take_r(sink r); r.v += 1`, "use of moved value"},
		{"err_uam_return_after_sink", `var r = make_res(1); take_r(sink r); let x = r.v`, "use of moved value"},
		{"err_uam_struct_lit_after_sink", `var r = make_res(1); take_r(sink r); let p = ResPair { x: r, y: make_res(2) }`, "use of moved value"},
		{"err_uam_enum_match_after_sink", `var s = Empty; take_st(sink s); read_st(s)`, "use of moved value"},
		{"err_uam_partial_read_moved_field", `var p = make_rpair(); take_r(sink p.x); read_r(p.x)`, "use of moved value"},
		{"err_uam_partial_read_whole", `var p = make_rpair(); take_r(sink p.x); read_rp(p)`, "use of moved value"},
		{"err_uam_partial_inout_whole", `var p = make_rpair(); take_r(sink p.x); mut_rp(inout p)`, "use of moved value"},
		{"err_uam_partial_double_sink", `var p = make_rpair(); take_r(sink p.x); take_r(sink p.x)`, "use of moved value"},
		{"err_uam_partial_nested_read_parent", `var o = make_router(); take_r(sink o.a.x); read_rin(o.a)`, "use of moved value"},
		{"err_uam_partial_nested_read_root", `var o = make_router(); take_r(sink o.a.x); read_ro(o)`, "use of moved value"},
		{"err_uam_sink_in_if_then_read", `var r = make_res(1); if true { take_r(sink r) }; read_r(r)`, "use of moved value"},
		{"err_uam_sink_in_else_then_read", `var r = make_res(1); if false { read_r(r) } else { take_r(sink r) }; read_r(r)`, "use of moved value"},
		{"err_uam_sink_in_nested_call", `var r = make_res(1); take_r(sink r); read_ri(r, 1)`, "use of moved value"},
		{"err_uam_sink_copy_ok_noncopy_err", `var r = make_res(1); let n = 5; take_i(sink n); take_r(sink r); read_i(n); read_r(r)`, "use of moved value"},

		// ===== 7. Copy types & re-initialization (10) =====
		{"ok_copy_int_after_sink", `let n = 10; take_i(sink n); read_i(n)`, ""},
		{"ok_copy_bool_after_sink", `let b = true; take_b(sink b); read_b(b)`, ""},
		{"ok_copy_ptr_after_sink", `let p = unsafe { 0 as *mut u8 }; take_ptr(sink p); read_ptr(p)`, ""},
		{"ok_copy_slice_after_sink", `let s = "hi"; take_sl(sink s); read_sl(s)`, ""},
		{"ok_reinit_after_sink_read", `var r = make_res(1); take_r(sink r); r = make_res(2); read_r(r)`, ""},
		{"ok_reinit_after_sink_inout", `var r = make_res(1); take_r(sink r); r = make_res(2); mut_r(inout r)`, ""},
		{"ok_reinit_after_sink_sink_again", `var r = make_res(1); take_r(sink r); r = make_res(2); take_r(sink r)`, ""},
		{"ok_partial_reinit_field_read_whole", `var p = make_rpair(); take_r(sink p.x); p.x = make_res(9); read_rp(p)`, ""},
		{"ok_partial_reinit_whole_read_field", `var p = make_rpair(); take_r(sink p.x); p = make_rpair(); read_r(p.x)`, ""},
		{"ok_shadow_after_sink", `var r = make_res(1); take_r(sink r); let r = make_res(2); read_r(r)`, ""},

		// ===== 8. Branches & loops move safety (8) =====
		{"err_move_both_branches_then_read", `var r = make_res(1); if true { take_r(sink r) } else { take_r(sink r) }; read_r(r)`, "use of moved value"},
		{"err_move_then_reinit_else_then_read", `var r = make_res(1); if true { take_r(sink r) } else { r = make_res(2) }; read_r(r)`, "use of moved value"},
		{"ok_move_in_if_not_used_after", `var r = make_res(1); if true { take_r(sink r) }`, ""},
		{"err_move_in_match_arm_then_read", `var r = make_res(1); let n = 0; match n { 0 => take_r(sink r), _ => read_r(r) }; read_r(r)`, "use of moved value"},
		{"ok_move_in_match_arm_not_used_after", `var r = make_res(1); let n = 0; match n { 0 => take_r(sink r), _ => read_r(r) }`, ""},
		{"err_move_in_while_loop", `var r = make_res(1); var i = 0; while i < 3 { take_r(sink r); i += 1 }`, "use of moved value"},
		{"err_move_in_for_loop", `var r = make_res(1); for i in 0..3 { take_r(sink r) }`, "use of moved value"},
		{"ok_move_in_while_loop_with_reinit", `var r = make_res(1); var i = 0; while i < 3 { take_r(sink r); r = make_res(2); i += 1 }`, ""},
	}

	if len(cases) < 100 {
		t.Fatalf("expected >= 100 MVS test cases, got %d", len(cases))
	}

	bin := buildCompilerBinary(t)
	tmpDir := t.TempDir()

	passed := 0
	for i, tc := range cases {
		t.Run(fmt.Sprintf("%03d_%s", i+1, tc.name), func(t *testing.T) {
			src := mvsPrelude + "\nfn main() {\n\t" + tc.body + "\n}\n"
			path := filepath.Join(tmpDir, fmt.Sprintf("case_%03d.pill", i+1))
			if err := os.WriteFile(path, []byte(src), 0644); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(bin, "check", path)
			out, err := cmd.CombinedOutput()
			outStr := string(out)
			if tc.expect == "" {
				if err != nil {
					t.Fatalf("expected PASS, got error %v:\n%s\nsource:\n%s", err, outStr, tc.body)
				}
			} else {
				if err == nil {
					t.Fatalf("expected FAIL containing %q, but PASSED\nsource:\n%s", tc.expect, tc.body)
				}
				if !strings.Contains(strings.ToLower(outStr), strings.ToLower(tc.expect)) {
					t.Fatalf("expected diagnostic containing %q, got:\n%s\nsource:\n%s", tc.expect, outStr, tc.body)
				}
			}
			passed++
		})
	}
	t.Logf("MVS suite: %d/%d passed", passed, len(cases))
}
