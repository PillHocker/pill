package main

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestStage2WindowsCalleeSavedXMM verifies that a caller holding 10+ live f64
// and f32 values across a call that aggressively uses all XMM registers
// preserves every caller value intact (Windows xmm6..xmm15 save/restore rule +
// Linux spill/reload across calls).
func TestStage2WindowsCalleeSavedXMM(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `fn clobber_all(a: f64, b: f64, c: f64, d: f64) -> f64 {
    var x0: f64 = a + 1.125
    var x1: f64 = b + 2.25
    var x2: f64 = c + 3.375
    var x3: f64 = d + 4.5
    var x4: f64 = x0 * 1.5 - x1
    var x5: f64 = x2 * 1.25 + x3
    var x6: f64 = x4 * x5 + 0.5
    var x7: f64 = x6 - x0 * 0.75
    var x8: f64 = x7 + x1 * 0.25
    var x9: f64 = x8 * 0.5 + x2
    var x10: f64 = x9 - x3 * 0.125
    var x11: f64 = x10 + x4 * 0.0625
    var i: i64 = 0
    while i < 8 {
        x0 = x0 + 0.25
        x1 = x1 + 0.5
        x2 = x2 - 0.125
        x3 = x3 + 0.0625
        x4 = x4 + x0 * 0.125
        x5 = x5 - x1 * 0.0625
        x6 = x6 + x2 * 0.25
        x7 = x7 + x3 * 0.5
        x8 = x8 - x4 * 0.03125
        x9 = x9 + x5 * 0.03125
        x10 = x10 + x6 * 0.015625
        x11 = x11 - x7 * 0.015625
        i += 1
    }
    return x0 + x1 + x2 + x3 + x4 + x5 + x6 + x7 + x8 + x9 + x10 + x11
}

fn caller_holds_12_floats(seed: i64) -> i64 {
    var f0: f64 = f64(seed) + 1.0
    var f1: f64 = f64(seed) + 2.0
    var f2: f64 = f64(seed) + 3.0
    var f3: f64 = f64(seed) + 4.0
    var f4: f64 = f64(seed) + 5.0
    var f5: f64 = f64(seed) + 6.0
    var f6: f64 = f64(seed) + 7.0
    var f7: f64 = f64(seed) + 8.0
    var f8: f64 = f64(seed) + 9.0
    var f9: f64 = f64(seed) + 10.0
    var f10: f64 = f64(seed) + 11.0
    var f11: f64 = f64(seed) + 12.0
    var acc: f64 = 0.0
    var k: i64 = 0
    while k < 4 {
        let r = clobber_all(f0, f1, f2, f3)
        acc = acc + r * 0.0 + f0 + f1 + f2 + f3 + f4 + f5 + f6 + f7 + f8 + f9 + f10 + f11
        f0 = f0 + 0.5
        f1 = f1 + 0.5
        f2 = f2 + 0.5
        f3 = f3 + 0.5
        f4 = f4 + 0.5
        f5 = f5 + 0.5
        f6 = f6 + 0.5
        f7 = f7 + 0.5
        f8 = f8 + 0.5
        f9 = f9 + 0.5
        f10 = f10 + 0.5
        f11 = f11 + 0.5
        k += 1
    }
    // seed=3: initial sum = (4+5+...+15) = 114
    // k=0: 114; k=1: 114+6=120; k=2: 126; k=3: 132 -> total = 492
    return i64(acc)
}

fn main() -> i32 {
    let v = caller_holds_12_floats(3)
    if v != 492 { return 1 }
    return 0
}
`
	srcPath := filepath.Join(dir, "xmm_callee_saved.pill")
	exePath := filepath.Join(dir, "xmm_callee_saved.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("callee-saved XMM test failed: %v\n%s", err, string(out))
	}
}

