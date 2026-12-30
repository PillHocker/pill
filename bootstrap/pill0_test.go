package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func buildAndRun(t *testing.T, src string, args ...string) (exitCode int, stdout string) {
	t.Helper()
	dir := t.TempDir()
	srcPath := filepath.Join(dir, "test.pill")
	exePath := filepath.Join(dir, "test.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if err := compileFile(srcPath, exePath); err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	cmd := exec.Command(exePath, args...)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok {
			return ee.ExitCode(), string(out)
		}
		t.Fatalf("exec failed: %v", err)
	}
	return 0, string(out)
}

func TestArithmeticAndExitCode(t *testing.T) {
	src := `
fn main() -> i32 {
	let a = 10
	let b = 6
	var c = (a + b) * 3 - (a / 2)
	c += 1
	c -= 2
	return i32(c)
}
`
	code, _ := buildAndRun(t, src)
	// (16 * 3) - 5 + 1 - 2 = 48 - 5 - 1 = 42
	if code != 42 {
		t.Fatalf("expected exit 42, got %d", code)
	}
}

func TestRecursionAndControlFlow(t *testing.T) {
	src := `
fn fib(n: i64) -> i64 {
	if n <= 1 {
		return n
	}
	return fib(n - 1) + fib(n - 2)
}

fn main() -> i32 {
	var sum: i64 = 0
	for i in 0..8 {
		if i == 2 {
			continue
		}
		sum += fib(i64(i))
	}
	// fib(0..8) = 0+1+1+2+3+5+8+13 = 33; minus fib(2)=1 => 32
	return i32(sum)
}
`
	code, _ := buildAndRun(t, src)
	if code != 32 {
		t.Fatalf("expected exit 32, got %d", code)
	}
}

func TestStructsAndInout(t *testing.T) {
	src := `
struct Point {
	x: i64,
	y: i64,
}

fn move_point(p: inout Point, dx: i64, dy: i64) {
	p.x += dx
	p.y += dy
}

fn make_point(x: i64, y: i64) -> Point {
	Point { x: x, y: y }
}

fn main() -> i32 {
	var p = make_point(10, 20)
	move_point(inout p, 5, -3)
	return i32(p.x + p.y)
}
`
	code, _ := buildAndRun(t, src)
	// (10+5) + (20-3) = 15 + 17 = 32
	if code != 32 {
		t.Fatalf("expected exit 32, got %d", code)
	}
}

func TestEnumsAndMatch(t *testing.T) {
	src := `
enum ParseRes {
	Empty,
	Num(val: i64),
	BadByte(pos: i64, byte: u8),
}

fn eval(r: ParseRes) -> i64 {
	match r {
		Empty => 0,
		Num(v) => v + 10,
		BadByte(pos, b) => pos + i64(b),
	}
}

fn main() -> i32 {
	let a = eval(Empty)
	let b = eval(Num(25))
	let c = eval(ParseRes.BadByte(3, b'A'))
	// 0 + 35 + (3 + 65) = 103
	return i32(a + b + c)
}
`
	code, _ := buildAndRun(t, src)
	if code != 103 {
		t.Fatalf("expected exit 103, got %d", code)
	}
}

func TestSlicesAndStdout(t *testing.T) {
	src := `
extern "C" fn GetStdHandle(nStdHandle: i32) -> i64
extern "C" fn WriteFile(hFile: i64, lpBuffer: *u8, nNumberOfBytesToWrite: u32, lpNumberOfBytesWritten: *mut u32, lpOverlapped: *mut u8) -> i32

fn write_all(s: [u8]) {
    unsafe {
    	let h = GetStdHandle(-11)
    	var written: u32 = 0
    	WriteFile(h, s.ptr, u32(s.len), &written, 0 as *mut u8)
    }
}

fn main() -> i32 {
	let msg = "hello, pill stage 0!\n"
	write_all(msg)
	let sub = msg[7..11]
	write_all(sub)
	write_all("\n")
	var count: i64 = 0
	for ch in sub {
		if ch >= b'a' and ch <= b'z' {
			count += 1
		}
	}
	return i32(count)
}
`
	code, out := buildAndRun(t, src)
	if code != 4 {
		t.Fatalf("expected exit 4, got %d (out=%q)", code, out)
	}
	want := "hello, pill stage 0!\npill\n"
	if out != want {
		t.Fatalf("stdout mismatch:\ngot:  %q\nwant: %q", out, want)
	}
}

func TestManyArgsAndShortCircuit(t *testing.T) {
	src := `
fn sum7(a: i64, b: i64, c: i64, d: i64, e: i64, f: i64, g: i64) -> i64 {
	return a + b + c + d + e + f + g
}

fn boom() -> bool {
	return true
}

fn main() -> i32 {
	let s = sum7(1, 2, 3, 4, 5, 6, 7)
	var extra: i64 = 0
	if false and boom() {
		extra = 100
	}
	if true or boom() {
		extra += 2
	}
	return i32(s + extra)
}
`
	code, _ := buildAndRun(t, src)
	// 1+2+3+4+5+6+7 = 28, + 2 = 30
	if code != 30 {
		t.Fatalf("expected exit 30, got %d", code)
	}
}

