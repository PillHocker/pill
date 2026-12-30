package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestPillSignatureKeywordsPlyPlowPea(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `effect Math {
    fn combine(a: i64, b: i64) -> i64
    fn scale(x: i64) -> i64
}

effect Offset {
    fn bias(x: i64) -> i64
}

pea fn add_op(a: i64, b: i64) -> i64 { return a + b }
pea fn mul_op(a: i64, b: i64) -> i64 { return a * b }
pea fn dbl(x: i64) -> i64 { return x * 2 }
pea fn tri(x: i64) -> i64 { return x * 3 }
pea fn plus_ten(x: i64) -> i64 { return x + 10 }

fn compute(a: i64, b: i64) -> i64 / Math {
    return Math.scale(Math.combine(a, b))
}

fn compute_both(a: i64, b: i64) -> i64 / Math + Offset {
    return Offset.bias(Math.scale(Math.combine(a, b)))
}

pea fn saxpy_plow(a: f64, x: *f64, y: *mut f64, n: usize) {
    plow i in 0..n {
    unsafe {
            y[i] = a * x[i] + y[i]
    }
    }
}

pea fn sum_f64_plow(x: *f64, n: usize) -> f64 {
    unsafe {
        var acc: f64 = 0.0
        plow i in 0..n {
            acc = acc + x[i]
        }
        return acc
    }
}

pea fn sum_plow(n: i64) -> i64 {
    var acc: i64 = 0
    plow i in 1..=n {
        acc += i64(i)
    }
    return acc
}

fn main() -> i32 {
    // 1. ply lexical effect handlers + nested restore
    var eff_ok = false
    ply Math(add_op, dbl) {
        let outer = compute(3, 4) // 14
        let inner = ply Math(mul_op, tri) {
            compute(3, 4) // 36 (ply as expression!)
        }
        let restored = compute(5, 6) // 22
        if outer == 14 and inner == 36 and restored == 22 { eff_ok = true }
    }
    if not eff_ok { return 1 }

    // 2. Multi-effect ply expression: ply Math(...), Offset(...) { ... }
    let multi = ply Math(add_op, dbl), Offset(plus_ten) {
        compute_both(3, 4) // (3+4)*2 + 10 = 24
    }
    if multi != 24 { return 4 }

    // 3. plow inclusive range loop inside pea fn
    if sum_plow(10) != 55 { return 2 }

    // 4. inline pea capsule block expression
    let cap = pea {
        var s: i64 = 0
        plow i in 0..10 { s += i64(i) }
        s
    }
    if cap != 45 { return 3 }
    return 0
}
`
	srcPath := filepath.Join(dir, "keywords.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "run", srcPath).CombinedOutput(); err != nil {
		t.Fatalf("ply/plow/pea run failed: %v\n%s", err, string(out))
	}

	// Verify `plow i in 0..n` auto-vectorizes to AVX2 FMA3 with ZERO runtime alias checks,
	// and `sum_f64_plow` vectorizes float reduction without needing @fast_math.
	vecOut, err := exec.Command(pillc, "mir", "--explain-vec", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir --explain-vec failed: %v\n%s", err, string(vecOut))
	}
	vecStr := string(vecOut)
	if !strings.Contains(vecStr, "vec @saxpy_plow") || !strings.Contains(vecStr, "vectorized") {
		t.Fatalf("expected saxpy_plow to vectorize, got:\n%s", vecStr)
	}
	if !strings.Contains(vecStr, "vec @sum_f64_plow") {
		t.Fatalf("expected sum_f64_plow to vectorize float reduction, got:\n%s", vecStr)
	}

	// Verify `pea fn` statically rejects heap allocation
	badPea := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8

pea fn bad_capsule() -> *mut u8 {
    unsafe {
        return HeapAlloc(GetProcessHeap(), 8, 64)
    }
}
fn main() -> i32 { return 0 }
`
	badPath := filepath.Join(dir, "bad_pea.pill")
	if err := os.WriteFile(badPath, []byte(badPea), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(pillc, "check", badPath).CombinedOutput()
	if err == nil {
		t.Fatalf("expected pea fn calling HeapAlloc to fail / no_alloc check, but it succeeded")
	}
	if !strings.Contains(string(out), "no_alloc") {
		t.Fatalf("expected no_alloc diagnostic for pea fn, got:\n%s", string(out))
	}

	// Verify inline `pea { ... }` block ALSO statically rejects heap allocation
	badInlinePea := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8

fn main() -> i32 {
    unsafe {
        let _p = pea {
            HeapAlloc(GetProcessHeap(), 8, 64)
        }
        return 0
    }
}
`
	badInlinePath := filepath.Join(dir, "bad_inline_pea.pill")
	if err := os.WriteFile(badInlinePath, []byte(badInlinePea), 0644); err != nil {
		t.Fatal(err)
	}
	out2, err2 := exec.Command(pillc, "check", badInlinePath).CombinedOutput()
	if err2 == nil {
		t.Fatalf("expected inline pea { ... } calling HeapAlloc to fail / no_alloc check, but it succeeded")
	}
	if !strings.Contains(string(out2), "no_alloc") {
		t.Fatalf("expected no_alloc diagnostic for inline pea block, got:\n%s", string(out2))
	}

	// Verify inline `pea { ... }` ALSO catches TRANSITIVE heap allocation via a wrapper function
	badTransPea := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8

fn alloc_wrapper() -> *mut u8 {
    unsafe {
        return HeapAlloc(GetProcessHeap(), 8, 64)
    }
}

fn main() -> i32 {
    let _p = pea {
        alloc_wrapper()
    }
    return 0
}
`
	badTransPath := filepath.Join(dir, "bad_trans_pea.pill")
	if err := os.WriteFile(badTransPath, []byte(badTransPea), 0644); err != nil {
		t.Fatal(err)
	}
	out3, err3 := exec.Command(pillc, "check", badTransPath).CombinedOutput()
	if err3 == nil {
		t.Fatalf("expected inline pea { ... } calling transitive allocator to fail / no_alloc check, but it succeeded")
	}
	if !strings.Contains(string(out3), "no_alloc") {
		t.Fatalf("expected no_alloc diagnostic for transitive inline pea block, got:\n%s", string(out3))
	}

	// Verify lexical `ply` direct-call devirtualization: examples/ply_devirt.pill must run cleanly
	// and its MIR for `main` must contain zero `call_indirect` instructions!
	devirtPath := filepath.Join("..", "examples", "ply_devirt.pill")
	if out, err := exec.Command(pillc, "run", devirtPath).CombinedOutput(); err != nil {
		t.Fatalf("examples/ply_devirt.pill failed: %v\n%s", err, string(out))
	}
	mirOut, err := exec.Command(pillc, "mir", devirtPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir examples/ply_devirt.pill failed: %v\n%s", err, string(mirOut))
	}
	if strings.Contains(string(mirOut), "call_indirect") {
		t.Fatalf("expected lexical ply in examples/ply_devirt.pill to devirtualize (no call_indirect), got:\n%s", string(mirOut))
	}

	// Verify std.math.vec + std.ds.ringbuf compile and run cleanly
	stdlibSrc := `import std.math.vec { * }
import std.ds.ringbuf { * }

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8

fn main() -> i32 {
    unsafe {
        let a = HeapAlloc(GetProcessHeap(), 8, 32) as *mut f64
        let b = HeapAlloc(GetProcessHeap(), 8, 32) as *mut f64
        a[0] = 1.0
        a[1] = 2.0
        a[2] = 3.0
        a[3] = 4.0
        b[0] = 10.0
        b[1] = 20.0
        b[2] = 30.0
        b[3] = 40.0
        let d = vec_dot_f64(a as *f64, b as *f64, 4)
        if i64(d) != 300 { return 1 }
        vec_axpy_f64(2.0, a as *f64, b, 4)
        if i64(b[3]) != 48 { return 2 }

        let rmem = HeapAlloc(GetProcessHeap(), 8, 32) as *mut i64
        var rb = ring_new(rmem, 4)
        if not ring_is_empty(rb) { return 3 }
        if not ring_push(inout rb, 11) { return 4 }
        if not ring_push(inout rb, 22) { return 5 }
        if not ring_push(inout rb, 33) { return 6 }
        if not ring_push(inout rb, 44) { return 7 }
        if not ring_is_full(rb) { return 8 }
        if ring_push(inout rb, 55) { return 9 }
        var v: i64 = 0
        if not ring_pop(inout rb, inout v) or v != 11 { return 10 }
        if not ring_push(inout rb, 55) { return 11 }
        if ring_len(rb) != 4 { return 12 }
        return 0
    }
}
`
	stdlibPath := filepath.Join(dir, "stdlib_vec_ring.pill")
	if err := os.WriteFile(stdlibPath, []byte(stdlibSrc), 0644); err != nil {
		t.Fatal(err)
	}
	stdlibCmd := exec.Command(pillc, "run", stdlibPath)
	stdlibCmd.Dir = ".."
	if out, err := stdlibCmd.CombinedOutput(); err != nil {
		t.Fatalf("std.math.vec + std.ds.ringbuf test failed: %v\n%s", err, string(out))
	}
}
