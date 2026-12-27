package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func sha256File(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func TestCompilerNativeBackendFeatures(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `
extern "C" fn GetStdHandle(nStdHandle: i32) -> i64
extern "C" fn WriteFile(hFile: i64, lpBuffer: *u8, nNumberOfBytesToWrite: u32, lpNumberOfBytesWritten: *mut u32, lpOverlapped: *mut u8) -> i32

struct Pair { x: i64, y: i64 }

enum Val {
	Empty,
	Num(n: i64),
	Two(a: i64, b: u8),
}

fn swap_add(p: inout Pair, dx: i64) {
	let old = p.x
	p.x = p.y + dx
	p.y = old
}

fn sum7(a: i64, b: i64, c: i64, d: i64, e: i64, f: i64, g: i64) -> i64 {
	return a + b + c + d + e + f + g
}

fn eval_val(v: Val) -> i64 {
	match v {
		Empty => 0,
		Num(n) => n * 2,
		Two(a, b) => a + i64(b),
	}
}

fn write_out(s: [u8]) {
    unsafe {
    	let h = GetStdHandle(-11)
    	var written: u32 = 0
    	WriteFile(h, s.ptr, u32(s.len), &written, 0 as *mut u8)
    }
}

fn main() -> i32 {
	let msg = "pill native x64 ok!\n"
	write_out(msg)
	var p = Pair { x: 3, y: 7 }
	swap_add(inout p, 2) // x=9, y=3 => 12
	let v1 = eval_val(Empty)              // 0
	let v2 = eval_val(Num(5))             // 10
	let v3 = eval_val(Val.Two(1, b'A'))   // 66
	let s7 = sum7(1, 2, 3, 4, 5, 6, 7)    // 28
	var loop_sum: i64 = 0
	for i in 0..5 {
		if i == 2 { continue }
		loop_sum += i64(i)                // 0+1+3+4 = 8
	}
	var sc: i64 = 0
	if false and (loop_sum == 8) { sc = 99 }
	if true or (loop_sum == 0) { sc += 1 }
	// 12 + 0 + 10 + 66 + 28 + 8 + 1 = 125
	return i32(p.x + p.y + v1 + v2 + v3 + s7 + loop_sum + sc)
}
`
	srcPath := filepath.Join(dir, "prog.pill")
	outExe := filepath.Join(dir, "prog.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", srcPath, "-o", outExe).CombinedOutput(); err != nil {
		t.Fatalf("pillc build failed: %v\n%s", err, string(out))
	}
	cmd := exec.Command(outExe)
	out, err := cmd.Output()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 125 {
		t.Fatalf("expected exit 125, got err=%v stdout=%q", err, string(out))
	}
	if string(out) != "pill native x64 ok!\n" {
		t.Fatalf("unexpected stdout: %q", string(out))
	}
}

func TestCompilerSelfHosted3StageBootstrap(t *testing.T) {
	s1 := buildCompilerBinary(t)
	entry, err := filepath.Abs(filepath.Join("..", "compiler", "main.pill"))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	s2 := filepath.Join(dir, "pillc_s2.exe")
	s3 := filepath.Join(dir, "pillc_s3.exe")

	// S1 (built by Go bootstrap) compiles compiler/main.pill -> S2
	if out, err := exec.Command(s1, "build", entry, "-o", s2).CombinedOutput(); err != nil {
		t.Fatalf("S1 -> S2 failed: %v\n%s", err, string(out))
	}
	// S2 (100% Pill binary) compiles compiler/main.pill -> S3
	if out, err := exec.Command(s2, "build", entry, "-o", s3).CombinedOutput(); err != nil {
		t.Fatalf("S2 -> S3 failed: %v\n%s", err, string(out))
	}

	h2 := sha256File(t, s2)
	h3 := sha256File(t, s3)
	if h2 != h3 {
		t.Fatalf("bootstrap reproducibility mismatch!\nS2: %s\nS3: %s", h2, h3)
	}
	t.Logf("3-stage bootstrap verified bit-for-bit! SHA256=%s", h2)

	// Verify S3 runs self-check, self-MIR, and phase2-demo cleanly
	if out, err := exec.Command(s3, "stats", entry).CombinedOutput(); err != nil || !strings.Contains(string(out), "errors: 0") {
		t.Fatalf("S3 stats failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(s3, "mir-stats", entry).CombinedOutput(); err != nil || !strings.Contains(string(out), "mir_verify_errors: 0") {
		t.Fatalf("S3 mir-stats failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(s3, "phase2-demo").CombinedOutput(); err != nil || !strings.Contains(string(out), "mir_verify_errors: 0") {
		t.Fatalf("S3 phase2-demo failed: %v\n%s", err, string(out))
	}

	// Verify S3 compiles examples/file_io.pill and runs it accurately
	ioSrc, err := filepath.Abs(filepath.Join("..", "examples", "file_io.pill"))
	if err != nil {
		t.Fatal(err)
	}
	ioExe := filepath.Join(dir, "file_io.exe")
	if out, err := exec.Command(s3, "build", ioSrc, "-o", ioExe).CombinedOutput(); err != nil {
		t.Fatalf("S3 build file_io.pill failed: %v\n%s", err, string(out))
	}
	if err := os.WriteFile(filepath.Join(dir, "input.txt"), []byte("10 -5 42 100 25\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ioCmd := exec.Command(ioExe)
	ioCmd.Dir = dir
	if out, err := ioCmd.CombinedOutput(); err != nil {
		t.Fatalf("S3-built file_io.exe failed: %v\n%s", err, string(out))
	}
	got, err := os.ReadFile(filepath.Join(dir, "output.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(got)) != "count=5\nsum=172" {
		t.Fatalf("unexpected file_io output: %q", string(got))
	}

	// Verify S3 emits valid 256-bit AVX2 VEX3 machine code and executes accurately on CPU
	avxSrc := `
extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
extern "C" fn HeapFree(hHeap: i64, dwFlags: u32, lpMem: *mut u8) -> i32

fn main() -> i32 {
    unsafe {
    	let heap = GetProcessHeap()
    	let a = HeapAlloc(heap, 0, 32) as *mut i32
    	let b = HeapAlloc(heap, 0, 32) as *mut i32
    	var i: usize = 0
    	while i < 8 {
    		a[i] = i32(i + 1)      // 1..8
    		b[i] = 2               // all 2
    		i += 1
    	}
    	avx2_zero(0)
    	avx2_load_i32x8(a, 1)
    	avx2_load_i32x8(b, 2)
    	avx2_mul_i32x8(1, 1, 2)    // 2,4,6,8,10,12,14,16
    	avx2_add_i32x8(0, 0, 1)
    	avx2_splat_i32x8(1, 3)     // all 1
    	avx2_add_i32x8(0, 0, 3)    // 3,5,7,9,11,13,15,17 => sum = 80
    	let res = avx2_hsum_i32x8(0)
    	avx2_zeroupper()
    	HeapFree(heap, 0, a as *mut u8)
    	HeapFree(heap, 0, b as *mut u8)
    	return i32(res)
    }
}
`
	avxPath := filepath.Join(dir, "avx2_test.pill")
	avxExe := filepath.Join(dir, "avx2_test.exe")
	if err := os.WriteFile(avxPath, []byte(avxSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s3, "build", avxPath, "-o", avxExe).CombinedOutput(); err != nil {
		t.Fatalf("S3 build avx2_test.pill failed: %v\n%s", err, string(out))
	}
	avxErr := exec.Command(avxExe).Run()
	if ee, ok := avxErr.(*exec.ExitError); !ok || ee.ExitCode() != 80 {
		t.Fatalf("expected AVX2 exit 80, got %v", avxErr)
	}

	// Verify S3 resolves `import std.*`, compiles examples/arena_graph_stdlib.pill (Arena + generational Handle + AVX2 FMA3), and runs accurately
	repoRoot, err := filepath.Abs("..")
	if err != nil {
		t.Fatal(err)
	}
	agSrc := filepath.Join(repoRoot, "examples", "arena_graph_stdlib.pill")
	agExe := filepath.Join(dir, "arena_graph_stdlib.exe")
	agBuild := exec.Command(s3, "build", agSrc, "-o", agExe)
	agBuild.Dir = repoRoot
	if out, err := agBuild.CombinedOutput(); err != nil {
		t.Fatalf("S3 build arena_graph_stdlib.pill failed: %v\n%s", err, string(out))
	}
	agErr := exec.Command(agExe).Run()
	if ee, ok := agErr.(*exec.ExitError); !ok || ee.ExitCode() != 217 {
		t.Fatalf("expected arena_graph_stdlib exit 217, got %v", agErr)
	}

	// Verify S3 compiles first-class f32 literals + VEX/SSE scalar arithmetic + int<->f32 casts
	f32Src := `
fn main() -> i32 {
	let a: f32 = 1.5
	let b: f32 = 2.5
	let c: f32 = (a + b) * 3.0 - 0.5   // 11.5
	let d: f32 = c / 0.5               // 23.0
	let e: f32 = d + f32(2)            // 25.0
	let f: f32 = -e + 30.0             // 5.0
	return i32(d + f)                  // 28
}
`
	f32Path := filepath.Join(dir, "f32_test.pill")
	f32Exe := filepath.Join(dir, "f32_test.exe")
	if err := os.WriteFile(f32Path, []byte(f32Src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s3, "build", f32Path, "-o", f32Exe).CombinedOutput(); err != nil {
		t.Fatalf("S3 build f32_test.pill failed: %v\n%s", err, string(out))
	}
	f32Err := exec.Command(f32Exe).Run()
	if ee, ok := f32Err.(*exec.ExitError); !ok || ee.ExitCode() != 28 {
		t.Fatalf("expected f32 exit 28, got %v", f32Err)
	}

	// Verify `pillc check --json` emits valid JSON array for clean & error files
	if out, err := exec.Command(s3, "check", "--json", f32Path).CombinedOutput(); err != nil || strings.TrimSpace(string(out)) != "[]" {
		t.Fatalf("check --json clean failed: err=%v out=%q", err, string(out))
	}
	badPath := filepath.Join(dir, "bad.pill")
	if err := os.WriteFile(badPath, []byte("fn main() { let x = unknown_var }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	badOut, badErr := exec.Command(s3, "check", "--json", badPath).CombinedOutput()
	if badErr == nil {
		t.Fatalf("expected check --json error on invalid file, got exit 0")
	}
	badStr := strings.TrimSpace(string(badOut))
	if !strings.HasPrefix(badStr, "[{") || !strings.Contains(badStr, `"severity":"error"`) || !strings.HasSuffix(badStr, "}]") {
		t.Fatalf("unexpected check --json output: %q", badStr)
	}

	// Verify `pillc fmt` normalizes tabs, CRLF, trailing spaces, and extra blank lines
	fmtPath := filepath.Join(dir, "dirty.pill")
	dirty := "fn main() {   \r\n\tlet x = 1  \r\n\r\n\r\n\treturn x\r\n}"
	if err := os.WriteFile(fmtPath, []byte(dirty), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s3, "fmt", fmtPath).CombinedOutput(); err != nil {
		t.Fatalf("pillc fmt failed: %v\n%s", err, string(out))
	}
	fmtGot, err := os.ReadFile(fmtPath)
	if err != nil {
		t.Fatal(err)
	}
	fmtWant := "fn main() {\n    let x = 1\n\n    return x\n}\n"
	if string(fmtGot) != fmtWant {
		t.Fatalf("pillc fmt mismatch:\ngot:  %q\nwant: %q", string(fmtGot), fmtWant)
	}

	// Verify f32 comparisons (vucomiss), f64 double-precision (VEX/SSE2 sd ops + vucomisd), and native `pillc test`
	f64Src := `
fn main() -> i32 {
	let a: f32 = 1.5
	let b: f32 = 2.5
	var score: i32 = 0
	if a < b { score += 1 }
	if b > a { score += 2 }
	if a <= 1.5 { score += 4 }
	if a != b { score += 8 }
	if a == 1.5 { score += 16 }

	let x: f64 = 10.5
	let y: f64 = 2.5
	let z: f64 = (x + y) * 2.0 - 1.0  // 25.0
	let w: f64 = z / 0.5              // 50.0
	if w > 49.5 and w == 50.0 { score += 32 }
	let neg: f64 = -y                 // -2.5
	if neg < 0.0 { score += 64 }
	let conv: i32 = i32(f64(a) + f64(b)) // 4
	let back: f32 = f32(w)
	if back == 50.0 { score += conv }
	// 1+2+4+8+16+32+64+4 = 131; expect 0 for pillc test PASS!
	if score == 131 { return 0 }
	return score
}
`
	f64Path := filepath.Join(dir, "f64_test.pill")
	if err := os.WriteFile(f64Path, []byte(f64Src), 0644); err != nil {
		t.Fatal(err)
	}
	testCmd := exec.Command(s3, "test", f64Path)
	testCmd.Dir = dir
	if out, err := testCmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("pillc test f64_test.pill failed: err=%v out=%q", err, string(out))
	}
	failCmd := exec.Command(s3, "test", f32Path) // exits 28 => FAIL
	failCmd.Dir = dir
	if out, err := failCmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "FAIL") {
		t.Fatalf("expected pillc test FAIL on exit 28: err=%v out=%q", err, string(out))
	}

	// Verify built-in generics (Vec[T], Option[T], Result[T, E]), contextual Ok/Err/Some/None,
	// `?` error propagation (scalar + aggregate + nested), and `/ Alloc` + `/ no_alloc` effects!
	pill1Src := `
extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
extern "C" fn HeapFree(hHeap: i64, dwFlags: u32, lpMem: *mut u8) -> i32

struct Pair { a: i64, b: i64 }

enum ParseErr {
	Empty,
	BadByte(pos: usize, code: u8),
}

struct Holder {
	items: Vec[i64],
}

fn pure_double(x: i64) -> i64 / no_alloc {
	return x * 2
}

fn alloc_buf(n: usize) -> *mut u8 / Alloc {
    unsafe {
    	return HeapAlloc(GetProcessHeap(), 8, u64(n))
    }
}

fn parse_digit(b: u8) -> Result[u16, ParseErr] / no_alloc {
	if b < b'0' or b > b'9' {
		return Err(BadByte(3, b))
	}
	return Ok(u16(b - b'0'))
}

fn sum_two_digits(a: u8, b: u8) -> Result[i64, ParseErr] / no_alloc {
	let da = parse_digit(a)?
	let db = parse_digit(b)?
	return Ok(i64(da) * 10 + i64(db))
}

fn make_pair_res(x: i64, fail: bool) -> Result[Pair, i32] / no_alloc {
	if fail {
		return Err(77)
	}
	return Ok(Pair { a: x, b: x + 5 })
}

fn add_pair_res(x: i64, fail: bool) -> Result[i64, i32] / no_alloc {
	let p = make_pair_res(x, fail)?
	return Ok(p.a + p.b)
}

fn find_pos(x: i64) -> Option[i64] / no_alloc {
	if x > 0 { return Some(x) }
	return None
}

fn find_small(x: i64) -> Option[u16] / no_alloc {
	if x > 0 and x < 100 { return Some(u16(x)) }
	return None
}

fn try_opt(a: i64, b: i64) -> Option[i64] / no_alloc {
	let x = find_pos(a)?
	let y = find_pos(b)?
	return Some(x + y)
}

fn main() -> i32 / Alloc + Fs {
    unsafe {
    	var score: i64 = 0

    	// 1. Result ? ok & err paths (scalar + nested)
    	match sum_two_digits(b'4', b'2') {
    		Ok(v) => { if v == 42 { score += 1 } },
    		Err(_) => { return 101 },
    	}
    	match sum_two_digits(b'4', b'X') {
    		Ok(_) => { return 102 },
    		Err(e) => {
    			match e {
    				BadByte(pos, code) => { if pos == 3 and code == b'X' { score += 2 } },
    				Empty => { return 103 },
    			}
    		},
    	}

    	// 2. Result ? with aggregate Ok payload
    	match add_pair_res(10, false) {
    		Ok(v) => { if v == 25 { score += 4 } },
    		Err(_) => { return 104 },
    	}
    	match add_pair_res(10, true) {
    		Ok(_) => { return 105 },
    		Err(code) => { if code == 77 { score += 8 } },
    	}

    	// 3. Multiple distinct Option[T] instantiations + ? propagation
    	match try_opt(10, 20) {
    		Some(v) => { if v == 30 { score += 16 } },
    		None => { return 106 },
    	}
    	match try_opt(10, -5) {
    		Some(_) => { return 107 },
    		None => { score += 32 },
    	}
    	match find_small(7) {
    		Some(s) => { if i64(s) == 7 { score += 64 } },
    		None => { return 108 },
    	}

    	// 4. Vec[T] embedded in user struct + / Alloc helper + / no_alloc pure fn
    	let buf = alloc_buf(64) as *mut i64
    	buf[0] = pure_double(21)
    	var h = Holder { items: Vec[i64] { ptr: buf, len: 1, cap: 8 } }
    	if h.items.ptr[0] == 42 and h.items.len == 1 {
    		score += 128
    	}
    	HeapFree(GetProcessHeap(), 0, buf as *mut u8)

    	// 1+2+4+8+16+32+64+128 = 255
    	if score == 255 { return 0 }
    	return i32(score)
    }
}
`
	pill1Path := filepath.Join(dir, "pill1_features.pill")
	if err := os.WriteFile(pill1Path, []byte(pill1Src), 0644); err != nil {
		t.Fatal(err)
	}
	p1Cmd := exec.Command(s3, "test", pill1Path)
	p1Cmd.Dir = dir
	if out, err := p1Cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("pillc test pill1_features.pill failed: err=%v out=%q", err, string(out))
	}

	// Verify static `/ no_alloc` catches direct, transitive, and declared-Alloc violations
	noAllocCases := []struct {
		name string
		src  string
	}{
		{
			"direct_heap_alloc",
			`extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
fn bad() -> *mut u8 / no_alloc { unsafe { return HeapAlloc(GetProcessHeap(), 0, 16) } }
fn main() -> i32 { return 0 }`,
		},
		{
			"transitive_heap_alloc",
			`extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
fn helper() -> *mut u8 { unsafe { return HeapAlloc(GetProcessHeap(), 0, 16) } }
fn mid() -> *mut u8 { return helper() }
fn bad() -> *mut u8 / no_alloc { return mid() }
fn main() -> i32 { return 0 }`,
		},
		{
			"declared_alloc_effect",
			`fn alloc_fn() / Alloc {}
fn bad() / no_alloc { alloc_fn() }
fn main() -> i32 { return 0 }`,
		},
	}
	for _, tc := range noAllocCases {
		p := filepath.Join(dir, tc.name+".pill")
		if err := os.WriteFile(p, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command(s3, "check", p).CombinedOutput()
		if err == nil || !strings.Contains(string(out), "no_alloc") {
			t.Fatalf("expected / no_alloc error for %s, got err=%v out=%q", tc.name, err, string(out))
		}
	}

	// Verify Step 1: real comptime { ... } evaluation via bytecode VM + @size_of / @align_of
	comptimeSrc := `
struct Big { a: i64, b: u8, c: i32 }

fn main() -> i32 / no_alloc {
	let sum = comptime {
		var acc: i64 = 0
		var i: i64 = 1
		while i <= 10 {
			acc += i
			i += 1
		}
		acc
	}
	let bit_val = comptime (((1 << 5) | 3) ^ 1) // (32 | 3) ^ 1 = 34
	let flag = comptime { if (10 >= 5) and (3 != 4) { true } else { false } }
	let sz_vec = @size_of(Vec[i64])       // 24
	let al_big = @align_of(Big)           // 8
	let sz_res = comptime @size_of(Result[u16, i32]) // 16
	let sz_big = @size_of(Big)            // 16 (8 + 1 + pad3 + 4)

	var score: i64 = 0
	if sum == 55 { score += 1 }
	if bit_val == 34 { score += 2 }
	if flag { score += 4 }
	if sz_vec == 24 { score += 8 }
	if al_big == 8 { score += 16 }
	if sz_res == 16 { score += 32 }
	if sz_big == 16 { score += 64 }
	if score == 127 { return 0 }
	return i32(score)
}
`
	ctPath := filepath.Join(dir, "comptime_test.pill")
	if err := os.WriteFile(ctPath, []byte(comptimeSrc), 0644); err != nil {
		t.Fatal(err)
	}
	ctCmd := exec.Command(s3, "test", ctPath)
	ctCmd.Dir = dir
	if out, err := ctCmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("pillc test comptime_test.pill failed: err=%v out=%q", err, string(out))
	}
	// Div-by-zero inside comptime must fail at compile time
	ctErrPath := filepath.Join(dir, "comptime_err.pill")
	if err := os.WriteFile(ctErrPath, []byte("fn main() -> i32 { return i32(comptime (10 / 0)) }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s3, "check", ctErrPath).CombinedOutput(); err == nil || !strings.Contains(string(out), "comptime") {
		t.Fatalf("expected comptime div-by-zero error, got err=%v out=%q", err, string(out))
	}

	// Verify Step 2: named/reordered enum variant args + `effect` declarations & nested `with` evidence-passing dispatch
	effSrc := `
enum ParseErr {
	Empty,
	BadByte(pos: usize, code: u8),
}

effect Math {
	fn combine(a: i64, b: i64) -> i64
	fn scale(x: i64) -> i64
}

fn add_op(a: i64, b: i64) -> i64 { return a + b }
fn mul_op(a: i64, b: i64) -> i64 { return a * b }
fn dbl(x: i64) -> i64 { return x * 2 }
fn tri(x: i64) -> i64 { return x * 3 }

fn compute(a: i64, b: i64) -> i64 / Math {
	let c = Math.combine(a, b)
	return Math.scale(c)
}

fn main() -> i32 {
	var score: i64 = 0

	// 1. Named & reordered enum variant constructor arguments
	let e1 = BadByte(code: b'Z', pos: 7)
	match e1 {
		BadByte(pos, code) => { if pos == 7 and code == b'Z' { score += 1 } },
		Empty => { return 1 },
	}
	let e2 = ParseErr.BadByte(pos: 9, code: b'K')
	match e2 {
		BadByte(pos, code) => { if pos == 9 and code == b'K' { score += 2 } },
		Empty => { return 2 },
	}

	// 2. Algebraic effect handlers via stack-allocated evidence vtables (nested shadowing + restore!)
	with Math(add_op, dbl) {
		let r1 = compute(3, 4) // (3 + 4) * 2 = 14
		if r1 == 14 { score += 4 }

		with Math(mul_op, tri) {
			let r2 = compute(3, 4) // (3 * 4) * 3 = 36
			if r2 == 36 { score += 8 }
		}

		// Outer handler MUST be restored after inner 'with' block exits!
		let r3 = compute(5, 6) // (5 + 6) * 2 = 22
		if r3 == 22 { score += 16 }
	}

	if score == 31 { return 0 }
	return i32(score)
}
`
	effPath := filepath.Join(dir, "effects_named_test.pill")
	if err := os.WriteFile(effPath, []byte(effSrc), 0644); err != nil {
		t.Fatal(err)
	}
	effCmd := exec.Command(s3, "test", effPath)
	effCmd.Dir = dir
	if out, err := effCmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("pillc test effects_named_test.pill failed: err=%v out=%q", err, string(out))
	}

	// Verify Step 3: user-defined generic struct/enum/fn + subscript/yield scoped projections (lvalue + rvalue!)
	genSrc := `
extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
extern "C" fn HeapFree(hHeap: i64, dwFlags: u32, lpMem: *mut u8) -> i32

struct Pair { a: i64, b: i64 }

struct Box[T] {
	val: T,
}

enum Either[L, R] {
	Left(l: L),
	Right(r: R),
}

fn identity[T](x: T) -> T {
	let tmp: T = x
	return tmp
}

fn wrap_box[T](v: T) -> Box[T] {
	return Box[T] { val: v }
}

subscript vec_at(v: inout Vec[i64], idx: usize) -> inout i64 {
	yield inout v.ptr[idx]
}

fn main() -> i32 {
    unsafe {
    	var score: i64 = 0

    	// 1. User-defined generic struct with scalar & aggregate type args
    	let bi = Box[i64] { val: 42 }
    	if bi.val == 42 { score += 1 }
    	let bp = wrap_box[Pair](Pair { a: 10, b: 15 })
    	if bp.val.a + bp.val.b == 25 { score += 2 }

    	// 2. User-defined generic enum
    	let e1: Either[i64, bool] = Left(l: 99)
    	match e1 {
    		Left(x) => { if x == 99 { score += 4 } },
    		Right(_) => { return 1 },
    	}
    	let e2: Either[i64, bool] = Right(r: true)
    	match e2 {
    		Left(_) => { return 2 },
    		Right(ok) => { if ok { score += 8 } },
    	}

    	// 3. User-defined generic function monomorphization (scalar + aggregate)
    	if identity[i64](77) == 77 { score += 16 }
    	let ip = identity[Pair](Pair { a: 3, b: 4 })
    	if ip.a * ip.b == 12 { score += 32 }

    	// 4. subscript / yield zero-overhead inline projection (both lvalue mutation & rvalue read!)
    	let buf = HeapAlloc(GetProcessHeap(), 8, 64) as *mut i64
    	var v = Vec[i64] { ptr: buf, len: 4, cap: 8 }
    	vec_at(inout v, 0) = 123
    	vec_at(inout v, 1) = 456
    	if vec_at(inout v, 0) == 123 and vec_at(inout v, 1) == 456 {
    		score += 64
    	}
    	HeapFree(GetProcessHeap(), 0, buf as *mut u8)

    	if score == 127 { return 0 }
    	return i32(score)
    }
}
`
	genPath := filepath.Join(dir, "generics_subscript_test.pill")
	if err := os.WriteFile(genPath, []byte(genSrc), 0644); err != nil {
		t.Fatal(err)
	}
	genCmd := exec.Command(s3, "test", genPath)
	genCmd.Dir = dir
	if out, err := genCmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "PASS") {
		t.Fatalf("pillc test generics_subscript_test.pill failed: err=%v out=%q", err, string(out))
	}

	// Verify Step 4: SSA MIR -> native x86-64 PE32+ backend (`pillc build --mir`)
	mirSrc := `
struct Point { x: i64, y: i64 }

fn bump_y(p: inout Point, dy: i64) {
	p.y += dy
}

fn fib(n: i64) -> i64 {
	if n <= 1 { return n }
	return fib(n - 1) + fib(n - 2)
}

fn main() -> i32 {
	// Constant folding + DCE exercise
	let dead_x = 123 + 456
	let folded = (2 + 3 * 4) // 14

	// Loops + recursion
	var loop_sum: i64 = 0
	for i in 0..6 {
		if i == 2 { continue }
		loop_sum += i64(i) // 0+1+3+4+5 = 13
	}
	let f8 = fib(8) // 21

	// Structs at real byte offsets + inout mutation
	var p = Point { x: 10, y: 20 }
	bump_y(inout p, 5) // y = 25

	// 14 + 13 + 21 + 10 + 25 = 83
	return i32(folded + loop_sum + f8 + p.x + p.y)
}
`
	mirPath := filepath.Join(dir, "mir_backend_test.pill")
	mirExe := filepath.Join(dir, "mir_backend_test.exe")
	if err := os.WriteFile(mirPath, []byte(mirSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(s3, "build", "--mir", mirPath, "-o", mirExe).CombinedOutput(); err != nil {
		t.Fatalf("S3 build --mir mir_backend_test.pill failed: %v\n%s", err, string(out))
	}
	mirErr := exec.Command(mirExe).Run()
	if ee, ok := mirErr.(*exec.ExitError); !ok || ee.ExitCode() != 83 {
		t.Fatalf("expected MIR backend exit 83, got %v", mirErr)
	}

	// Also compile benchmarks/mat_loop.pill through SSA MIR -> x86-64 and verify checksum 162!
	matSrc := filepath.Join(repoRoot, "benchmarks", "mat_loop.pill")
	matExe := filepath.Join(dir, "mat_loop_mir.exe")
	if out, err := exec.Command(s3, "build", "--mir", matSrc, "-o", matExe).CombinedOutput(); err != nil {
		t.Fatalf("S3 build --mir mat_loop.pill failed: %v\n%s", err, string(out))
	}
	matErr := exec.Command(matExe).Run()
	if ee, ok := matErr.(*exec.ExitError); !ok || ee.ExitCode() != 162 {
		t.Fatalf("expected MIR backend mat_loop checksum 162, got %v", matErr)
	}
}
