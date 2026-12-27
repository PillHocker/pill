package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestForRangeAndSlice(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

@noinline
fn saxpy_for(x: *f64, y: *mut f64, n: usize, k: f64) {
    unsafe {
        for i in 0..n {
            y[i] = y[i] + x[i] * k
        }
    }
}

fn main() -> i32 {
    unsafe {
        // 1. Default usize exclusive range 0..10 -> 45
        var s1: usize = 0
        for i in 0..10 {
            s1 += i
        }
        if s1 != 45 { return 1 }

        // 2. Inclusive range 0..=10 -> 55
        var s2: usize = 0
        for i in 0..=10 {
            s2 += i
        }
        if s2 != 55 { return 2 }

        // 3. Signed negative exclusive & inclusive ranges
        var s3: i64 = 0
        for i in (-5)..5 {
            s3 += i
        }
        if s3 != -5 { return 3 }

        var s4: i64 = 0
        for i in (-3)..=3 {
            s4 += i
        }
        if s4 != 0 { return 4 }

        // 4. Type inferred from upper bound (i32)
        let lim32: i32 = 8
        var s5: i32 = 0
        for i in 0..lim32 {
            s5 += i
        }
        if s5 != 28 { return 5 }

        // 5. Empty ranges (lo >= hi)
        var s6: i64 = 99
        for i in 5..5 { s6 += i64(i) }
        for i in 10..5 { s6 += i64(i) }
        for i in (-2)..(-5) { s6 += i }
        if s6 != 99 { return 6 }

        // 6. Nested loops + continue + break
        var s7: usize = 0
        for i in 0..6 {
            if i == 2 { continue }
            for j in 0..6 {
                if j == 4 { break }
                s7 += i * 10 + j
            }
        }
        // i in {0,1,3,4,5} (sum=13), j in {0,1,2,3} (4 values, sum=6): 13*10*4 + 5*6 = 520 + 30 = 550
        if s7 != 550 { return 7 }

        // 7. Slice iteration: for b in "hello"
        var s8: i64 = 0
        for b in "hello" {
            s8 += i64(b)
        }
        if s8 != 532 { return 8 }

        // 8. Vectorized for-range saxpy
        let heap = GetProcessHeap()
        let x = HeapAlloc(heap, 8, 512) as *mut f64
        let y = HeapAlloc(heap, 8, 512) as *mut f64
        for i in 0..64 {
            x[i] = f64(i64(i))
            y[i] = 1.0
        }
        saxpy_for(x, y, 64, 2.0)
        for i in 0..64 {
            if y[i] != 1.0 + f64(i64(i)) * 2.0 { return 9 }
        }
        HeapFree(heap, 0, x as *mut u8)
        HeapFree(heap, 0, y as *mut u8)

        return 0
    }
}
`
	srcPath := filepath.Join(dir, "for_range.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// Verify both --mir and --ast backends produce exit 0
	for _, flag := range []string{"--mir", "--ast"} {
		exePath := filepath.Join(dir, "for_range_"+flag[2:]+".exe")
		if out, err := exec.Command(pillc, "build", flag, srcPath, "-o", exePath).CombinedOutput(); err != nil {
			t.Fatalf("build %s failed: %v\n%s", flag, err, string(out))
		}
		if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
			t.Fatalf("run %s failed: %v\n%s", flag, err, string(out))
		}
	}

	// Verify `for i in 0..n` in saxpy_for vectorizes cleanly
	out, err := exec.Command(pillc, "mir", "--explain-vec", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir --explain-vec failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "vec @saxpy_for") || !strings.Contains(string(out), "vectorized (VF=4") {
		t.Fatalf("expected saxpy_for to vectorize, got:\n%s", string(out))
	}
}