func TestMultiFileImport(t *testing.T) {
	dir := t.TempDir()
	mathSrc := `
pub fn square(x: i64) -> i64 {
	return x * x
}
`
	mainSrc := `
import math { * }

fn main() -> i32 {
	return i32(square(7))
}
`
	if err := os.WriteFile(filepath.Join(dir, "math.pill"), []byte(mathSrc), 0644); err != nil {
		t.Fatal(err)
	}
	srcPath := filepath.Join(dir, "main.pill")
	exePath := filepath.Join(dir, "main.exe")
	if err := os.WriteFile(srcPath, []byte(mainSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if err := compileFile(srcPath, exePath); err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	err := exec.Command(exePath).Run()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 49 {
		t.Fatalf("expected exit 49, got %v", err)
	}
}

func TestFileIOAndIntParse(t *testing.T) {
	dir := t.TempDir()
	srcPath, err := filepath.Abs(filepath.Join("..", "examples", "file_io.pill"))
	if err != nil {
		t.Fatal(err)
	}
	exePath := filepath.Join(dir, "file_io.exe")
	if err := compileFile(srcPath, exePath); err != nil {
		t.Fatalf("compile file_io.pill failed: %v", err)
	}
	inputPath := filepath.Join(dir, "input.txt")
	outputPath := filepath.Join(dir, "output.txt")
	if err := os.WriteFile(inputPath, []byte("10\n25\n-5\n100\n42\n"), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exePath)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("file_io.exe failed: %v (output=%q)", err, string(out))
	}
	gotBytes, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("failed reading output.txt: %v", err)
	}
	got := strings.TrimSpace(string(gotBytes))
	want := "count=5\nsum=172"
	if got != want {
		t.Fatalf("output.txt mismatch:\ngot:  %q\nwant: %q", got, want)
	}
}

func TestEdgeCasesNestedAggregatesAndMatch(t *testing.T) {
	src := `
struct Inner {
	a: u8,
	b: i32,
}

struct Outer {
	inner: Inner,
	tag: [u8],
}

enum Msg {
	Text(s: [u8]),
	Num(n: i64),
}

fn forward_inout(x: inout i64) {
	x += 10
}

fn bump(x: inout i64) {
	forward_inout(inout x)
	x += 5
}

fn classify(m: Msg) -> i64 {
	match m {
		Text(s) => i64(s.len),
		Num(n) => match n {
			0 => 100,
			_ => n * 2,
		},
	}
}

fn main() -> i32 {
	let o = Outer { inner: Inner { a: 3, b: -7 }, tag: "pill" }
	var v: i64 = 1
	bump(inout v) // 16
	let m1 = classify(Text(o.tag)) // 4
	let m2 = classify(Num(0)) // 100
	let m3 = classify(Num(5)) // 10
	let neg_div = (-20) / 6 // -3
	let neg_mod = (-20) % 6 // -2
	let sum = i64(o.inner.a) + i64(o.inner.b) + v + m1 + m2 + m3 + neg_div + neg_mod
	// 3 + (-7) + 16 + 4 + 100 + 10 + (-3) + (-2) = 121
	return i32(sum)
}
`
	code, _ := buildAndRun(t, src)
	if code != 121 {
		t.Fatalf("expected exit 121, got %d", code)
	}
}

func TestWhileBreakAndBytePointerIndexing(t *testing.T) {
	src := `
extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(hHeap: i64, dwFlags: u32, dwBytes: u64) -> *mut u8
extern "C" fn HeapFree(hHeap: i64, dwFlags: u32, lpMem: *mut u8) -> i32

fn main() -> i32 {
    unsafe {
    	let heap = GetProcessHeap()
    	let buf = HeapAlloc(heap, 0, 16)
    	var i: usize = 0
    	while true {
    		if i == 10 {
    			break
    		}
    		buf[i] = u8(i + 1)
    		i += 1
    	}
    	var total: i64 = 0
    	for b in make_slice(buf, 10) {
    		total += i64(b)
    	}
    	HeapFree(heap, 0, buf)
    	// 1+2+...+10 = 55
    	return i32(total)
    }
}
`
	code, _ := buildAndRun(t, src)
	if code != 55 {
		t.Fatalf("expected exit 55, got %d", code)
	}
}

func TestSelfContainedCLIBinary(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "pill0.exe")
	cmd := exec.Command("go", "build", "-o", bin, ".")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("go build pill0.exe failed: %v\n%s", err, string(out))
	}
	src := filepath.Join(dir, "hi.pill")
	outExe := filepath.Join(dir, "hi.exe")
	if err := os.WriteFile(src, []byte("fn main() -> i32 { return 77 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bin, "build", src, "-o", outExe).CombinedOutput(); err != nil {
		t.Fatalf("pill0 build failed: %v\n%s", err, string(out))
	}
	err := exec.Command(outExe).Run()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 77 {
		t.Fatalf("expected exit 77, got %v", err)
	}
}

func TestDiscardedAggregateTailInIfBlock(t *testing.T) {
	// Regression test: aggregate-returning call as tail of a void `if` block
	// must NOT write sret to [rbp - 0] (saved RBP / return address).
	src := `
struct Big {
	a: i64,
	b: i64,
	c: i64,
	d: i64,
}

fn make_big(x: i64) -> Big {
	return Big { a: x, b: x + 1, c: x + 2, d: x + 3 }
}

fn helper(cond: bool, flag: bool) -> i64 {
	if cond {
		make_big(1)
		if flag {
			make_big(2)
		}
	}
	return 88
}

fn main() -> i32 {
	return i32(helper(true, true))
}
`
	code, _ := buildAndRun(t, src)
	if code != 88 {
		t.Fatalf("expected exit 88, got %d", code)
	}
}
