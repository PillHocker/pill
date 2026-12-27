package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Exercises register allocation, loop layout, tail recursion and counting loops in the MIR pipeline.
func TestMIRVolatileRegsAndLoopLayout(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	cases := []struct {
		name string
		want int
		src  string
	}{
		{"leaf_many_params_and_locals", 62, `
fn mix(a: i64, b: i64, c: i64, d: i64, e: i64, f: i64, g: i64) -> i64 {
	var p = a
	var q = b
	var r = c
	var s = d
	var t = e
	var u = f
	var v = g
	var w: i64 = 1
	var x: i64 = 2
	var i: i64 = 0
	while i < 50 {
		p += q ^ i
		q += r & 255
		r += s - t
		s = (s * 3 + u) & 65535
		t += v % 7
		u = u ^ p
		v += (w / 3) + x
		w += p & 15
		x = (x + q) & 1023
		i += 1
	}
	return (p ^ q ^ r ^ s ^ t ^ u ^ v ^ w ^ x) & 127
}
fn main() -> i32 { return i32(mix(1, 2, 3, 4, 5, 6, 7)) }
`},
		{"values_across_calls", 72, `
fn clobber(a: i64, b: i64) -> i64 {
	var x = a
	var y = b
	var i: i64 = 0
	while i < 5 {
		x += y
		y = y ^ (x * 5)
		i += 1
	}
	return x & 31
}
fn main() -> i32 {
	var acc: i64 = 0
	var i: i64 = 0
	while i < 40 {
		let a = i * 3
		let b = i * 5 + 1
		let c = a ^ b
		let d = clobber(a, b)
		acc += a + b * 2 + c * 3 + d + clobber(c + d, a - b)
		i += 1
	}
	return i32(acc & 127)
}
`},
		{"nested_loops_break_continue", 67, `
fn scan(s: [u8]) -> i64 {
	var acc: i64 = 0
	var i: usize = 0
	while i < s.len {
		let ch = s[i]
		i += 1
		if ch == b'x' {
			acc += 100
			continue
		}
		if ch == b'.' {
			acc += 7
		}
		if ch == b'!' { break }
		var j: i64 = 0
		while j < 4 {
			if j == 2 {
				acc = acc ^ 5
			}
			acc += j * i64(ch & 3)
			j += 1
		}
	}
	return acc % 113
}
fn main() -> i32 { return i32(scan("abx.cdxx..ef!ghi")) }
`},
		// Copying the slice must not clobber argument registers that are still unread.
		{"slice_then_scalar_args", 98, `
fn sum(s: [u8], a: i64, b: i64, c: i64, d: i64, e: i64) -> i64 {
	var v = a + b * 2 + c * 3 + d * 4 + e * 5 + i64(s[0]) - 65
	var i: i64 = 0
	while i < 3 {
		v += i64(s.len) + e * i
		i += 1
	}
	return v
}
fn main() -> i32 { return i32(sum("ABCDEFGH", 1, 2, 3, 4, 5) + sum("A", 0, 0, 0, 0, 0)) + 1 }
`},
		// Tail calls become loops: this depth would overflow the stack otherwise.
		{"tail_recursion", 77, `
fn down(n: i64, acc: i64) -> i64 {
	if n == 0 { return acc }
	return down(n - 1, acc ^ n)
}
fn sum(n: i64) -> i64 {
	if n <= 0 { return 0 }
	return sum(n - 1) + n
}
fn swap(a: i64, b: i64, n: i64) -> i64 {
	if n == 0 { return a * 10 + b }
	return swap(b, a, n - 1)
}
fn minus(n: i64) -> i64 {
	if n < 1 { return 5 }
	if (n & 1) == 1 { return minus(n - 1) - n }
	return 2 + minus(n - 1)
}
fn small(n: i32, k: i32) -> i32 {
	if n == 0 { return k }
	return small(n - 1, k * 1103515245 + 12345)
}
fn bump(p: *mut i64) -> i64 {
    unsafe {
    	p[0] += 1
    	return p[0]
    }
}
fn addr(n: i64) -> i64 {
	var x = n
	if n == 0 { return 0 }
	bump(&x)
	return x + addr(n - 1)
}
fn fx(n: i64) -> i64 {
	if n < 2 { return n }
	return (fx(n - 1) ^ 1) + fx(n - 2)
}
fn main() -> i32 {
	if down(20000000, 0) != 20000000 { return 1 }
	if sum(10000000) != 50000005000000 { return 2 }
	if swap(3, 4, 7) != 43 { return 3 }
	if minus(10) != 5 - 25 + 10 { return 4 }
	if small(3, 7) != 712265938 { return 5 }
	if addr(10) != 65 { return 6 }
	if fx(20) != 6764 { return 7 }
	return 77
}
`},
		{"byte_count_comparisons", 88, `
fn c0(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] == 47 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c1(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] != 47 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c2(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] < 47 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c3(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] <= 47 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c4(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] > 47 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c5(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] >= 47 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c6(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if 47 < s[i] { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c7(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] < 255 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn c8(s: *u8, len: usize) -> i64 {
    unsafe {
    	var c: i64 = 0
    	var i: usize = 0
    	while i < len {
    		if s[i] > 0 { c += 1 }
    		i += 1
    	}
    	return c
    }
}
fn main() -> i32 {
	let s = "GET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQGET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQGET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQGET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQGET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQGET /a?b=1 HTTP/1.1\r\nHost: x.y\r\nQ"
	if c0(s.ptr, s.len) != 12 { return 1 }
	if c1(s.ptr, s.len) != 186 { return 2 }
	if c2(s.ptr, s.len) != 54 { return 3 }
	if c3(s.ptr, s.len) != 66 { return 4 }
	if c4(s.ptr, s.len) != 132 { return 5 }
	if c5(s.ptr, s.len) != 144 { return 6 }
	if c6(s.ptr, s.len) != 132 { return 7 }
	if c7(s.ptr, s.len) != 198 { return 8 }
	if c8(s.ptr, s.len) != 198 { return 9 }
	return 88
}
`},
	}
	var linuxExes []string
	for _, tc := range cases {
		src := filepath.Join(dir, tc.name+".pill")
		if err := os.WriteFile(src, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, tc.name+".exe")
		if out, err := exec.Command(pillc, "build", src, "-o", exe).CombinedOutput(); err != nil {
			t.Fatalf("%s: build failed: %v\n%s", tc.name, err, out)
		}
		if got := exitCode(t, exec.Command(exe)); got != tc.want {
			t.Errorf("%s (windows): exit %d, want %d", tc.name, got, tc.want)
		}
		elf := filepath.Join(dir, tc.name)
		if out, err := exec.Command(pillc, "build", "--target", "linux", src, "-o", elf).CombinedOutput(); err != nil {
			t.Fatalf("%s: linux build failed: %v\n%s", tc.name, err, out)
		}
		linuxExes = append(linuxExes, elf)
	}

	if err := exec.Command("wsl", "sh", "-c", "exit 0").Run(); err != nil {
		t.Logf("WSL unavailable, Linux binaries not executed: %v", err)
		return
	}
	for i, elf := range linuxExes {
		out, err := exec.Command("wsl", "wslpath", "-a", filepath.ToSlash(elf)).Output()
		if err != nil {
			t.Fatal(err)
		}
		// Report the exit code on stdout: wsl.exe reserves some codes (67 = "User not found") for itself.
		script := `f=$(mktemp); cp "` + strings.TrimSpace(string(out)) + `" "$f"; chmod +x "$f"; "$f"; echo $?; rm -f "$f"`
		res, err := exec.Command("wsl", "-e", "sh", "-c", script).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(res)); got != strconv.Itoa(cases[i].want) {
			t.Errorf("%s (linux): exit %s, want %d", cases[i].name, got, cases[i].want)
		}
	}
}

func exitCode(t *testing.T, cmd *exec.Cmd) int {
	t.Helper()
	err := cmd.Run()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	if err != nil {
		t.Fatal(err)
	}
	return 0
}
