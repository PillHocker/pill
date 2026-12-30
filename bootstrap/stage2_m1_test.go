package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runAstWin(t *testing.T, pillc, root, srcPath, binPath string) (int, string, string) {
	t.Helper()
	cmd := exec.Command(pillc, "build", "--ast", srcPath, "-o", binPath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("pillc build --ast failed: %v\n%s", err, string(out))
	}
	rcmd := exec.Command(binPath)
	var stdout, stderr bytes.Buffer
	rcmd.Stdout = &stdout
	rcmd.Stderr = &stderr
	err := rcmd.Run()
	code := 0
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			code = ee.ExitCode()
		} else {
			t.Fatalf("run ast bin failed: %v", err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func TestStage2ConstsWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	posSrc := `
const BASE: usize = 4
const DOUBLED: usize = BASE * 2
const COMPTIME_SUM: i64 = comptime {
    var s: i64 = 0
    var i: i64 = 1
    while i <= 10 {
        s += i
        i += 1
    }
    s
}
const WRAP_I32: i32 = 2147483647 + 1
const WRAP_U8: u8 = 255 + 1
const WRAP_I8: i8 = 127 + 1
const F64_VAL: f64 = 1.5 + 2.25 * 2.0
const F32_VAL: f32 = f32(3.5) - f32(1.0)
const MSG: [u8] = "const-ok"
const TABLE: [i32; BASE] = [10, 20, 30, 40]
const TABLE_AT_2: i32 = TABLE[2]
const TABLE_LEN: usize = TABLE.len
const FLAG_TRUE: bool = true
const PAT_LOW: u8 = 10
const PAT_HIGH: u8 = 20

struct Buf {
    tag: u64,
    data: [u8; DOUBLED],
}
const BUF_SIZE: usize = @size_of(Buf)
const BUF_ALIGN: usize = @align_of(Buf)

fn classify_u8(x: u8) -> i32 {
    return match x {
        0 => 1,
        PAT_LOW..=PAT_HIGH => 2,
        _ => 3,
    }
}

fn main() -> i32 {
    const LOCAL_K: i64 = 12
    let x = 99
    if BASE != 4 { return 1 }
    if DOUBLED != 8 { return 2 }
    if COMPTIME_SUM != 55 { return 3 }
    if not (WRAP_I32 < 0) { return 4 }
    if WRAP_U8 != 0 { return 5 }
    if not (WRAP_I8 < 0) { return 6 }
    if F64_VAL != 6.0 { return 7 }
    if F32_VAL != 2.5 { return 8 }
    if MSG.len != 8 or MSG[0] != b'c' or MSG[7] != b'k' { return 9 }
    if TABLE_AT_2 != 30 { return 10 }
    if TABLE_LEN != 4 { return 11 }
    if TABLE[0] != 10 or TABLE[3] != 40 { return 12 }
    if not FLAG_TRUE { return 13 }
    if BUF_SIZE != 16 or BUF_ALIGN != 8 { return 14 }
    if LOCAL_K != 12 { return 15 }
    if x != 99 { return 16 }
    if classify_u8(0) != 1 or classify_u8(15) != 2 or classify_u8(21) != 3 { return 17 }
    // Local shadowing of const
    let BASE: i32 = 77
    if BASE != 77 { return 18 }
    return 0
}
`
	srcPath := filepath.Join(dir, "consts_ok.pill")
	if err := os.WriteFile(srcPath, []byte(posSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runBinWinInDir(t, pillc, root, srcPath, filepath.Join(dir, "consts_ok.exe")); code != 0 {
		t.Fatalf("win MIR consts_ok exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runAstWin(t, pillc, root, srcPath, filepath.Join(dir, "consts_ok_ast.exe")); code != 0 {
		t.Fatalf("win AST consts_ok exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut, ran := runBinLinuxInDir(t, pillc, root, srcPath, filepath.Join(dir, "consts_ok_lin")); ran && code != 0 {
		t.Fatalf("linux consts_ok exit=%d out=%q err=%q", code, out, errOut)
	}

	negCases := []struct {
		name string
		src  string
		want string
	}{
		{"cycle", `const A: i64 = B + 1; const B: i64 = A + 1; fn main() -> i32 { return i32(A) }`, "cyclic constant"},
		{"div_zero", `const BAD: i64 = 10 / 0; fn main() -> i32 { return i32(BAD) }`, "comptime evaluation error"},
		{"int_min_div_neg1", `const BAD: i64 = (-9223372036854775807 - 1) / -1; fn main() -> i32 { return i32(BAD) }`, "comptime evaluation error"},
		{"step_limit", `const LOOP: i64 = comptime { var i: i64 = 0; while true { i += 1 }; i }; fn main() -> i32 { return i32(LOOP) }`, "comptime evaluation error"},
		{"non_const_init", `fn f() -> i64 { return 5 }; const BAD: i64 = f(); fn main() -> i32 { return i32(BAD) }`, "const"},
		{"assign_const", `const K: i64 = 5; fn main() -> i32 { K = 6; return 0 }`, "cannot assign to constant"},
		{"addr_const", `const K: i64 = 5; fn main() -> i32 { let p = &K; return 0 }`, "cannot take address of constant"},
		{"inout_const", `const K: i64 = 5; fn bump(x: inout i64) { x += 1 }; fn main() -> i32 { bump(inout K); return 0 }`, "cannot pass constant as inout"},
		{"dup_const", `const K: i64 = 5; const K: i64 = 6; fn main() -> i32 { return 0 }`, "duplicate constant"},
		{"self_ref_size_of", `const SZ: usize = @size_of(S); struct S { buf: [u8; SZ] }; fn main() -> i32 { return 0 }`, "layout is complete"},
		{"const_arr_oob", `const A: [i32; 2] = [1, 2]; const X: i32 = A[2]; fn main() -> i32 { return X }`, "out of bounds"},
		{"local_const_runtime_var", `fn main() -> i32 { let y: i64 = 3; const K: i64 = y; return i32(K) }`, "undefined identifier"},
	}
	for _, tc := range negCases {
		p := filepath.Join(dir, "neg_const_"+tc.name+".pill")
		if err := os.WriteFile(p, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		out, err := runPillcCheck(t, pillc, root, p)
		if err == nil {
			t.Fatalf("case %s unexpectedly succeeded", tc.name)
		}
		if !strings.Contains(out, tc.want) {
			t.Fatalf("case %s: expected %q in stderr, got: %s", tc.name, tc.want, out)
		}
	}
}

func TestStage2FixedArraysWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	posSrc := `
extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

const SMALL_N: usize = 4

struct Holder {
    tag: u8,
    arr: [i32; 3],
}

enum Wrap {
    Empty,
    Arr([u8; 3]),
}

fn pass_val_3b(a: [u8; 3]) -> i64 {
    return i64(a[0]) + i64(a[1]) + i64(a[2])
}

fn ret_val_12b(x: i32) -> [i32; 3] {
    return [x, x + 1, x + 2]
}

fn ret_val_16b(x: i32) -> [i32; 4] {
    return [x, x * 2, x * 3, x * 4]
}

fn ret_val_80b(base: i64) -> [i64; 10] {
    var out: [i64; 10] = [0; 10]
    for i in 0..out.len {
        out[i] = base + i64(i)
    }
    return out
}

fn ret_val_80b_scaled(base: i64) -> [i64; 10] {
    var out: [i64; 10] = [0; 10]
    for i in 0..out.len {
        out[i] = (base + i64(i)) * 4
    }
    return out
}

fn mutate_inout(a: inout [i32; SMALL_N]) {
    a[0] = 100
    a[3] = 400
}

fn sum_for_in(a: [i32; SMALL_N]) -> i64 {
    var s: i64 = 0
    for v in a {
        s += i64(v)
    }
    return s
}

fn sum_by_idx(a: [i32; SMALL_N]) -> i64 {
    var s: i64 = 0
    for i in 0..a.len {
        s += i64(a[i])
    }
    return s
}

fn side_effect(counter: inout i64) -> i64 {
    counter += 1
    return 7
}

fn test_large_4096() -> i64 {
    var big: [u8; 4096] = [0; 4096]
    big[0] = 11
    big[2047] = 22
    big[4095] = 33
    var copy_big = big
    copy_big[100] = 44
    return i64(big[0]) + i64(big[2047]) + i64(big[4095]) + i64(copy_big[100]) + i64(big[100])
}

fn main() -> i32 {
    let a = [1, 2, 3]
    if a.len != 3 or a[0] != 1 or a[2] != 3 { return 1 }
    let mat: [[i32; 3]; 2] = [[1, 2, 3], [4, 5, 6]]
    if mat[1][2] != 6 or mat[0].len != 3 { return 2 }

    let z: [u8; 64] = [0; 64]
    if z[0] != 0 or z[63] != 0 { return 3 }
    var calls: i64 = 0
    let rep: [i64; 20] = [side_effect(inout calls); 20]
    if calls != 1 or rep[0] != 7 or rep[19] != 7 { return 4 }

    let h = Holder { tag: 5, arr: [10, 20, 30] }
    if h.arr[1] != 20 { return 5 }
    let w = Wrap.Arr([2, 3, 4])
    let ws = match w {
        Empty => 0,
        Arr(bs) => pass_val_3b(bs),
    }
    if ws != 9 { return 6 }

    let r12 = ret_val_12b(5)
    if r12[0] != 5 or r12[2] != 7 { return 7 }
    let r16 = ret_val_16b(3)
    if r16[0] != 3 or r16[3] != 12 { return 8 }
    let r80 = ret_val_80b(10)
    if r80[0] != 10 or r80[9] != 19 { return 9 }
    let r80s = ret_val_80b_scaled(10)
    if r80s[0] != 40 or r80s[9] != 76 { return 14 }

    var ms: [i32; SMALL_N] = [1, 2, 3, 4]
    mutate_inout(inout ms)
    if sum_for_in(ms) != 505 or sum_by_idx(ms) != 505 { return 10 }
    let sl = ms[1..3]
    if sl.len != 2 or sl[0] != 2 or sl[1] != 3 { return 11 }

    if test_large_4096() != 110 { return 12 }

    let emp: [i32; 0] = []
    if emp.len != 0 { return 13 }

    return 0
}
`
	srcPath := filepath.Join(dir, "arrays_ok.pill")
	if err := os.WriteFile(srcPath, []byte(posSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runBinWinInDir(t, pillc, root, srcPath, filepath.Join(dir, "arrays_ok.exe")); code != 0 {
		t.Fatalf("win MIR arrays_ok exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runAstWin(t, pillc, root, srcPath, filepath.Join(dir, "arrays_ok_ast.exe")); code != 0 {
		t.Fatalf("win AST arrays_ok exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut, ran := runBinLinuxInDir(t, pillc, root, srcPath, filepath.Join(dir, "arrays_ok_lin")); ran && code != 0 {
		t.Fatalf("linux arrays_ok exit=%d out=%q err=%q", code, out, errOut)
	}

	// Verify @drop reverse order on fixed array using cross-platform std.core.alloc
	dropSrc := `
import std.core.alloc { * }

struct DropLog {
    id: i64,
    log: *mut i64,
    idx: *mut i64,
}

@drop
fn drop_log(d: sink DropLog) {
    unsafe {
        let i = *d.idx
        d.log[usize(i)] = d.id;
        *d.idx = i + 1
    }
}

fn main() -> i32 {
    unsafe {
        let mem = pill_alloc_zeroed(32, 8) as *mut i64
        if mem as usize == 0 { return 1 }
        mem[3] = 0
        {
            let arr: [DropLog; 3] = [
                DropLog { id: 10, log: mem, idx: ((mem as usize) + 24) as *mut i64 },
                DropLog { id: 20, log: mem, idx: ((mem as usize) + 24) as *mut i64 },
                DropLog { id: 30, log: mem, idx: ((mem as usize) + 24) as *mut i64 },
            ]
            if arr.len != 3 { pill_alloc_free(mem as *mut u8, 32, 8); return 2 }
        }
        let ok = mem[3] == 3 and mem[0] == 30 and mem[1] == 20 and mem[2] == 10
        pill_alloc_free(mem as *mut u8, 32, 8)
        if not ok { return 3 }
        return 0
    }
}
`
	dropPath := filepath.Join(dir, "array_drop.pill")
	if err := os.WriteFile(dropPath, []byte(dropSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runBinWinInDir(t, pillc, root, dropPath, filepath.Join(dir, "array_drop.exe")); code != 0 {
		t.Fatalf("win array_drop exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut, ran := runBinLinuxInDir(t, pillc, root, dropPath, filepath.Join(dir, "array_drop_lin")); ran && code != 0 {
		t.Fatalf("linux array_drop exit=%d out=%q err=%q", code, out, errOut)
	}

	// Verify BCE eliminates bounds_check inside `for i in 0..a.len`
	mirCmd := exec.Command(pillc, "mir", srcPath)
	mirCmd.Dir = root
	mirOut, err := mirCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir failed: %v\n%s", err, string(mirOut))
	}
	inSumByIdx := false
	for _, line := range strings.Split(string(mirOut), "\n") {
		if strings.HasPrefix(line, "fn sum_by_idx") {
			inSumByIdx = true
		} else if inSumByIdx && strings.HasPrefix(line, "fn ") {
			inSumByIdx = false
		} else if inSumByIdx && strings.Contains(line, "bounds_check") {
			t.Fatalf("expected BCE to eliminate bounds_check in sum_by_idx, got:\n%s", line)
		}
	}

	// Runtime OOB exit 101 on arr[idx] and arr[lo..hi]
	for _, tc := range []struct{ name, body string }{
		{"idx_oob", `let a: [i32; 3] = [1, 2, 3]; var i: usize = 3; return a[i]`},
		{"slice_oob", `let a: [i32; 3] = [1, 2, 3]; var hi: usize = 4; let s = a[1..hi]; return i32(s.len)`},
	} {
		p := filepath.Join(dir, tc.name+".pill")
		if err := os.WriteFile(p, []byte("fn main() -> i32 { "+tc.body+" }\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if code, _, errOut := runBinWinInDir(t, pillc, root, p, filepath.Join(dir, tc.name+".exe")); code != 101 {
			t.Fatalf("win %s: expected exit 101, got %d (err=%q)", tc.name, code, errOut)
		}
		if code, _, errOut, ran := runBinLinuxInDir(t, pillc, root, p, filepath.Join(dir, tc.name+"_lin")); ran && code != 101 {
			t.Fatalf("linux %s: expected exit 101, got %d (err=%q)", tc.name, code, errOut)
		}
	}

	// Stage 1 safety + type negative tests on fixed arrays
	negCases := []struct {
		name string
		src  string
		want string
	}{
		{"ret_local_slice", `fn bad() -> [i32] { let a: [i32; 3] = [1, 2, 3]; return a[0..2] }; fn main() -> i32 { return 0 }`, "cannot return"},
		{"mutate_while_view_live", `fn main() -> i32 { var a: [i32; 3] = [1, 2, 3]; let s = a[0..2]; a[0] = 9; return s[0] }`, "cannot use view"},
		{"repeat_owned", `struct Own { priv p: *mut u8 }; fn main() -> i32 { let o = Own { p: unsafe { 0 as *mut u8 } }; let a: [Own; 2] = [o; 2]; return 0 }`, "cannot repeat owned"},
		{"neg_len", `fn main() -> i32 { let a: [i32; -1] = []; return 0 }`, "negative"},
		{"size_mismatch", `fn main() -> i32 { let a: [i32; 4] = [1, 2, 3]; return 0 }`, "length mismatch"},
		{"len_overflow", `fn main() -> i32 { let a: [i64; 10000000] = [0; 10000000]; return 0 }`, "exceeds limit"},
	}
	for _, tc := range negCases {
		p := filepath.Join(dir, "neg_arr_"+tc.name+".pill")
		if err := os.WriteFile(p, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		out, err := runPillcCheck(t, pillc, root, p)
		if err == nil {
			t.Fatalf("case %s unexpectedly succeeded", tc.name)
		}
		if !strings.Contains(out, tc.want) {
			t.Fatalf("case %s: expected %q, got: %s", tc.name, tc.want, out)
		}
	}
}

func TestStage2ExhaustiveMatchWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	posSrc := `
const LOW_C: i32 = 10
const HIGH_C: i32 = 20

enum Color {
    Red,
    Green,
    Blue,
}

enum Msg {
    Quit,
    Val(Option[i32]),
    Pair(i32, i32),
}

struct Point {
    x: i32,
    y: i32,
}

fn color_code(c: Color) -> i32 {
    return match c {
        Red => 1,
        Green | Blue => 2,
    }
}

fn classify_u8(b: u8) -> i32 {
    return match b {
        0..=127 => 10,
        128..=255 => 20,
    }
}

fn classify_i8(x: i8) -> i32 {
    return match x {
        -128..0 => -1,
        0..=127 => 1,
    }
}

fn classify_i32(x: i32) -> i32 {
    return match x {
        -5 | -3 | -1 => 100,
        LOW_C..=HIGH_C => 200,
        _ => 300,
    }
}

fn eval_bool(b: bool) -> i32 {
    return match b {
        true => 7,
        false => 3,
    }
}

fn eval_msg(m: Msg) -> i32 {
    return match m {
        Quit => 0,
        Val(Some(v)) if v > 10 => v,
        Val(Some(v)) => -v,
        Val(None) => -999,
        Pair(a, b) if a == b => a * 10,
        Pair(a, b) => a + b,
    }
}

fn eval_pt(p: Point) -> i32 {
    return match p {
        Point { x: 0, y } => y,
        Point { x, y: 0 } => x * 2,
        Point { x, .. } => x + 1,
    }
}

fn eval_arr(a: [i32; 2]) -> i32 {
    return match a {
        [0, y] => y,
        [x, 0] => -x,
        [x, y] => x + y,
    }
}

fn div_arm(o: Option[i32]) -> i32 {
    let v: i32 = match o {
        Some(n) => n,
        None => { return -1 },
    }
    return v + 10
}

fn main() -> i32 {
    if color_code(Red) != 1 or color_code(Green) != 2 or color_code(Blue) != 2 { return 1 }
    if classify_u8(0) != 10 or classify_u8(127) != 10 or classify_u8(128) != 20 or classify_u8(255) != 20 { return 2 }
    if classify_i8(-128) != -1 or classify_i8(-1) != -1 or classify_i8(0) != 1 or classify_i8(127) != 1 { return 3 }
    if classify_i32(-3) != 100 or classify_i32(15) != 200 or classify_i32(99) != 300 { return 4 }
    if eval_bool(true) != 7 or eval_bool(false) != 3 { return 5 }
    if eval_msg(Quit) != 0 { return 6 }
    if eval_msg(Val(Some(25))) != 25 or eval_msg(Val(Some(5))) != -5 or eval_msg(Val(None)) != -999 { return 7 }
    if eval_msg(Pair(4, 4)) != 40 or eval_msg(Pair(3, 5)) != 8 { return 8 }
    if eval_pt(Point { x: 0, y: 9 }) != 9 or eval_pt(Point { x: 6, y: 0 }) != 12 or eval_pt(Point { x: 4, y: 5 }) != 5 { return 9 }
    if eval_arr([0, 8]) != 8 or eval_arr([5, 0]) != -5 or eval_arr([2, 3]) != 5 { return 10 }
    if div_arm(Some(7)) != 17 or div_arm(None) != -1 { return 11 }
    // OR-pattern with shared binding across nested variants
    let r: Result[i32, i32] = Err(42)
    let rv = match r {
        Ok(x) | Err(x) => x,
    }
    if rv != 42 { return 12 }
    return 0
}
`
	srcPath := filepath.Join(dir, "match_ok.pill")
	if err := os.WriteFile(srcPath, []byte(posSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if code, out, errOut := runBinWinInDir(t, pillc, root, srcPath, filepath.Join(dir, "match_ok.exe")); code != 0 {
		t.Fatalf("win MIR match_ok exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut := runAstWin(t, pillc, root, srcPath, filepath.Join(dir, "match_ok_ast.exe")); code != 0 {
		t.Fatalf("win AST match_ok exit=%d out=%q err=%q", code, out, errOut)
	}
	if code, out, errOut, ran := runBinLinuxInDir(t, pillc, root, srcPath, filepath.Join(dir, "match_ok_lin")); ran && code != 0 {
		t.Fatalf("linux match_ok exit=%d out=%q err=%q", code, out, errOut)
	}

	negCases := []struct {
		name string
		src  string
		want string
	}{
		{"missing_enum_multi", `enum C { Red, Green, Blue }; fn f(c: C) -> i32 { return match c { Red => 1 } }; fn main() -> i32 { return 0 }`, "missing pattern Green, Blue"},
		{"missing_nested_bool", `fn f(o: Option[bool]) -> i32 { return match o { Some(true) => 1, None => 0 } }; fn main() -> i32 { return 0 }`, "missing pattern Some(false)"},
		{"missing_bool", `fn f(b: bool) -> i32 { return match b { true => 1 } }; fn main() -> i32 { return 0 }`, "missing pattern false"},
		{"missing_u8_101", `fn f(x: u8) -> i32 { return match x { 0..=100 => 1, 102..=255 => 2 } }; fn main() -> i32 { return 0 }`, "missing pattern 101"},
		{"guarded_non_exh", `fn f(b: bool) -> i32 { return match b { true if true => 1, false => 0 } }; fn main() -> i32 { return 0 }`, "missing pattern true"},
		{"missing_struct_case", `struct S { a: bool }; fn f(s: S) -> i32 { return match s { S { a: true } => 1 } }; fn main() -> i32 { return 0 }`, "missing pattern S { a: false }"},
		{"missing_array_case", `fn f(a: [bool; 2]) -> i32 { return match a { [true, true] => 1, [true, false] => 2, [false, true] => 3 } }; fn main() -> i32 { return 0 }`, "missing pattern [false, false]"},
		{"arm_ty_mismatch", `fn f(b: bool) -> i32 { return match b { true => 1, false => true } }; fn main() -> i32 { return 0 }`, "match arm type mismatch"},
		{"non_bool_guard", `fn f(x: i32) -> i32 { return match x { n if n => n } }; fn main() -> i32 { return 0 }`, "match guard must be bool"},
		{"dup_bind", `struct P { a: i32, b: i32 }; fn f(p: P) -> i32 { return match p { P { a: x, b: x } => x } }; fn main() -> i32 { return 0 }`, "duplicate binding"},
		{"or_bind_mismatch", `fn f(r: Result[i32, i32]) -> i32 { return match r { Ok(x) | Err(y) => x } }; fn main() -> i32 { return 0 }`, "same variables"},
		{"int_pat_oob", `fn f(x: u8) -> i32 { return match x { 300 => 1, _ => 0 } }; fn main() -> i32 { return 0 }`, "out of range"},
		{"neg_pat_unsigned", `fn f(x: u8) -> i32 { return match x { -1 => 1, _ => 0 } }; fn main() -> i32 { return 0 }`, "out of range"},
		{"empty_range", `fn f(x: i32) -> i32 { return match x { 5..5 => 1, _ => 0 } }; fn main() -> i32 { return 0 }`, "empty or reversed range"},
		{"reversed_range", `fn f(x: i32) -> i32 { return match x { 10..=5 => 1, _ => 0 } }; fn main() -> i32 { return 0 }`, "empty or reversed range"},
		{"missing_struct_field", `struct P { a: i32, b: i32 }; fn f(p: P) -> i32 { return match p { P { a } => a } }; fn main() -> i32 { return 0 }`, "missing field in struct pattern"},
	}
	for _, tc := range negCases {
		p := filepath.Join(dir, "neg_match_"+tc.name+".pill")
		if err := os.WriteFile(p, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		out, err := runPillcCheck(t, pillc, root, p)
		if err == nil {
			t.Fatalf("case %s unexpectedly succeeded", tc.name)
		}
		if !strings.Contains(out, tc.want) {
			t.Fatalf("case %s: expected %q, got: %s", tc.name, tc.want, out)
		}
	}
}

func TestStage2LspConstAndMatch(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	uri := "file:///" + strings.ReplaceAll(filepath.Join(dir, "stage2_lsp.pill"), "\\", "/")

	src := strings.Join([]string{
		"const MAX_ITEMS: usize = 16",
		"fn main() -> i32 {",
		"    let arr: [i32; 2] = [1, 2]",
		"    return match MAX_ITEMS {",
		"        16 => arr[0],",
		"        _ => 0,",
		"    }",
		"}",
	}, "\n") + "\n"

	var input bytes.Buffer
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}}))
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params":  map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "pill", "version": 1, "text": src}},
	}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/documentSymbol", "params": map[string]any{"textDocument": map[string]any{"uri": uri}}}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "textDocument/hover", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 3, "character": 18}}}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 4, "method": "textDocument/definition", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 3, "character": 18}}}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 5, "method": "textDocument/completion", "params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 0, "character": 2}}}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "shutdown", "params": map[string]any{}}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "method": "exit", "params": map[string]any{}}))

	cmd := exec.Command(pillc, "lsp")
	cmd.Stdin = &input
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("pillc lsp failed: %v\nstderr=%s", err, stderr.String())
	}
	msgs, err := lspReadAllMessages(&stdout)
	if err != nil {
		t.Fatalf("lspReadAllMessages failed: %v", err)
	}
	byID := map[float64]map[string]any{}
	for _, m := range msgs {
		if id, ok := m["id"].(float64); ok {
			byID[id] = m
		}
		if method, ok := m["method"].(string); ok && method == "textDocument/publishDiagnostics" {
			raw, _ := json.Marshal(m["params"])
			if !strings.Contains(string(raw), `"diagnostics":[]`) {
				t.Fatalf("expected zero diagnostics for valid const/array/match file, got %s", string(raw))
			}
		}
	}
	symRaw, _ := json.Marshal(byID[2]["result"])
	if !strings.Contains(string(symRaw), `"name":"MAX_ITEMS"`) || !strings.Contains(string(symRaw), `"kind":14`) {
		t.Fatalf("expected MAX_ITEMS constant symbol (kind 14), got %s", string(symRaw))
	}
	hovRaw, _ := json.Marshal(byID[3]["result"])
	if !strings.Contains(string(hovRaw), "const MAX_ITEMS") {
		t.Fatalf("expected hover on MAX_ITEMS to show const decl, got %s", string(hovRaw))
	}
	defRaw, _ := json.Marshal(byID[4]["result"])
	if !strings.Contains(string(defRaw), `"line":0`) {
		t.Fatalf("expected definition of MAX_ITEMS on line 0, got %s", string(defRaw))
	}
	compRaw, _ := json.Marshal(byID[5]["result"])
	if !strings.Contains(string(compRaw), `"label":"MAX_ITEMS"`) && !strings.Contains(string(compRaw), `"label":"const"`) {
		t.Fatalf("expected completion to contain const or MAX_ITEMS, got %s", string(compRaw))
	}
}
