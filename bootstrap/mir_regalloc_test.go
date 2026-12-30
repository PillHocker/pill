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

func TestPhase1RegallocAndFrame(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	cases := []struct {
		name string
		want int
		src  string
	}{
		// Vectorized loop + invariant broadcast + FMA + helper call in same function (checks Windows YMM-across-call safety & VFMA coalescing).
		{"ymm_loop_and_call", 243, `
extern "C" fn VirtualAlloc(addr: i64, size: u64, alloc_type: u32, protect: u32) -> *mut f64
fn bump(x: f64) -> f64 {
	return x * 1.5 + 0.25
}
fn run_vec(a: *f64, b: *f64, c: *mut f64, n: usize, scale: f64) -> f64 {
	unsafe {
		var i: usize = 0
		while i < n {
			c[i] = c[i] + scale * b[i]
			i += 1
		}
		var s: f64 = 0.0
		i = 0
		while i < 8 {
			s = s + bump(c[i] + a[i])
			i += 1
		}
		i = 0
		while i < n {
			c[i] = c[i] + (scale + 0.5) * a[i]
			i += 1
		}
		var tot: f64 = s
		i = 0
		while i < n {
			tot = tot + c[i]
			i += 1
		}
		return tot
	}
}
fn main() -> i32 {
	unsafe {
		let n: usize = 64
		let a = VirtualAlloc(0, u64(n * 8), 0x3000, 4)
		let b = VirtualAlloc(0, u64(n * 8), 0x3000, 4)
		let c = VirtualAlloc(0, u64(n * 8), 0x3000, 4)
		var i: usize = 0
		while i < n {
			a[i] = f64(i64(i & 7)) * 0.25
			b[i] = f64(i64((i * 3) & 7)) * 0.5
			c[i] = 1.0
			i += 1
		}
		let v = run_vec(a, b, c, n, 2.0)
		return i32(i64(v) % 251)
	}
}
`},
		// High-pressure leaf function with SIB array stores, cmov diamond, and div/mod (guards R10/R11).
		{"leaf_pressure_sib_cmov_div", 57, `
extern "C" fn VirtualAlloc(addr: i64, size: u64, alloc_type: u32, protect: u32) -> *mut i64
fn kernel(arr: *mut i64, n: usize, a: i64, b: i64, c: i64, d: i64) -> i64 {
	unsafe {
		var r1 = a
		var r2 = b
		var r3 = c
		var r4 = d
		var r5 = a ^ c
		var r6 = b + d
		var r7 = a * 3 + 1
		var r8 = c - d
		var i: usize = 0
		while i < n {
			var v = arr[i]
			if (v & 1) == 0 {
				v = (v + r1) ^ r5
			} else {
				v = (v + r2) + r6
			}
			let q = (v + r7) / 7
			let rem = (v + r8) % 5
			arr[i] = q + rem + r3 - r4
			r1 += i64(i) & 7
			r2 = r2 ^ (r3 & 15)
			r3 += r4 & 3
			r4 = (r4 + 1) & 31
			r5 += q & 3
			r6 = r6 ^ rem
			r7 += 2
			r8 += 1
			i += 1
		}
		return (r1 + r2 + r3 + r4 + r5 + r6 + r7 + r8 + arr[n - 1]) & 127
	}
}
fn main() -> i32 {
	unsafe {
		let n: usize = 32
		let arr = VirtualAlloc(0, u64(n * 8), 0x3000, 4)
		var i: usize = 0
		while i < n { arr[i] = i64(i * 5 + 3); i += 1 }
		return i32(kernel(arr, n, 11, 13, 17, 19))
	}
}
`},
		// High-pressure leaf without div/mod (actually allocates R10 and R11 + home-reg promotion).
		{"leaf_pressure_no_div_sib", 84, `
extern "C" fn VirtualAlloc(addr: i64, size: u64, alloc_type: u32, protect: u32) -> *mut i64
fn kernel(arr: *mut i64, n: usize, p2: i64, p3: i64, p4: i64, p5: i64) -> i64 {
	unsafe {
		var r1 = p2
		var r2 = p3
		var r3 = p4
		var r4 = p5
		var r5 = p2 ^ p4
		var r6 = p3 + p5
		var r7 = p2 * 3 + p3
		var r8 = p4 - p5
		var r9 = p2 + p4 + 7
		var r10 = p3 ^ p5 ^ 13
		var i: usize = 0
		while i < n {
			var v = arr[i]
			if (v & 3) == 0 { v = v + r1 } else { v = v ^ r2 }
			arr[i] = v + r3 + r4 + r5 + r6 + r7 + r8 + r9 + r10
			r1 = (r1 + r2) & 1023
			r2 = (r2 ^ r3) & 1023
			r3 = (r3 + r4) & 1023
			r4 = (r4 ^ r5) & 1023
			r5 = (r5 + r6) & 1023
			r6 = (r6 ^ r7) & 1023
			r7 = (r7 + r8) & 1023
			r8 = (r8 ^ r9) & 1023
			r9 = (r9 + r10) & 1023
			r10 = (r10 ^ r1) & 1023
			i += 1
		}
		var sum: i64 = r1 + r2 + r3 + r4 + r5 + r6 + r7 + r8 + r9 + r10
		i = 0
		while i < n { sum += arr[i]; i += 1 }
		return sum % 251
	}
}
fn main() -> i32 {
	unsafe {
		let n: usize = 24
		let arr = VirtualAlloc(0, u64(n * 8), 0x3000, 4)
		var i: usize = 0
		while i < n { arr[i] = i64(i * 7 + 1); i += 1 }
		let got = kernel(arr, n, 3, 5, 7, 11)
		return i32(got)
	}
}
`},
		// Non-leaf recursive function with 6 live vars and param <cmp> param early exit (exercises RBP callee-saved + align_rsp_8).
		{"nonleaf_rbp_param_cmp_exit", 124, `
fn rec(lo: i64, hi: i64, a: i64, b: i64, c: i64, d: i64) -> i64 {
	if lo >= hi { return 0 }
	let mid = (lo + hi) >> 1
	let x = a + b + lo
	let y = c ^ d ^ hi
	let z = (x * 3 + y) & 1023
	let left = rec(lo, mid, x & 255, y & 255, z & 255, (a + 1) & 255)
	let right = rec(mid + 1, hi, (b + 1) & 255, (c + 1) & 255, (d + 1) & 255, z & 255)
	return (left + right + x + y + z + a + b + c + d) & 65535
}
fn main() -> i32 {
	let r = rec(0, 10, 1, 2, 3, 4)
	if rec(5, 5, 1, 2, 3, 4) != 0 { return 252 }
	if rec(9, 2, 1, 2, 3, 4) != 0 { return 253 }
	return i32(r % 251)
}
`},
		// Narrow integer param <cmp> param early exit (signed i32 negative/positive, unsigned u8 high-bit, equal params).
		{"narrow_param_cmp_early_exit", 42, `
fn cmp_i32(a: i32, b: i32) -> i32 {
	if a >= b { return 0 }
	var s: i32 = 0
	var i: i32 = a
	while i < b {
		s += i
		i += 1
	}
	return s
}
fn cmp_u8(a: u8, b: u8) -> i32 {
	if a >= b { return 0 }
	var s: i32 = 0
	var i: i32 = i32(a)
	while i < i32(b) {
		s += 1
		i += 1
	}
	return s
}
fn main() -> i32 {
	if cmp_i32(5, 5) != 0 { return 1 }
	if cmp_i32(5, -3) != 0 { return 2 }
	if cmp_i32(-3, 2) != -5 { return 3 }
	if cmp_u8(200, 10) != 0 { return 4 }
	if cmp_u8(200, 200) != 0 { return 5 }
	if cmp_u8(10, 200) != 190 { return 6 }
	return 42
}
`},
		// Many parameters (9 params) forcing stack-promoted param allocas (exercises param_direct_promo).
		{"many_params_direct_promo", 247, `
fn wide(p0: i64, p1: i64, p2: i64, p3: i64, p4: i64, p5: i64, p6: i64, p7: i64, p8: i64) -> i64 {
	var a = p0
	var b = p1
	var c = p2
	var d = p3
	var e = p4
	var f = p5
	var g = p6
	var h = p7
	var k = p8
	var i: i64 = 0
	while i < 8 {
		a += b; b += c; c += d; d += e; e += f; f += g; g += h; h += k; k += i
		i += 1
	}
	return (a + b + c + d + e + f + g + h + k) & 255
}
fn main() -> i32 {
	let v = wide(1, 2, 3, 4, 5, 6, 7, 8, 9)
	return i32(v)
}
`},
	}

	// Build each case for both Windows (VirtualAlloc) and Linux (mmap substitution).
	var linuxExes []string
	var linuxWants []int
	for _, tc := range cases {
		winSrc := filepath.Join(dir, tc.name+"_win.pill")
		if err := os.WriteFile(winSrc, []byte(tc.src), 0644); err != nil {
			t.Fatal(err)
		}
		exe := filepath.Join(dir, tc.name+".exe")
		if out, err := exec.Command(pillc, "build", winSrc, "-o", exe).CombinedOutput(); err != nil {
			t.Fatalf("%s (windows): build failed: %v\n%s", tc.name, err, out)
		}
		astExe := filepath.Join(dir, tc.name+"_ast.exe")
		if out, err := exec.Command(pillc, "build", "--ast", winSrc, "-o", astExe).CombinedOutput(); err != nil {
			t.Fatalf("%s (windows --ast): build failed: %v\n%s", tc.name, err, out)
		}
		winGot := exitCode(t, exec.Command(exe))
		astGot := exitCode(t, exec.Command(astExe))
		if winGot != astGot {
			t.Errorf("%s: windows MIR=%d vs --ast=%d", tc.name, winGot, astGot)
		}
		if tc.want != 0 && winGot != tc.want {
			t.Errorf("%s (windows): exit %d, want %d", tc.name, winGot, tc.want)
		} else if tc.want == 0 && winGot != 0 {
			t.Errorf("%s (windows): exit %d, want 0", tc.name, winGot)
		}

		// Linux version (replace VirtualAlloc with mmap)
		lnxText := strings.ReplaceAll(tc.src,
			`extern "C" fn VirtualAlloc(addr: i64, size: u64, alloc_type: u32, protect: u32) -> *mut f64`,
			`extern "C" fn mmap(addr: i64, len: u64, prot: i32, flags: i32, fd: i32, off: i64) -> *mut f64`)
		lnxText = strings.ReplaceAll(lnxText,
			`extern "C" fn VirtualAlloc(addr: i64, size: u64, alloc_type: u32, protect: u32) -> *mut i64`,
			`extern "C" fn mmap(addr: i64, len: u64, prot: i32, flags: i32, fd: i32, off: i64) -> *mut i64`)
		lnxText = strings.ReplaceAll(lnxText, `VirtualAlloc(0, u64(n * 8), 0x3000, 4)`, `mmap(0, u64(n * 8), 3, 34, -1, 0)`)
		lnxSrc := filepath.Join(dir, tc.name+"_lnx.pill")
		if err := os.WriteFile(lnxSrc, []byte(lnxText), 0644); err != nil {
			t.Fatal(err)
		}
		elf := filepath.Join(dir, tc.name)
		if out, err := exec.Command(pillc, "build", "--target", "linux", lnxSrc, "-o", elf).CombinedOutput(); err != nil {
			t.Fatalf("%s (linux): build failed: %v\n%s", tc.name, err, out)
		}
		linuxExes = append(linuxExes, elf)
		linuxWants = append(linuxWants, winGot)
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
		script := `f=$(mktemp); cp "` + strings.TrimSpace(string(out)) + `" "$f"; chmod +x "$f"; "$f"; echo $?; rm -f "$f"`
		res, err := exec.Command("wsl", "-e", "sh", "-c", script).Output()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.TrimSpace(string(res)); got != strconv.Itoa(linuxWants[i]) {
			t.Errorf("%s (linux): exit %s, want %d (windows MIR)", cases[i].name, got, linuxWants[i])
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
