package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestStage3InlinerMultiBlockAndAttrs verifies multi-block / multi-return inlining
// with local variable relocation, bottom-up call-graph order, and @inline / @noinline.
func TestStage3InlinerMultiBlockAndAttrs(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@inline
fn clamp_abs(x: i64, lo: i64, hi: i64) -> i64 {
    var v = x
    if v < 0 {
        v = 0 - v
    }
    if v < lo {
        return lo
    }
    if v > hi {
        return hi
    }
    return v
}

@noinline
fn keep_me(x: i64) -> i64 {
    return x + 7
}

fn leaf_step(a: i64, b: i64) -> i64 {
    var t = a * 3
    if b > 0 {
        return t + b
    }
    return t - b
}

fn mid_step(x: i64) -> i64 {
    var acc: i64 = 0
    if (x & 1) == 0 {
        acc = leaf_step(x, 5)
    } else {
        acc = x * 3 + 3
    }
    return acc
}

fn main() -> i32 {
    var sum: i64 = 0
    var i: i64 = 0
    while i < 16 {
        sum += mid_step(i) + clamp_abs(i - 10, 2, 20) + keep_me(i)
        i += 1
    }
    // Verify exact sum against known mathematical value:
    // keep_me: sum_{0..15} (i+7) = 120 + 112 = 232
    // leaf_step: even i in {0,2,4,6,8,10,12,14}: 3*i+5 => 3*56 + 40 = 208
    //            odd  i in {1,3,5,7,9,11,13,15}: 3*i+3 => 3*64 + 24 = 216
    // clamp_abs(i-10, 2, 20):
    //   i=0..8: |i-10| = 10,9,8,7,6,5,4,3,2 => sum = 54
    //   i=9: | -1 | = 1 -> clamped to 2
    //   i=10: 0 -> 2
    //   i=11: 1 -> 2
    //   i=12..15: 2,3,4,5 => sum = 14
    //   clamp total = 54 + 6 + 14 = 74
    // grand total = 232 + 208 + 216 + 74 = 730
    if sum != 730 { return 1 }
    return 0
}
`
	srcPath := filepath.Join(dir, "inline_attrs.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	mirOut, err := exec.Command(pillc, "mir", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir dump failed: %v\n%s", err, string(mirOut))
	}
	mirText := string(mirOut)
	mainIdx := strings.Index(mirText, "fn @main")
	if mainIdx < 0 {
		t.Fatalf("fn @main missing in MIR dump")
	}
	mainBody := mirText[mainIdx:]
	if strings.Contains(mainBody, "call @clamp_abs") {
		t.Fatalf("@inline function clamp_abs was not inlined into main:\n%s", mainBody)
	}
	if strings.Contains(mainBody, "call @mid_step") || strings.Contains(mainBody, "call @leaf_step") {
		t.Fatalf("multi-block helpers mid_step/leaf_step were not inlined bottom-up into main:\n%s", mainBody)
	}
	if !strings.Contains(mainBody, "call @keep_me") {
		t.Fatalf("@noinline function keep_me was unexpectedly inlined into main:\n%s", mainBody)
	}

	for _, flags := range [][]string{{}, {"--no-pass=inline"}} {
		exePath := filepath.Join(dir, "inline_attrs.exe")
		args := append([]string{"build"}, flags...)
		args = append(args, srcPath, "-o", exePath)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("compile (%v) failed: %v\n%s", flags, err, string(out))
		}
		if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
			t.Fatalf("run (%v) failed: %v\n%s", flags, err, string(out))
		}
	}
}

// TestStage3SROAStructsAndArrays verifies scalar replacement of non-escaping structs,
// nested structs, whole-struct copies, overwritten zero-init, and small fixed arrays
// with constant indices.
func TestStage3SROAStructsAndArrays(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `struct V2 {
    x: i64,
    y: i64,
}

struct Rect {
    lo: V2,
    hi: V2,
}

struct Acc4 {
    e0: i64,
    e1: i64,
    e2: i64,
    e3: i64,
}

fn v2_add(a: V2, b: V2) -> V2 {
    return V2 { x: a.x + b.x, y: a.y + b.y }
}

@noinline
fn work_sroa(n: i64) -> i64 {
    var p = V2 { x: 1, y: 2 }
    var arr = Acc4 { e0: 3, e1: 5, e2: 7, e3: 11 }
    var i: i64 = 0
    while i < n {
        let q = V2 { x: i + 1, y: i * 2 }
        p = v2_add(p, q)
        let r = Rect { lo: p, hi: q }
        let r2 = r
        arr.e0 = arr.e0 + r2.lo.x
        arr.e1 = arr.e1 + r2.hi.y
        arr.e2 = arr.e2 + (r2.lo.y - r2.hi.x)
        arr.e3 = arr.e3 + 1
        i += 1
    }
    return arr.e0 + arr.e1 + arr.e2 + arr.e3 + p.x + p.y
}

fn main() -> i32 {
    let v = work_sroa(10)
    // Verify exact deterministic result:
    // For i=0..9:
    //   p.x starts 1, adds (i+1): 2,4,7,11,16,22,29,37,46,56 => sum(p.x)=230, final p.x=56
    //   p.y starts 2, adds 2*i:   2,4,8,14,22,32,44,58,74,92 => sum(p.y)=350, final p.y=92
    //   sum(q.x)=sum(1..10)=55, sum(q.y)=sum(0,2..18)=90
    //   arr[0]=3+230=233, arr[1]=5+90=95, arr[2]=7+(350-55)=302, arr[3]=11+10=21
    //   total = 233+95+302+21+56+92 = 799
    if v != 799 { return 1 }
    return 0
}
`
	srcPath := filepath.Join(dir, "sroa_test.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	mirOut, err := exec.Command(pillc, "mir", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir dump failed: %v\n%s", err, string(mirOut))
	}
	mirText := string(mirOut)
	wIdx := strings.Index(mirText, "fn @work_sroa")
	if wIdx < 0 {
		t.Fatalf("fn @work_sroa missing in MIR dump")
	}
	wBody := mirText[wIdx:]
	if nextFn := strings.Index(wBody[1:], "fn @"); nextFn >= 0 {
		wBody = wBody[:nextFn+1]
	}
	if strings.Contains(wBody, "memcopy") || strings.Contains(wBody, "memzero") {
		t.Fatalf("SROA failed to eliminate memcopy/memzero in work_sroa:\n%s", wBody)
	}

	for _, flags := range [][]string{{}, {"--no-pass=sroa"}} {
		exePath := filepath.Join(dir, "sroa_test.exe")
		args := append([]string{"build"}, flags...)
		args = append(args, srcPath, "-o", exePath)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("compile (%v) failed: %v\n%s", flags, err, string(out))
		}
		if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
			t.Fatalf("run (%v) failed: %v\n%s", flags, err, string(out))
		}
	}
}

// TestStage3SmallAggregateRegABI verifies Day 18: internal calls passing and returning
// <= 16-byte aggregates (structs, slices, Option, Result + `?`) in 1-2 GPRs while
// keeping effect handlers on the indirect pointer ABI.
func TestStage3SmallAggregateRegABI(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `struct V2 {
    x: i64,
    y: i64,
}

struct RGB {
    r: i32,
    g: i32,
    b: i32,
}

struct Pair32 {
    a: i32,
    b: i32,
}

enum MyOpt {
    None,
    Some(i64),
}

enum MyRes {
    Ok(i64),
    Err(i32),
}

effect VecOps {
    fn shift(v: V2, d: i64) -> V2
}

fn h_shift(v: V2, d: i64) -> V2 {
    return V2 { x: v.x + d, y: v.y - d }
}

@noinline
fn add_v2(a: V2, b: V2) -> V2 {
    return V2 { x: a.x + b.x, y: a.y + b.y }
}

@noinline
fn mix_rgb(c: RGB, k: i32) -> RGB {
    return RGB { r: c.r + k, g: c.g + k * 2, b: c.b + k * 3 }
}

@noinline
fn swap_p32(p: Pair32) -> Pair32 {
    return Pair32 { a: p.b + 1, b: p.a + 2 }
}

@noinline
fn slice_tail(s: [u8]) -> [u8] {
    return s[1..s.len]
}

@noinline
fn maybe_double(x: i64) -> MyOpt {
    if x < 0 { return None }
    return Some(x * 2)
}

@noinline
fn checked_div(a: i64, b: i64) -> MyRes {
    if b == 0 { return Err(1) }
    return Ok(a / b)
}

@noinline
fn chain_try(a: i64, b: i64, c: i64) -> MyRes {
    let x = checked_div(a, b)?
    let y = checked_div(x + 10, c)?
    return Ok(y + 1)
}

fn main() -> i32 {
    let v = add_v2(V2 { x: 10, y: 20 }, V2 { x: 3, y: 7 })
    if v.x != 13 or v.y != 27 { return 1 }

    let c = mix_rgb(RGB { r: 1, g: 2, b: 3 }, 5)
    if c.r != 6 or c.g != 12 or c.b != 18 { return 2 }

    let p = swap_p32(Pair32 { a: 10, b: 20 })
    if p.a != 21 or p.b != 12 { return 3 }

    let s = slice_tail("hello")
    if s.len != 4 or s[0] != b'e' or s[3] != b'o' { return 4 }

    var opt_sum: i64 = 0
    match maybe_double(21) {
        Some(val) => { opt_sum += val }
        None => { return 5 }
    }
    match maybe_double(-1) {
        Some(_val) => { return 6 }
        None => { opt_sum += 1 }
    }
    if opt_sum != 43 { return 7 }

    match chain_try(100, 5, 3) {
        Ok(val) => { if val != 11 { return 8 } }
        Err(_e) => { return 9 }
    }
    match chain_try(100, 0, 3) {
        Ok(_val) => { return 10 }
        Err(e) => { if e != 1 { return 11 } }
    }

    var ev = V2 { x: 0, y: 0 }
    with VecOps(h_shift) {
        ev = VecOps.shift(V2 { x: 40, y: 50 }, 7)
    }
    if ev.x != 47 or ev.y != 43 { return 12 }

    return 0
}
`
	srcPath := filepath.Join(dir, "reg_abi.pill")
	exePath := filepath.Join(dir, "reg_abi.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("small aggregate reg ABI test failed: %v\n%s", err, string(out))
	}
}

// TestStage3DeepRecursionStackSafety verifies Day 19 self-recursive inlining and the
// stack-growth guard: recursive callers must not inline large stack frames and must
// survive deep recursion (depth 2000) without stack overflow or miscompilation.
func TestStage3DeepRecursionStackSafety(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `struct BigFrame {
    a0: i64, a1: i64, a2: i64, a3: i64,
    a4: i64, a5: i64, a6: i64, a7: i64,
    a8: i64, a9: i64, a10: i64, a11: i64,
    a12: i64, a13: i64, a14: i64, a15: i64,
}

fn big_local_helper(n: i64) -> i64 {
    var buf = BigFrame {
        a0: n, a1: 0, a2: 0, a3: 0,
        a4: 0, a5: 0, a6: 0, a7: 0,
        a8: 0, a9: 0, a10: 0, a11: 0,
        a12: 0, a13: 0, a14: 0, a15: 0,
    }
    return buf.a0 & 7
}

fn deep_rec(n: i64) -> i64 {
    if n <= 0 { return 0 }
    return big_local_helper(n) + deep_rec(n - 1)
}

fn fib_rec(n: i64) -> i64 {
    if n <= 1 { return n }
    return fib_rec(n - 1) + fib_rec(n - 2)
}

fn fib_xor_rec(n: i64) -> i64 {
    if n <= 1 { return n }
    return fib_xor_rec(n - 1) + (fib_xor_rec(n - 2) ^ 1)
}

fn main() -> i32 {
    // 2000 = 250 * 8; sum_{k=0..7} k = 28; 250 * 28 = 7000
    if deep_rec(2000) != 7000 { return 1 }
    if fib_rec(20) != 6765 { return 2 }
    if fib_xor_rec(10) != 89 { return 3 }
    return 0
}
`
	srcPath := filepath.Join(dir, "deep_rec.pill")
	exePath := filepath.Join(dir, "deep_rec.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("deep recursion test failed: %v\n%s", err, string(out))
	}
}

// TestPhase2SROAMixedAndFloatStructs verifies SROA eliminates aggregate allocas and memcopy
// for mixed-width structs copied from pointers, float structs, sub-word structs, and local slices.
func TestPhase2SROAMixedAndFloatStructs(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `struct TreeNode {
    key: i64,
    left: i32,
    right: i32,
}

struct Vec3F {
    x: f64,
    y: f64,
    z: f64,
}

struct Pack {
    a: u8,
    b: u16,
    c: i32,
    d: i64,
}

@noinline
fn read_tree_ptr(nodes: *TreeNode, idx: usize) -> i64 {
    unsafe {
        let nd = nodes[idx]
        return nd.key * 3 + i64(nd.left) * 5 + i64(nd.right) * 7
    }
}

@noinline
fn vec3_eval(a: Vec3F) -> f64 {
    let b = a
    return b.x * 2.0 + b.y * 3.0 + b.z * 4.0
}

@noinline
fn pack_eval(p: *Pack) -> i64 {
    unsafe {
        let q = p[0]
        return i64(q.a) + i64(q.b) * 2 + i64(q.c) * 3 + q.d * 4
    }
}

@noinline
fn pack_local(a: u8, b: u16, c: i32, d: i64) -> i64 {
    let p = Pack { a: a, b: b, c: c, d: d }
    let q = p
    return i64(q.a) + i64(q.b) * 2 + i64(q.c) * 3 + q.d * 4
}

@noinline
fn pack_reg_abi(p: Pack) -> i64 {
    let q = p
    return i64(q.a) + i64(q.b) * 2 + i64(q.c) * 3 + q.d * 4
}

@noinline
fn slice_copy_sum(s: [u8]) -> i64 {
    let sub = s[1..s.len]
    let sub2 = sub
    var acc: i64 = 0
    var i: usize = 0
    while i < sub2.len {
        acc += i64(sub2[i])
        i += 1
    }
    return acc
}

fn main() -> i32 {
    let nodes = [
        TreeNode { key: 100, left: 2, right: 3 },
        TreeNode { key: 50, left: -1, right: 4 },
    ]
    let sl = nodes[0..2]
    if read_tree_ptr(sl.ptr, 0) != 331 { return 1 }
    if read_tree_ptr(sl.ptr, 1) != 173 { return 2 }

    let fv = vec3_eval(Vec3F { x: 1.5, y: 2.5, z: 3.5 })
    if fv != 24.5 { return 3 }

    let pa = [Pack { a: 7, b: 11, c: -3, d: 13 }]
    let psl = pa[0..1]
    if pack_eval(psl.ptr) != 72 { return 4 }
    if slice_copy_sum("abcd") != 297 { return 5 }
    if pack_local(7, 11, -3, 13) != 72 { return 6 }
    if pack_reg_abi(Pack { a: 7, b: 11, c: -3, d: 13 }) != 72 { return 7 }
    return 0
}
`
	srcPath := filepath.Join(dir, "sroa_phase2.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	mirOut, err := exec.Command(pillc, "mir", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir dump failed: %v\n%s", err, string(mirOut))
	}
	mirText := string(mirOut)

	extractFn := func(name string) string {
		marker := "fn @" + name
		idx := strings.Index(mirText, marker)
		if idx < 0 {
			t.Fatalf("%s missing in MIR dump:\n%s", marker, mirText)
		}
		body := mirText[idx:]
		if nextFn := strings.Index(body[1:], "\nfn @"); nextFn >= 0 {
			body = body[:nextFn+1]
		}
		return body
	}

	for _, tc := range []struct {
		fn   string
		bans []string
	}{
		{"read_tree_ptr", []string{"memcopy", "alloca 16"}},
		{"vec3_eval", []string{"memcopy", "alloca 24"}},
		{"pack_eval", []string{"memcopy", "alloca 16"}},
		{"pack_local", []string{"memcopy", "alloca 16"}},
		{"slice_copy_sum", []string{"memcopy", "alloca 16"}},
	} {
		body := extractFn(tc.fn)
		for _, ban := range tc.bans {
			if strings.Contains(body, ban) {
				t.Fatalf("SROA failed in %s: unexpected %q in MIR:\n%s", tc.fn, ban, body)
			}
		}
	}

	for _, flags := range [][]string{{}, {"--no-pass=sroa"}} {
		exeWin := filepath.Join(dir, "sroa_phase2_win.exe")
		args := append([]string{"build"}, flags...)
		args = append(args, srcPath, "-o", exeWin)
		if out, err := exec.Command(pillc, args...).CombinedOutput(); err != nil {
			t.Fatalf("Windows compile (%v) failed: %v\n%s", flags, err, string(out))
		}
		if out, err := exec.Command(exeWin).CombinedOutput(); err != nil {
			t.Fatalf("Windows run (%v) failed: %v\n%s", flags, err, string(out))
		}
		if _, err := exec.LookPath("wsl"); err == nil {
			exeLin := filepath.Join(dir, "sroa_phase2_lin")
			largs := append([]string{"build", "--target=linux"}, flags...)
			largs = append(largs, srcPath, "-o", exeLin)
			if out, err := exec.Command(pillc, largs...).CombinedOutput(); err != nil {
				t.Fatalf("Linux compile (%v) failed: %v\n%s", flags, err, string(out))
			}
			wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(exeLin, "\\", "/")).Output()
			if err == nil {
				wslBin := strings.TrimSpace(string(wslBinBytes))
				script := "f=$(mktemp)\ncp '" + wslBin + "' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\nexit $rc\n"
				cmd := exec.Command("wsl", "bash", "-s")
				cmd.Stdin = strings.NewReader(script)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("Linux run (%v) failed: %v\n%s", flags, err, string(out))
				}
			}
		}
	}
}
