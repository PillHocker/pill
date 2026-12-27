package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMIRBackendFullParityAndSelfHost(t *testing.T) {
	s1 := buildCompilerBinary(t)
	entry, err := filepath.Abs(filepath.Join("..", "compiler", "main.pill"))
	if err != nil {
		t.Fatal(err)
	}
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()

	// 1. Self-hosted 3-stage bootstrap THROUGH THE SSA MIR -> x86-64 BACKEND!
	s2 := filepath.Join(dir, "pillc_mir_s2.exe")
	s3 := filepath.Join(dir, "pillc_mir_s3.exe")
	if out, err := exec.Command(s1, "build", "--mir", entry, "-o", s2).CombinedOutput(); err != nil {
		t.Fatalf("S1 build --mir -> S2_mir failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(s2, "build", "--mir", entry, "-o", s3).CombinedOutput(); err != nil {
		t.Fatalf("S2_mir build --mir -> S3_mir failed: %v\n%s", err, string(out))
	}
	h2 := sha256File(t, s2)
	h3 := sha256File(t, s3)
	if h2 != h3 {
		t.Fatalf("MIR 3-stage bootstrap mismatch!\nS2_mir: %s\nS3_mir: %s", h2, h3)
	}
	t.Logf("MIR 3-stage bootstrap verified bit-for-bit! SHA256=%s", h2)
	target := s3

	// 2. Compile & run examples/file_io.pill via MIR
	ioExe := filepath.Join(dir, "file_io_mir.exe")
	if out, err := exec.Command(target, "build", "--mir", filepath.Join(repoRoot, "examples", "file_io.pill"), "-o", ioExe).CombinedOutput(); err != nil {
		t.Fatalf("build --mir file_io.pill failed: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, "input.txt"), []byte("10 -5 42 100 25\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ioCmd := exec.Command(ioExe)
	ioCmd.Dir = dir
	if out, err := ioCmd.CombinedOutput(); err != nil {
		t.Errorf("file_io_mir.exe failed: %v\n%s", err, string(out))
	} else if got, err := os.ReadFile(filepath.Join(dir, "output.txt")); err != nil || strings.TrimSpace(string(got)) != "count=5\nsum=172" {
		t.Errorf("unexpected file_io_mir output: err=%v got=%q", err, string(got))
	} else {
		t.Log("file_io_mir PASS")
	}

	// 3. Compile & run examples/arena_graph_stdlib.pill (Arena + Handle + AVX2 FMA3) via MIR
	agExe := filepath.Join(dir, "ag_mir.exe")
	agBuild := exec.Command(target, "build", "--mir", filepath.Join(repoRoot, "examples", "arena_graph_stdlib.pill"), "-o", agExe)
	agBuild.Dir = repoRoot
	if out, err := agBuild.CombinedOutput(); err != nil {
		t.Errorf("build --mir arena_graph_stdlib.pill failed: %v\n%s", err, string(out))
	} else if err := exec.Command(agExe).Run(); err != nil {
		if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 217 {
			t.Errorf("expected ag_mir exit 217, got %v", err)
		} else {
			t.Log("arena_graph_stdlib_mir PASS")
		}
	} else {
		t.Errorf("expected ag_mir exit 217, got 0")
	}

	// 4. All 4 benchmarks compiled with MIR must produce exact checksums!
	benches := []struct {
		name string
		want int
	}{
		{"http_parse", 195},
		{"arena_graph", 157},
		{"mat_loop", 162},
		{"simd_dot", 149},
	}
	for _, b := range benches {
		src := filepath.Join(repoRoot, "benchmarks", b.name+".pill")
		exe := filepath.Join(dir, b.name+"_mir.exe")
		if out, err := exec.Command(target, "build", "--mir", src, "-o", exe).CombinedOutput(); err != nil {
			t.Errorf("build --mir %s failed: %v\n%s", b.name, err, string(out))
			continue
		}
		err := exec.Command(exe).Run()
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != b.want {
			t.Errorf("benchmark %s (MIR): expected exit %d, got %v", b.name, b.want, err)
		} else {
			t.Logf("benchmark %s_mir PASS (%d)", b.name, b.want)
		}
	}

	// 5. f32/f64 + Pill-1 features (`?`, generics, effects/with, comptime, subscript/yield)
	cases := []struct {
		name string
		src  string
	}{
		{
			"f32_f64",
			`fn main() -> i32 {
	let a: f32 = 1.5
	let b: f32 = 2.5
	var s: i32 = 0
	if a < b { s += 1 }
	if b > a { s += 2 }
	if a <= 1.5 { s += 4 }
	if a != b { s += 8 }
	if a == 1.5 { s += 16 }
	let x: f64 = 10.5
	let y: f64 = 2.5
	let z: f64 = (x + y) * 2.0 - 1.0
	let w: f64 = z / 0.5
	if w > 49.5 and w == 50.0 { s += 32 }
	let neg: f64 = -y
	if neg < 0.0 { s += 64 }
	if f32(w) == 50.0 { s += i32(f64(a) + f64(b)) }
	if s == 131 { return 0 }
	return s
}`,
		},
		{
			"try_generics_effects_subscript",
			`extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
extern "C" fn HeapFree(hHeap: i64, dwFlags: u32, lpMem: *mut u8) -> i32

struct Pair { a: i64, b: i64 }
enum ParseErr { Empty, BadByte(pos: usize, code: u8) }
effect Math {
	fn combine(a: i64, b: i64) -> i64
	fn scale(x: i64) -> i64
}
fn add_op(a: i64, b: i64) -> i64 { return a + b }
fn mul_op(a: i64, b: i64) -> i64 { return a * b }
fn dbl(x: i64) -> i64 { return x * 2 }
fn tri(x: i64) -> i64 { return x * 3 }
fn compute(a: i64, b: i64) -> i64 / Math { return Math.scale(Math.combine(a, b)) }

fn parse_digit(b: u8) -> Result[u16, ParseErr] {
	if b < b'0' or b > b'9' { return Err(BadByte(code: b, pos: 3)) }
	return Ok(u16(b - b'0'))
}
fn sum_two(a: u8, b: u8) -> Result[i64, ParseErr] {
	let da = parse_digit(a)?
	let db = parse_digit(b)?
	return Ok(i64(da) * 10 + i64(db))
}
fn identity[T](x: T) -> T { return x }
subscript vec_at(v: inout Vec[i64], idx: usize) -> inout i64 { yield inout v.ptr[idx] }

fn main() -> i32 {
    unsafe {
    	var score: i64 = 0
    	match sum_two(b'4', b'2') { Ok(v) => { if v == 42 { score += 1 } }, Err(_) => { return 1 } }
    	match sum_two(b'4', b'X') {
    		Ok(_) => { return 2 },
    		Err(e) => { match e { BadByte(pos, code) => { if pos == 3 and code == b'X' { score += 2 } }, Empty => { return 3 } } },
    	}
    	with Math(add_op, dbl) {
    		if compute(3, 4) == 14 { score += 4 }
    		with Math(mul_op, tri) {
    			if compute(3, 4) == 36 { score += 8 }
    		}
    		if compute(5, 6) == 22 { score += 16 }
    	}
    	if identity[i64](77) == 77 { score += 32 }
    	let ip = identity[Pair](Pair { a: 3, b: 4 })
    	if ip.a * ip.b == 12 { score += 64 }
    	let buf = HeapAlloc(GetProcessHeap(), 8, 64) as *mut i64
    	var v = Vec[i64] { ptr: buf, len: 2, cap: 8 }
    	vec_at(inout v, 0) = 123
    	if vec_at(inout v, 0) == 123 { score += 128 }
    	HeapFree(GetProcessHeap(), 0, buf as *mut u8)
    	if score == 255 { return 0 }
    	return i32(score)
    }
}`,
		},
	}
	for _, tc := range cases {
		src := filepath.Join(dir, tc.name+".pill")
		exe := filepath.Join(dir, tc.name+".exe")
		if err := os.WriteFile(src, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		if out, err := exec.Command(target, "build", "--mir", src, "-o", exe).CombinedOutput(); err != nil {
			t.Errorf("build --mir %s failed: %v\n%s", tc.name, err, string(out))
		} else if err := exec.Command(exe).Run(); err != nil {
			t.Errorf("MIR binary %s failed: %v", tc.name, err)
		} else {
			t.Logf("%s PASS", tc.name)
		}
	}
}
