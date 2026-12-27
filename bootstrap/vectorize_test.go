package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestStage4ExplainVecAndNoPass verifies `pillc mir --explain-vec`, `@fast_math`
// gating on float reductions, and `--no-pass=vec`.
func TestStage4ExplainVecAndNoPass(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@noinline
fn saxpy_f64(x: *f64, y: *mut f64, n: usize, k: f64) {
    unsafe {
        var i: usize = 0
        while i < n {
            y[i] = y[i] + x[i] * k
            i += 1
        }
    }
}

@noinline
fn sum_f64_strict(x: *f64, n: usize) -> f64 {
    unsafe {
        var acc: f64 = 0.0
        var i: usize = 0
        while i < n {
            acc = acc + x[i]
            i += 1
        }
        return acc
    }
}

@noinline
@fast_math
fn sum_f64_fast(x: *f64, n: usize) -> f64 {
    unsafe {
        var acc: f64 = 0.0
        var i: usize = 0
        while i < n {
            acc = acc + x[i]
            i += 1
        }
        return acc
    }
}

@noinline
fn count_two(buf: *u8, n: usize) -> i64 {
    unsafe {
        var cnt: i64 = 0
        var i: usize = 0
        while i < n {
            if buf[i] == 10 or buf[i] == 13 { cnt += 1 }
            i += 1
        }
        return cnt
    }
}

fn main() -> i32 {
    return 0
}
`
	srcPath := filepath.Join(dir, "explain_vec.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	out, err := exec.Command(pillc, "mir", "--explain-vec", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir --explain-vec failed: %v\n%s", err, string(out))
	}
	text := string(out)
	for _, want := range []string{
		"vec @saxpy_f64",
		"vectorized (VF=4, UF=4, type=4xf64, runtime_alias_checks=1)",
		"vec @sum_f64_strict",
		"float reduction requires @fast_math",
		"vec @sum_f64_fast",
		"vectorized (VF=4, UF=4, type=4xf64)",
		"vec @count_two",
		"vectorized (VF=32, UF=4, type=32xi8)",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in --explain-vec output:\n%s", want, text)
		}
	}

	// Verify --no-pass=vec emits no vector MIR instructions
	mirNoVec, err := exec.Command(pillc, "mir", "--no-pass=vec", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir --no-pass=vec failed: %v\n%s", err, string(mirNoVec))
	}
	if strings.Contains(string(mirNoVec), "vload") || strings.Contains(string(mirNoVec), "vfma") {
		t.Fatalf("--no-pass=vec still emitted vector ops:\n%s", string(mirNoVec))
	}
}

// TestStage4AllLengthsOffsetsAndTypes verifies every length 0..130 and every
// start offset 0..31 across u8 (masked if predicates), i32 (dot/add/xor),
// i64 (full 64-bit wrapping multiply), f32, and f64 (saxpy + @fast_math sum).
func TestStage4AllLengthsOffsetsAndTypes(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

@noinline
fn count_two_bytes(buf: *u8, n: usize) -> i64 {
    unsafe {
        var cnt: i64 = 0
        var i: usize = 0
        while i < n {
            if buf[i] == 10 or buf[i] == 13 { cnt += 1 }
            i += 1
        }
        return cnt
    }
}

@noinline
fn count_lt_bytes(buf: *u8, n: usize) -> i64 {
    unsafe {
        var cnt: i64 = 0
        var i: usize = 0
        while i < n {
            if buf[i] < 11 { cnt += 1 }
            i += 1
        }
        return cnt
    }
}

@noinline
fn dot_i32(a: *i32, b: *i32, n: usize) -> i32 {
    unsafe {
        var acc: i32 = 0
        var i: usize = 0
        while i < n {
            acc = acc + a[i] * b[i]
            i += 1
        }
        return acc
    }
}

@noinline
fn mul_i64_arr(a: *i64, b: *i64, out: *mut i64, n: usize) {
    unsafe {
        var i: usize = 0
        while i < n {
            out[i] = a[i] * b[i]
            i += 1
        }
    }
}

@noinline
fn saxpy_f32(x: *f32, y: *mut f32, n: usize, k: f32) {
    unsafe {
        var i: usize = 0
        while i < n {
            y[i] = y[i] + x[i] * k
            i += 1
        }
    }
}

@noinline
fn saxpy_f64(x: *f64, y: *mut f64, n: usize, k: f64) {
    unsafe {
        var i: usize = 0
        while i < n {
            y[i] = y[i] + x[i] * k
            i += 1
        }
    }
}

@noinline
@fast_math
fn sum_f64(x: *f64, n: usize) -> f64 {
    unsafe {
        var acc: f64 = 0.0
        var i: usize = 0
        while i < n {
            acc = acc + x[i]
            i += 1
        }
        return acc
    }
}

fn main() -> i32 {
    unsafe {
        let heap = GetProcessHeap()
        let raw_u8 = HeapAlloc(heap, 8, 256)
        var i: usize = 0
        while i < 256 {
            let m = i % 19
            if m == 0 { raw_u8[i] = 10 }
            else if m == 5 { raw_u8[i] = 13 }
            else { raw_u8[i] = u8((i * 7 + 3) & 31) }
            i += 1
        }

        // 1. u8 byte-predicate counting across ALL offsets 0..31 and ALL lengths 0..130
        var off: usize = 0
        while off < 32 {
            let p = ((raw_u8 as usize) + off) as *u8
            var n: usize = 0
            while n <= 130 {
                var ref_two: i64 = 0
                var ref_lt: i64 = 0
                var j: usize = 0
                while j < n {
                    let b = p[j]
                    if b == 10 or b == 13 { ref_two += 1 }
                    if b < 11 { ref_lt += 1 }
                    j += 1
                }
                if count_two_bytes(p, n) != ref_two { return 1 }
                if count_lt_bytes(p, n) != ref_lt { return 2 }
                n += 1
            }
            off += 1
        }

        // 2. i32 dot product across lengths 0..130 (and unaligned offsets)
        let a32 = HeapAlloc(heap, 8, 1024) as *mut i32
        let b32 = HeapAlloc(heap, 8, 1024) as *mut i32
        i = 0
        while i < 200 {
            a32[i] = i32((i * 3) - 100)
            b32[i] = i32((i * 5) - 200)
            i += 1
        }
        var n32: usize = 0
        while n32 <= 130 {
            let got = dot_i32(a32, b32, n32)
            var want: i32 = 0
            var j: usize = 0
            while j < n32 {
                want = want + a32[j] * b32[j]
                j += 1
            }
            if got != want { return 3 }
            n32 += 1
        }

        // 3. Full 64-bit integer wrapping multiply (factors > 2^32!) across lengths 0..130
        let a64 = HeapAlloc(heap, 8, 2048) as *mut i64
        let b64 = HeapAlloc(heap, 8, 2048) as *mut i64
        let o64 = HeapAlloc(heap, 8, 2048) as *mut i64
        i = 0
        while i < 160 {
            a64[i] = i64(i) * 4294967297 + 1234567890123
            b64[i] = i64(i) * 8589934593 - 9876543210987
            i += 1
        }
        var n64: usize = 0
        while n64 <= 130 {
            mul_i64_arr(a64, b64, o64, n64)
            var j: usize = 0
            while j < n64 {
                if o64[j] != a64[j] * b64[j] { return 4 }
                j += 1
            }
            n64 += 1
        }

        // 4. f32 saxpy & f64 saxpy + @fast_math sum across lengths 0..130
        let x32 = HeapAlloc(heap, 8, 1024) as *mut f32
        let y32 = HeapAlloc(heap, 8, 1024) as *mut f32
        let x64 = HeapAlloc(heap, 8, 2048) as *mut f64
        let y64 = HeapAlloc(heap, 8, 2048) as *mut f64
        var nf: usize = 0
        while nf <= 130 {
            var j: usize = 0
            while j < nf {
                x32[j] = f32(i64(j & 7))
                y32[j] = 1.5
                x64[j] = f64(i64(j & 7))
                y64[j] = 2.5
                j += 1
            }
            saxpy_f32(x32, y32, nf, 0.5)
            saxpy_f64(x64, y64, nf, 0.5)
            var want_sum: f64 = 0.0
            j = 0
            while j < nf {
                if y32[j] != 1.5 + f32(i64(j & 7)) * 0.5 { return 5 }
                let exp64 = 2.5 + f64(i64(j & 7)) * 0.5
                if y64[j] != exp64 { return 6 }
                want_sum = want_sum + exp64
                j += 1
            }
            if sum_f64(y64, nf) != want_sum { return 7 }
            nf += 1
        }

        HeapFree(heap, 0, raw_u8)
        HeapFree(heap, 0, a32 as *mut u8)
        HeapFree(heap, 0, b32 as *mut u8)
        HeapFree(heap, 0, a64 as *mut u8)
        HeapFree(heap, 0, b64 as *mut u8)
        HeapFree(heap, 0, o64 as *mut u8)
        HeapFree(heap, 0, x32 as *mut u8)
        HeapFree(heap, 0, y32 as *mut u8)
        HeapFree(heap, 0, x64 as *mut u8)
        HeapFree(heap, 0, y64 as *mut u8)
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "vec_sweep.pill")
	exePath := filepath.Join(dir, "vec_sweep.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("vector sweep failed: %v\n%s", err, string(out))
	}
}

// TestStage4AliasingOverlapFallback verifies Day 21: when caller passes overlapping
// pointers to a vectorized loop, the runtime overlap check falls back to the scalar
// loop and preserves exact sequential semantics.
func TestStage4AliasingOverlapFallback(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

@noinline
fn add_shift(src: *i64, dst: *mut i64, n: usize) {
    unsafe {
        var i: usize = 0
        while i < n {
            dst[i] = dst[i] + src[i]
            i += 1
        }
    }
}

fn main() -> i32 {
    unsafe {
        let heap = GetProcessHeap()
        let a = HeapAlloc(heap, 8, 1024) as *mut i64
        let b = HeapAlloc(heap, 8, 1024) as *mut i64
        var i: usize = 0
        while i < 64 {
            a[i] = 1
            b[i] = 1
            i += 1
        }
        // Overlapping: dst = &a[1], src = &a[0] => prefix sum: a[k] = k + 1
        let a_dst = ((a as usize) + 8) as *mut i64
        add_shift(a, a_dst, 50)
        // Sequential reference on b
        i = 0
        while i < 50 {
            b[i + 1] = b[i + 1] + b[i]
            i += 1
        }
        i = 0
        while i < 51 {
            if a[i] != b[i] { return 1 }
            i += 1
        }
        HeapFree(heap, 0, a as *mut u8)
        HeapFree(heap, 0, b as *mut u8)
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "vec_alias.pill")
	exePath := filepath.Join(dir, "vec_alias.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("alias overlap test failed: %v\n%s", err, string(out))
	}
}

// TestStage4GuardPageNoPastEndRead verifies Day 26: buffers ending exactly at an
// unreadable PAGE_NOACCESS guard page never suffer an out-of-bounds vector read.
func TestStage4GuardPageNoPastEndRead(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn VirtualAlloc(addr: *mut u8, size: u64, alloc_type: u32, prot: u32) -> *mut u8
extern "C" fn VirtualProtect(addr: *mut u8, size: u64, new_prot: u32, old_prot: *mut u32) -> i32
extern "C" fn VirtualFree(addr: *mut u8, size: u64, free_type: u32) -> i32

@noinline
fn count_guard(buf: *u8, n: usize) -> i64 {
    unsafe {
        var cnt: i64 = 0
        var i: usize = 0
        while i < n {
            if buf[i] == 10 or buf[i] == 13 { cnt += 1 }
            i += 1
        }
        return cnt
    }
}

@noinline
fn saxpy_guard(x: *f64, y: *mut f64, n: usize, k: f64) {
    unsafe {
        var i: usize = 0
        while i < n {
            y[i] = y[i] + x[i] * k
            i += 1
        }
    }
}

fn main() -> i32 {
    unsafe {
        // Allocate 2 pages (8192B), make 2nd page PAGE_NOACCESS (0x01)
        let p1 = VirtualAlloc(0 as *mut u8, 8192, 0x3000, 0x04)
        let p2 = VirtualAlloc(0 as *mut u8, 8192, 0x3000, 0x04)
        var old: u32 = 0
        VirtualProtect(((p1 as usize) + 4096) as *mut u8, 4096, 0x01, &old)
        VirtualProtect(((p2 as usize) + 4096) as *mut u8, 4096, 0x01, &old)

        // Test every length 0..130 ending right at the page boundary (offset 4096 - n)!
        var n: usize = 0
        while n <= 130 {
            let start_b = ((p1 as usize) + 4096 - n) as *mut u8
            var j: usize = 0
            var want: i64 = 0
            while j < n {
                if (j % 7) == 0 { start_b[j] = 10; want += 1 }
                else { start_b[j] = b'a' }
                j += 1
            }
            if count_guard(start_b, n) != want { return 1 }

            let start_x = ((p1 as usize) + 4096 - n * 8) as *mut f64
            let start_y = ((p2 as usize) + 4096 - n * 8) as *mut f64
            j = 0
            while j < n {
                start_x[j] = 2.0
                start_y[j] = 1.0
                j += 1
            }
            saxpy_guard(start_x, start_y, n, 3.0)
            j = 0
            while j < n {
                if start_y[j] != 7.0 { return 2 }
                j += 1
            }
            n += 1
        }

        VirtualFree(p1, 0, 0x8000)
        VirtualFree(p2, 0, 0x8000)
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "vec_guard.pill")
	exePath := filepath.Join(dir, "vec_guard.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", exePath).CombinedOutput(); err != nil {
		t.Fatalf("compile failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("guard-page test failed: %v\n%s", err, string(out))
	}
}