// TestStage2MixedFloatCallABI verifies mixed int+float calls from 0 to 12
// arguments (including >4 stack args on Windows and >6 int / >8 float on Linux),
// f32 and f64 return values, indirect calls via algebraic effects, and sqrt.
func TestStage2MixedFloatCallABI(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `effect MathOps {
    fn combine(a: i64, x: f64, b: i64, y: f32, c: f64) -> f64
}

fn h_combine(a: i64, x: f64, b: i64, y: f32, c: f64) -> f64 {
    return f64(a) * x + f64(b) * f64(y) - c
}

fn call_eff(a: i64, x: f64, b: i64, y: f32, c: f64) -> f64 / MathOps {
    return MathOps.combine(a, x, b, y, c)
}

fn mix12(
    i0: i64, f0: f64, i1: i64, f1: f32,
    i2: i64, f2: f64, i3: i64, f3: f32,
    i4: i64, f4: f64, i5: i64, f5: f64,
) -> f64 {
    let s_i = f64(i0 + i1 * 2 + i2 * 3 + i3 * 4 + i4 * 5 + i5 * 6)
    let s_f = f0 + f64(f1) * 2.0 + f2 * 3.0 + f64(f3) * 4.0 + f4 * 5.0 + f5 * 6.0
    return s_i + s_f
}

fn ten_f64(
    a0: f64, a1: f64, a2: f64, a3: f64, a4: f64,
    a5: f64, a6: f64, a7: f64, a8: f64, a9: f64,
) -> f64 {
    return a0 * 1.0 + a1 * 2.0 + a2 * 3.0 + a3 * 4.0 + a4 * 5.0 +
           a5 * 6.0 + a6 * 7.0 + a7 * 8.0 + a8 * 9.0 + a9 * 10.0
}

fn ret_f32(a: f32, b: f32) -> f32 {
    return sqrt_f32(a * a + b * b)
}

fn main() -> i32 {
    // s_i = 1 + 4 + 9 + 16 + 25 + 36 = 91
    // s_f = 0.5 + 1.0*2 + 1.5*3 + 2.0*4 + 2.5*5 + 3.0*6 = 0.5 + 2 + 4.5 + 8 + 12.5 + 18 = 45.5
    let m = mix12(1, 0.5, 2, 1.0, 3, 1.5, 4, 2.0, 5, 2.5, 6, 3.0)
    if i64(m * 2.0) != 273 { return 1 }

    // 1*1 + 2*2 + ... + 10*10 = 385
    let tf = ten_f64(1.0, 2.0, 3.0, 4.0, 5.0, 6.0, 7.0, 8.0, 9.0, 10.0)
    if i64(tf) != 385 { return 2 }

    // 3-4-5 right triangle in f32 via sqrt_f32
    let hyp = ret_f32(3.0, 4.0)
    if i64(hyp) != 5 { return 3 }

    // sqrt_f64
    let s = sqrt_f64(2025.0)
    if i64(s) != 45 { return 4 }

    // Negate f64 & f32 including -0.0 preservation
    let z: f64 = 0.0
    let nz: f64 = -z
    let inv_nz = 1.0 / nz
    if not (inv_nz < -1000000.0) { return 5 }

    // Effect handler indirect call with mixed int + f64 + f32 args and f64 return
    var er: f64 = 0.0
    with MathOps(h_combine) {
        er = call_eff(3, 4.5, 2, 1.25, 1.0)
    }
    // 3*4.5 + 2*1.25 - 1.0 = 13.5 + 2.5 - 1.0 = 15.0
    if i64(er) != 15 { return 6 }

    return 0
}
`
	srcPath := filepath.Join(dir, "float_abi.pill")
	exePath := filepath.Join(dir, "float_abi.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("float ABI test failed: %v\n%s", err, string(out))
	}
}

