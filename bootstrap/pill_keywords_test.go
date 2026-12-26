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

pea fn add_op(a: i64, b: i64) -> i64 { return a + b }
pea fn mul_op(a: i64, b: i64) -> i64 { return a * b }
pea fn dbl(x: i64) -> i64 { return x * 2 }
pea fn tri(x: i64) -> i64 { return x * 3 }

fn compute(a: i64, b: i64) -> i64 / Math {
    return Math.scale(Math.combine(a, b))
}

pea fn saxpy_plow(a: f64, x: *f64, y: *mut f64, n: usize) {
    plow i in 0..n {
        y[i] = a * x[i] + y[i]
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
        var inner: i64 = 0
        ply Math(mul_op, tri) {
            inner = compute(3, 4) // 36
        }
        let restored = compute(5, 6) // 22
        if outer == 14 and inner == 36 and restored == 22 { eff_ok = true }
    }
    if not eff_ok { return 1 }

    // 2. plow inclusive range loop inside pea fn
    if sum_plow(10) != 55 { return 2 }

    // 3. inline pea capsule block expression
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

	// Verify `plow i in 0..n` auto-vectorizes to AVX2 FMA3
	vecOut, err := exec.Command(pillc, "mir", "--explain-vec", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir --explain-vec failed: %v\n%s", err, string(vecOut))
	}
	if !strings.Contains(string(vecOut), "vec @saxpy_plow") || !strings.Contains(string(vecOut), "vectorized") {
		t.Fatalf("expected saxpy_plow to vectorize, got:\n%s", string(vecOut))
	}

	// Verify `pea fn` statically rejects heap allocation
	badPea := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8

pea fn bad_capsule() -> *mut u8 {
    return HeapAlloc(GetProcessHeap(), 8, 64)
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
}