// TestStage2FloatConstFoldExact checks that MIR float constant folding matches
// IEEE-754 hardware results bit-for-bit across normals, subnormals, ties, NaN, Inf, -0.0.
func TestStage2FloatConstFoldExact(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	type fpair struct {
		a, b float64
		sa   string
		sb   string
	}
	pairs := []fpair{
		{1.5, 2.25, "1.5", "2.25"},
		{0.1, 0.2, "0.1", "0.2"},
		{1e-308, 1e-308, "1e-308", "1e-308"},
		{1e308, 1e308, "1e308", "1e308"},
		{1.0, 3.0, "1.0", "3.0"},
		{7.0, 11.0, "7.0", "11.0"},
		{1.0000000000000002, 1.0000000000000002, "1.0000000000000002", "1.0000000000000002"},
		{1e-310, 3.0, "1e-310", "3.0"},
		{5e-324, 5e-324, "5e-324", "5e-324"},
		{0.0, 0.0, "0.0", "0.0"},
		{1.0, 0.0, "1.0", "0.0"},
		{3.141592653589793, 2.718281828459045, "3.141592653589793", "2.718281828459045"},
		{-1.5, 1.5, "-1.5", "1.5"},
		{math.Copysign(0, -1), math.Copysign(0, -1), "-0.0", "-0.0"},
		{math.Copysign(0, -1), 0.0, "-0.0", "0.0"},
		{9007199254740992.0, 1.0, "9007199254740992.0", "1.0"},
		{9007199254740993.0, 1.0, "9007199254740993.0", "1.0"},
	}

	var b strings.Builder
	b.WriteString("fn f64_bits(x: f64) -> u64 {\n")
	b.WriteString("    var v: f64 = x\n")
	b.WriteString("    let p = (&v as *u64)\n")
	b.WriteString("    return *p\n")
	b.WriteString("}\n")
	b.WriteString("fn check_eq(got: f64, exp: u64, code: i32) -> i32 {\n")
	b.WriteString("    let gb = f64_bits(got)\n")
	b.WriteString("    // Any quiet NaN is valid if expected is NaN\n")
	b.WriteString("    if (exp & 0x7FF0000000000000) == 0x7FF0000000000000 and (exp & 0x000FFFFFFFFFFFFF) != 0 {\n")
	b.WriteString("        if (gb & 0x7FF0000000000000) == 0x7FF0000000000000 and (gb & 0x000FFFFFFFFFFFFF) != 0 { return 0 }\n")
	b.WriteString("        return code\n")
	b.WriteString("    }\n")
	b.WriteString("    if gb != exp { return code }\n")
	b.WriteString("    return 0\n")
	b.WriteString("}\n")
	b.WriteString("fn main() -> i32 {\n")
	b.WriteString("    var rc: i32 = 0\n")

	code := 1
	for _, p := range pairs {
		ops := []struct {
			sym string
			val float64
		}{
			{"+", p.a + p.b},
			{"-", p.a - p.b},
			{"*", p.a * p.b},
			{"/", p.a / p.b},
		}
		for _, op := range ops {
			bits := math.Float64bits(op.val)
			b.WriteString(fmt.Sprintf("    rc = check_eq((%s) %s (%s), u64(%d), %d)\n", p.sa, op.sym, p.sb, bits, code))
			b.WriteString("    if rc != 0 { return rc }\n")
			code++
		}
	}
	// Verify x + 0.0, x * 0.0, x - x are NEVER folded away incorrectly for -0.0 and NaN
	b.WriteString("    var neg_zero: f64 = -0.0\n")
	b.WriteString("    var pos_zero: f64 = 0.0\n")
	b.WriteString("    var nan_v: f64 = pos_zero / pos_zero\n")
	b.WriteString("    // (-0.0) + 0.0 must be +0.0, NOT -0.0!\n")
	b.WriteString("    if f64_bits(neg_zero + 0.0) != u64(0) { return 200 }\n")
	b.WriteString("    // (-1.0) * 0.0 must be -0.0, NOT +0.0!\n")
	b.WriteString("    var neg_one: f64 = -1.0\n")
	b.WriteString("    if f64_bits(neg_one * 0.0) != u64(9223372036854775808) { return 201 }\n")
	b.WriteString("    // NaN - NaN must stay NaN, NOT 0.0!\n")
	b.WriteString("    let nn = nan_v - nan_v\n")
	b.WriteString("    if nn == nn { return 202 }\n")
	b.WriteString("    return 0\n")
	b.WriteString("}\n")

	srcPath := filepath.Join(dir, "float_cfold.pill")
	exeFold := filepath.Join(dir, "float_cfold.exe")
	exeNoFold := filepath.Join(dir, "float_cfold_nofold.exe")
	if err := os.WriteFile(srcPath, []byte(b.String()), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exeFold).CombinedOutput(); err != nil {
		t.Fatalf("compile folded failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exeFold).CombinedOutput(); err != nil {
		t.Fatalf("folded run failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(pillc, "build", "--no-pass=const-fold", srcPath, "-o", exeNoFold).CombinedOutput(); err != nil {
		t.Fatalf("compile --no-pass=const-fold failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exeNoFold).CombinedOutput(); err != nil {
		t.Fatalf("unfolded run failed: %v\n%s", err, string(out))
	}
}
