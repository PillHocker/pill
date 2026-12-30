package main

import (
	"bytes"
	"debug/elf"
	"debug/pe"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func runBinWin(t *testing.T, pillc, srcPath, binPath string) (int, string, string) {
	t.Helper()
	if out, err := exec.Command(pillc, "build", srcPath, "-o", binPath).CombinedOutput(); err != nil {
		t.Fatalf("build Windows binary failed: %v\n%s", err, string(out))
	}
	cmd := exec.Command(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run Windows binary failed unexpectedly: %v", err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func runBinLinux(t *testing.T, pillc, srcPath, binPath string) (int, string, string, bool) {
	t.Helper()
	if _, err := exec.LookPath("wsl"); err != nil {
		return 0, "", "", false
	}
	if out, err := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", binPath).CombinedOutput(); err != nil {
		t.Fatalf("build Linux binary failed: %v\n%s", err, string(out))
	}
	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(binPath, "\\", "/")).Output()
	if err != nil {
		return 0, "", "", false
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))
	script := `f=$(mktemp)
cp '` + wslBin + `' "$f"
chmod +x "$f"
set +e
"$f"
rc=$?
rm -f "$f"
exit $rc
`
	cmd := exec.Command("wsl", "bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run Linux binary failed unexpectedly: %v", err)
		}
	}
	return code, stdout.String(), stderr.String(), true
}

// TestStage1SliceBoundsCheckWinAndLinux tests Stage 1 Part A:
//   - Attack #1: slice OOB index read (s[10] on len 4) -> exit 101 + stderr with file, line, index, len
//   - Attack #1a: negative runtime slice index (s[-1]) -> exit 101 + stderr with index=-1, len=4
//   - Attack #1b: subslice OOB (s[0..10]) and inverted subslice (s[3..1]) -> exit 101 + panic message
//   - Positive: valid indexing, subslicing, BCE loop (while i < s.len), and @no_bounds_check
func TestStage1SliceBoundsCheckWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	cases := []struct {
		name       string
		src        string
		wantCode   int
		wantStderr []string
	}{
		{
			name: "oob_read",
			src: `@noinline
fn read_at(s: [u8], i: i64) -> u8 {
    return s[i]
}
fn main() -> i32 {
    let s = "abcd"
    let b = read_at(s, 10)
    return i32(b)
}
`,
			wantCode:   101,
			wantStderr: []string{"oob_read.pill:3:", "panic:", "index=10", "len=4"},
		},
		{
			name: "neg_index",
			src: `@noinline
fn read_at(s: [u8], i: i64) -> u8 {
    return s[i]
}
fn main() -> i32 {
    let s = "abcd"
    let b = read_at(s, -1)
    return i32(b)
}
`,
			wantCode:   101,
			wantStderr: []string{"neg_index.pill:3:", "panic:", "index=-1", "len=4"},
		},
		{
			name: "subslice_oob",
			src: `@noinline
fn sub(s: [u8], a: usize, b: usize) -> [u8] {
    return s[a..b]
}
fn main() -> i32 {
    let s = "abcd"
    let t = sub(s, 0, 10)
    return i32(t.len)
}
`,
			wantCode:   101,
			wantStderr: []string{"subslice_oob.pill:3:", "panic:", "index=10", "len=4"},
		},
		{
			name: "subslice_inverted",
			src: `@noinline
fn sub(s: [u8], a: usize, b: usize) -> [u8] {
    return s[a..b]
}
fn main() -> i32 {
    let s = "abcd"
    let t = sub(s, 3, 1)
    return i32(t.len)
}
`,
			wantCode:   101,
			wantStderr: []string{"subslice_inverted.pill:3:", "panic:", "index=3", "len=1"},
		},
		{
			name: "valid_and_no_bounds_check",
			src: `@noinline
fn sum_checked(s: [u8]) -> i64 {
    var acc: i64 = 0
    var i: usize = 0
    while i < s.len {
        acc += i64(s[i])
        i += 1
    }
    return acc
}

@no_bounds_check
@noinline
fn first_unchecked(s: [u8]) -> u8 {
    return s[0]
}

fn main() -> i32 {
    let s = "ABCD"
    let sub = s[1..3]
    if sub.len != 2 { return 1 }
    if sub[0] != 66 or sub[1] != 67 { return 2 }
    if sum_checked(s) != (65 + 66 + 67 + 68) { return 3 }
    if unsafe { first_unchecked(s) } != 65 { return 4 }
    let empty = s[4..4]
    if empty.len != 0 { return 5 }
    return 0
}
`,
			wantCode:   0,
			wantStderr: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}

			winBin := filepath.Join(dir, tc.name+"_win.exe")
			code, _, stderr := runBinWin(t, pillc, srcPath, winBin)
			if code != tc.wantCode {
				t.Fatalf("Windows %s: exit code = %d, want %d (stderr=%q)", tc.name, code, tc.wantCode, stderr)
			}
			for _, sub := range tc.wantStderr {
				if !strings.Contains(stderr, sub) {
					t.Errorf("Windows %s: stderr %q missing %q", tc.name, stderr, sub)
				}
			}

			linBin := filepath.Join(dir, tc.name+"_lin")
			lcode, _, lstderr, ranLinux := runBinLinux(t, pillc, srcPath, linBin)
			if ranLinux {
				if lcode != tc.wantCode {
					t.Fatalf("Linux %s: exit code = %d, want %d (stderr=%q)", tc.name, lcode, tc.wantCode, lstderr)
				}
				for _, sub := range tc.wantStderr {
					if !strings.Contains(lstderr, sub) {
						t.Errorf("Linux %s: stderr %q missing %q", tc.name, lstderr, sub)
					}
				}
			}
		})
	}
}

// TestStage1DivZeroAndOverflowWinAndLinux tests Stage 1 Part A Attack #13:
// dividing or taking modulo by zero, or dividing/modulo signed INT_MIN by -1,
// exits with code 101 and a panic message on stderr instead of crashing with SIGFPE / SEH fault.
func TestStage1DivZeroAndOverflowWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	cases := []struct {
		name       string
		src        string
		wantCode   int
		wantStderr string
	}{
		{
			name: "div_zero_i64",
			src: `@noinline
fn divide(a: i64, b: i64) -> i64 { return a / b }
fn main() -> i32 {
    return i32(divide(42, 0))
}
`,
			wantCode:   101,
			wantStderr: "division by zero",
		},
		{
			name: "mod_zero_u64",
			src: `@noinline
fn rem_u(a: u64, b: u64) -> u64 { return a % b }
fn main() -> i32 {
    return i32(rem_u(42, 0))
}
`,
			wantCode:   101,
			wantStderr: "division by zero",
		},
		{
			name: "int64_min_div_neg1_dyn",
			src: `@noinline
fn divide(a: i64, b: i64) -> i64 { return a / b }
fn main() -> i32 {
    let mn: i64 = -9223372036854775807 - 1
    return i32(divide(mn, -1))
}
`,
			wantCode:   101,
			wantStderr: "division by zero or overflow",
		},
		{
			name: "int32_min_div_neg1_const",
			src: `@noinline
fn div_neg1(a: i32) -> i32 { return a / -1 }
fn main() -> i32 {
    let mn: i32 = -2147483647 - 1
    return div_neg1(mn)
}
`,
			wantCode:   101,
			wantStderr: "division by zero or overflow",
		},
		{
			name: "valid_div_and_mod",
			src: `@noinline
fn sdiv(a: i64, b: i64) -> i64 { return a / b }
@noinline
fn smod(a: i64, b: i64) -> i64 { return a % b }
@noinline
fn sdiv32(a: i32, b: i32) -> i32 { return a / b }
fn main() -> i32 {
    if sdiv(42, -1) != -42 { return 1 }
    if smod(-10, 3) != -1 { return 2 }
    if sdiv32(-100, -1) != 100 { return 3 }
    return 0
}
`,
			wantCode:   0,
			wantStderr: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}

			winBin := filepath.Join(dir, tc.name+"_win.exe")
			code, _, stderr := runBinWin(t, pillc, srcPath, winBin)
			if code != tc.wantCode {
				t.Fatalf("Windows %s: exit code = %d, want %d (stderr=%q)", tc.name, code, tc.wantCode, stderr)
			}
			if tc.wantStderr != "" && !strings.Contains(stderr, tc.wantStderr) {
				t.Errorf("Windows %s: stderr %q missing %q", tc.name, stderr, tc.wantStderr)
			}

			linBin := filepath.Join(dir, tc.name+"_lin")
			lcode, _, lstderr, ranLinux := runBinLinux(t, pillc, srcPath, linBin)
			if ranLinux {
				if lcode != tc.wantCode {
					t.Fatalf("Linux %s: exit code = %d, want %d (stderr=%q)", tc.name, lcode, tc.wantCode, lstderr)
				}
				if tc.wantStderr != "" && !strings.Contains(lstderr, tc.wantStderr) {
					t.Errorf("Linux %s: stderr %q missing %q", tc.name, lstderr, tc.wantStderr)
				}
			}
		})
	}
}

// TestStage1ReturnLocalPointerRejected verifies Stage 1 Attack #3:
// returning a pointer rooted in a local stack variable is statically rejected at compile time.
func TestStage1ReturnLocalPointerRejected(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	rejectCases := []struct {
		name string
		src  string
	}{
		{
			name: "direct_addr_of_local",
			src: `fn bad() -> *i64 {
    let x: i64 = 42
    return &x
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
		},
		{
			name: "indirect_local_ptr_var",
			src: `fn bad() -> *i64 {
    let x: i64 = 42
    let p = &x
    return p
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
		},
		{
			name: "cast_local_ptr",
			src: `fn bad() -> *mut i64 {
    var x: i64 = 42
    let p = (&x) as *mut i64
    return p
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
		},
		{
			name: "tail_expr_local_ptr",
			src: `fn bad() -> *i64 {
    let x: i64 = 42;
    &x
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
		},
		{
			name: "reassigned_local_ptr",
			src: `fn bad() -> *i64 {
    let x: i64 = 42
    var p: *i64 = unsafe { 0 as *i64 }
    p = &x
    return p
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
		},
	}

	for idx, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, "reject_"+strconv.Itoa(idx)+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(pillc, "check", srcPath).CombinedOutput()
			if err == nil {
				t.Fatalf("expected compile error for %s, but pillc check succeeded:\n%s", tc.name, string(out))
			}
			if !strings.Contains(string(out), "cannot return pointer to local variable") {
				t.Fatalf("expected local-pointer escape diagnostic for %s, got:\n%s", tc.name, string(out))
			}
		})
	}

	// Positive test: returning pointer to inout param is valid (not a stack local of callee)
	okSrc := `struct Box { v: i64 }
fn ptr_to_param(b: inout Box) -> *i64 {
    return &b.v
}
fn main() -> i32 {
    var b = Box { v: 77 }
    let p = ptr_to_param(inout b)
    if unsafe { p[0] } != 77 { return 1 }
    return 0
}
`
	okPath := filepath.Join(dir, "ok_param_ptr.pill")
	if err := os.WriteFile(okPath, []byte(okSrc), 0644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runBinWin(t, pillc, okPath, filepath.Join(dir, "ok_param_ptr.exe"))
	if code != 0 {
		t.Fatalf("positive inout-param pointer test failed: code=%d stderr=%q", code, stderr)
	}
}

// TestStage1UninitializedLocalRejected verifies Stage 1 Attack #8:
// declaring a local variable without an initializer is rejected at compile time.
func TestStage1UninitializedLocalRejected(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	src := `fn main() -> i32 {
    var x: i64
    return i32(x)
}
`
	srcPath := filepath.Join(dir, "uninit.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(pillc, "check", srcPath).CombinedOutput()
	if err == nil {
		t.Fatalf("expected compile error for uninitialized local, but pillc check succeeded:\n%s", string(out))
	}
}

// TestStage1UnsafeEnforcementAndReport verifies Stage 1 Part B (Attack #10 + all unsafe ops + --unsafe-report):
// raw pointer deref/index/slice/arithmetic, integer-to-pointer cast, extern calls, make_slice, and
// @no_bounds_check calls are all rejected outside `unsafe { }` and reported by `pillc check --unsafe-report`.
func TestStage1UnsafeEnforcementAndReport(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	rejectCases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "attack10_int_to_ptr",
			src: `fn main() -> i32 {
    let p = 0x1234 as *i64
    let _ = p
    return 0
}
`,
			wantErr: "casting to raw pointer requires an 'unsafe' block",
		},
		{
			name: "raw_ptr_deref",
			src: `fn read(p: *i64) -> i64 {
    return *p
}
fn main() -> i32 { return 0 }
`,
			wantErr: "dereferencing raw pointer requires an 'unsafe' block",
		},
		{
			name: "raw_ptr_index",
			src: `fn read(p: *i64) -> i64 {
    return p[0]
}
fn main() -> i32 { return 0 }
`,
			wantErr: "indexing raw pointer requires an 'unsafe' block",
		},
		{
			name: "raw_ptr_write",
			src: `fn write_p(p: *mut i64) {
    p[0] = 9
}
fn main() -> i32 { return 0 }
`,
			wantErr: "indexing raw pointer requires an 'unsafe' block",
		},
		{
			name: "raw_ptr_arith",
			src: `fn off(p: *i64) -> *i64 {
    return p + 1
}
fn main() -> i32 { return 0 }
`,
			wantErr: "pointer arithmetic requires an 'unsafe' block",
		},
		{
			name: "extern_call",
			src: `extern "C" fn GetProcessHeap() -> i64
fn main() -> i32 {
    let _ = GetProcessHeap()
    return 0
}
`,
			wantErr: "calling extern function requires an 'unsafe' block",
		},
		{
			name: "make_slice_raw",
			src: `fn wrap(p: *u8) -> [u8] {
    return make_slice(p, 4)
}
fn main() -> i32 { return 0 }
`,
			wantErr: "make_slice from raw pointer requires an 'unsafe' block",
		},
		{
			name: "no_bounds_check_call",
			src: `@no_bounds_check
fn fast(s: [u8]) -> u8 { return s[0] }
fn main() -> i32 {
    let _ = fast("hi")
    return 0
}
`,
			wantErr: "calling @no_bounds_check function requires an 'unsafe' block",
		},
	}

	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			out, err := exec.Command(pillc, "check", srcPath).CombinedOutput()
			if err == nil {
				t.Fatalf("expected compile error for %s, but pillc check succeeded:\n%s", tc.name, string(out))
			}
			if !strings.Contains(string(out), tc.wantErr) {
				t.Fatalf("%s: expected error %q, got:\n%s", tc.name, tc.wantErr, string(out))
			}
		})
	}

	// Verify `pillc check --unsafe-report` lists every unsafe block and @no_bounds_check fn
	repSrc := `@no_bounds_check
fn fast_first(s: [u8]) -> u8 {
    return s[0]
}
fn main() -> i32 {
    var x: i64 = 10
    let p = &x
    let v = unsafe { *p }
    let b = unsafe { fast_first("Z") }
    if v != 10 or b != 90 { return 1 }
    return 0
}
`
	repPath := filepath.Join(dir, "report.pill")
	if err := os.WriteFile(repPath, []byte(repSrc), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(pillc, "check", "--unsafe-report", repPath).CombinedOutput()
	if err != nil {
		t.Fatalf("check --unsafe-report failed: %v\n%s", err, string(out))
	}
	repOut := string(out)
	for _, want := range []string{"@no_bounds_check fn fast_first", "unsafe block", "total unsafe items: 3"} {
		if !strings.Contains(repOut, want) {
			t.Errorf("--unsafe-report output %q missing %q", repOut, want)
		}
	}
}

// TestStage1VecPrivateFieldsBoundsAndOverflow verifies Stage 1 Attacks #2, #9, and #12:
//   - Attack #9: external code cannot read/write private `ptr`/`len`/`cap` fields or forge `VecI64`
//   - Attack #2: writing/reading past the end of `VecI64` panics with exit code 101 (Win & Linux)
//   - Attack #12: allocation size overflow (`vec_i64_new(0x2000000000000000)`) panics with exit code 101 (Win & Linux)
func TestStage1VecPrivateFieldsBoundsAndOverflow(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// Attack #9a: mutate v.len from outside std.alloc.vec
	privMutSrc := `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    v.len = 999
    vec_i64_free(sink v)
    return 0
}
`
	privMutPath := filepath.Join(dir, "attack9_mut.pill")
	if err := os.WriteFile(privMutPath, []byte(privMutSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "check", privMutPath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("Attack #9a: expected compile error mutating private v.len, got success:\n%s", string(out))
	} else if !strings.Contains(string(out), "private struct field") {
		t.Fatalf("Attack #9a: expected private field diagnostic, got:\n%s", string(out))
	}

	// Attack #9b: construct VecI64 directly with forged ptr/len from outside std.alloc.vec
	privLitSrc := `import std.alloc.vec { * }
fn main() -> i32 {
    let v = unsafe { VecI64 { ptr: 0 as *mut i64, len: 100, cap: 100 } }
    let _ = vec_i64_len(v)
    return 0
}
`
	privLitPath := filepath.Join(dir, "attack9_lit.pill")
	if err := os.WriteFile(privLitPath, []byte(privLitSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmd2 := exec.Command(pillc, "check", privLitPath)
	cmd2.Dir = root
	if out, err := cmd2.CombinedOutput(); err == nil {
		t.Fatalf("Attack #9b: expected compile error constructing private VecI64 fields, got success:\n%s", string(out))
	} else if !strings.Contains(string(out), "private struct field") {
		t.Fatalf("Attack #9b: expected private field diagnostic, got:\n%s", string(out))
	}

	// Attack #2 (OOB write via vec_i64_set) and Attack #12 (allocation overflow) on Win & Linux
	rtCases := []struct {
		name       string
		src        string
		wantStderr string
	}{
		{
			name: "attack2_vec_oob_set",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 11)
    vec_i64_set(inout v, 5, 99)
    vec_i64_free(sink v)
    return 0
}
`,
			wantStderr: "VecI64 index out of bounds",
		},
		{
			name: "attack12_vec_alloc_overflow",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(0x2000000000000000)
    vec_i64_free(sink v)
    return 0
}
`,
			wantStderr: "allocation size overflow",
		},
	}

	for _, tc := range rtCases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			winBin := filepath.Join(dir, tc.name+"_win.exe")
			buildWin := exec.Command(pillc, "build", srcPath, "-o", winBin)
			buildWin.Dir = root
			if out, err := buildWin.CombinedOutput(); err != nil {
				t.Fatalf("build Windows %s failed: %v\n%s", tc.name, err, string(out))
			}
			runWin := exec.Command(winBin)
			var wOut, wErr bytes.Buffer
			runWin.Stdout = &wOut
			runWin.Stderr = &wErr
			err := runWin.Run()
			code := 0
			if err != nil {
				var exitErr *exec.ExitError
				if errors.As(err, &exitErr) {
					code = exitErr.ExitCode()
				} else {
					t.Fatalf("run Windows %s error: %v", tc.name, err)
				}
			}
			if code != 101 || !strings.Contains(wErr.String(), tc.wantStderr) {
				t.Fatalf("Windows %s: code=%d stderr=%q, want 101 + %q", tc.name, code, wErr.String(), tc.wantStderr)
			}

			if _, err := exec.LookPath("wsl"); err == nil {
				linBin := filepath.Join(dir, tc.name+"_lin")
				buildLin := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", linBin)
				buildLin.Dir = root
				if out, err := buildLin.CombinedOutput(); err != nil {
					t.Fatalf("build Linux %s failed: %v\n%s", tc.name, err, string(out))
				}
				wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(linBin, "\\", "/")).Output()
				if err == nil {
					wslBin := strings.TrimSpace(string(wslBinBytes))
					script := "f=$(mktemp)\ncp '" + wslBin + "' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\nexit $rc\n"
					runLin := exec.Command("wsl", "bash", "-s")
					runLin.Stdin = strings.NewReader(script)
					var lOut, lErr bytes.Buffer
					runLin.Stdout = &lOut
					runLin.Stderr = &lErr
					lerr := runLin.Run()
					lcode := 0
					if lerr != nil {
						var exitErr *exec.ExitError
						if errors.As(lerr, &exitErr) {
							lcode = exitErr.ExitCode()
						} else {
							t.Fatalf("run Linux %s error: %v", tc.name, lerr)
						}
					}
					if lcode != 101 || !strings.Contains(lErr.String(), tc.wantStderr) {
						t.Fatalf("Linux %s: code=%d stderr=%q, want 101 + %q", tc.name, lcode, lErr.String(), tc.wantStderr)
					}
				}
			}
		})
	}
}

func runPillcCheck(t *testing.T, pillc, root, srcPath string) (string, error) {
	t.Helper()
	cmd := exec.Command(pillc, "check", srcPath)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func runBinWinInDir(t *testing.T, pillc, root, srcPath, binPath string) (int, string, string) {
	t.Helper()
	b := exec.Command(pillc, "build", srcPath, "-o", binPath)
	b.Dir = root
	if out, err := b.CombinedOutput(); err != nil {
		t.Fatalf("build Windows binary failed: %v\n%s", err, string(out))
	}
	cmd := exec.Command(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run Windows binary failed unexpectedly: %v", err)
		}
	}
	return code, stdout.String(), stderr.String()
}

func runBinLinuxInDir(t *testing.T, pillc, root, srcPath, binPath string) (int, string, string, bool) {
	t.Helper()
	if _, err := exec.LookPath("wsl"); err != nil {
		return 0, "", "", false
	}
	b := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", binPath)
	b.Dir = root
	if out, err := b.CombinedOutput(); err != nil {
		t.Fatalf("build Linux binary failed: %v\n%s", err, string(out))
	}
	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(binPath, "\\", "/")).Output()
	if err != nil {
		return 0, "", "", false
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))
	script := "f=$(mktemp)\ncp '" + wslBin + "' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\nexit $rc\n"
	cmd := exec.Command("wsl", "bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err = cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run Linux binary failed unexpectedly: %v", err)
		}
	}
	return code, stdout.String(), stderr.String(), true
}

// TestStage1BceSoundnessWinAndLinux verifies the two BCE soundness fixes:
//  1. Reassigning an index variable invalidates cached same-block bounds checks.
//  2. Signed narrow counter wrap-around (i32 2147483647 + 1 -> -2147483648) is NOT eliminated.
func TestStage1BceSoundnessWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	cases := []struct {
		name       string
		src        string
		wantStderr []string
	}{
		{
			name: "reassign_index_after_check",
			src: `@noinline
fn bad_read(s: [u8], i0: usize) -> u8 {
    var i = i0
    let _a = s[i]
    i = 999999
    return s[i]
}
fn main() -> i32 {
    return i32(bad_read("abcd", 0))
}
`,
			wantStderr: []string{"index=999999", "len=4"},
		},
		{
			name: "signed_i32_wrap_counter",
			src: `@noinline
fn bad_wrap(s: [u8], start: i32) -> u8 {
    var i: i32 = start
    i += 1
    if i < 4 {
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_wrap("abcd", 2147483647))
}
`,
			wantStderr: []string{"index=-2147483648", "len=4"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := runBinWin(t, pillc, srcPath, filepath.Join(dir, tc.name+"_win.exe"))
			if code != 101 {
				t.Fatalf("Windows %s: exit=%d want 101 (stderr=%q)", tc.name, code, stderr)
			}
			for _, w := range tc.wantStderr {
				if !strings.Contains(stderr, w) {
					t.Errorf("Windows %s: stderr %q missing %q", tc.name, stderr, w)
				}
			}
			lcode, _, lstderr, ran := runBinLinux(t, pillc, srcPath, filepath.Join(dir, tc.name+"_lin"))
			if ran {
				if lcode != 101 {
					t.Fatalf("Linux %s: exit=%d want 101 (stderr=%q)", tc.name, lcode, lstderr)
				}
				for _, w := range tc.wantStderr {
					if !strings.Contains(lstderr, w) {
						t.Errorf("Linux %s: stderr %q missing %q", tc.name, lstderr, w)
					}
				}
			}
		})
	}
}

// TestPhase2DomtreeBceSoundnessWinAndLinux verifies dominator-tree bounds-check elimination
// removes provably redundant checks while keeping every unsafe/wrapping/mutated case
// panicking with exit code 101 on both Windows and Linux.
func TestPhase2DomtreeBceSoundnessWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	extractFn := func(mirText, name string) string {
		marker := "fn @" + name
		idx := strings.Index(mirText, marker)
		if idx < 0 {
			t.Fatalf("%s missing in MIR dump:\n%s", marker, mirText)
		}
		body := mirText[idx:]
		if nextFn := strings.Index(body[1:], "\nfn @"); nextFn >= 0 {
			body = body[:nextFn+1]
		}
		return body
	}

	posSrc := `@noinline
fn sink_val(x: usize) -> usize {
    return x
}

@noinline
fn pos_scan_crlf(raw: [u8]) -> i64 {
    let n = raw.len
    var i: usize = 0
    while i + 1 < n {
        if raw[i] == 13 and raw[i + 1] == 10 {
            break
        }
        i += 1
    }
    return i64(i)
}

@noinline
fn pos_early_exit(s: [u8], i: usize) -> u8 {
    if i >= s.len { return 0 }
    return s[i]
}

@noinline
fn pos_diamond(s: [u8], i: usize, flag: bool) -> i64 {
    var bonus: i64 = 0
    if i < s.len {
        if flag {
            bonus = 10
        } else {
            bonus = 20
        }
        return bonus + i64(s[i])
    }
    return 0
}

@noinline
fn pos_nested_loop(outer: [u8], reps: i32) -> i64 {
    var acc: i64 = 0
    var i: usize = 0
    while i < outer.len {
        var k: i32 = 0
        while k < reps {
            acc += i64(outer[i])
            k += 1
        }
        i += 1
    }
    return acc
}

@noinline
fn pos_subslice_loop(raw: [u8]) -> i64 {
    let sub = raw[1..raw.len]
    let n = sub.len
    var i: usize = 0
    var acc: i64 = 0
    while i < n {
        acc += i64(sub[i])
        i += 1
    }
    return acc
}

@noinline
fn pos_call_between(s: [u8], i: usize) -> u8 {
    if i < s.len {
        let _x = sink_val(i)
        return s[i]
    }
    return 0
}

fn main() -> i32 {
    if pos_scan_crlf("abc\r\ndef") != 3 { return 1 }
    if pos_early_exit("abcd", 2) != 99 { return 2 }
    if pos_early_exit("abcd", 9) != 0 { return 3 }
    if pos_diamond("abcd", 1, true) != 108 { return 4 }
    if pos_diamond("abcd", 1, false) != 118 { return 5 }
    if pos_nested_loop("abc", 3) != 882 { return 6 }
    if pos_subslice_loop("abcd") != 297 { return 7 }
    if pos_call_between("abcd", 3) != 100 { return 8 }
    return 0
}
`
	posPath := filepath.Join(dir, "bce_pos.pill")
	if err := os.WriteFile(posPath, []byte(posSrc), 0644); err != nil {
		t.Fatal(err)
	}
	mirOut, err := exec.Command(pillc, "mir", posPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir dump failed: %v\n%s", err, string(mirOut))
	}
	mirText := string(mirOut)
	for _, fn := range []string{"pos_scan_crlf", "pos_early_exit", "pos_diamond", "pos_nested_loop", "pos_call_between"} {
		body := extractFn(mirText, fn)
		if strings.Contains(body, "bounds_check") {
			t.Fatalf("expected 0 bounds_check in %s, got:\n%s", fn, body)
		}
	}
	subBody := extractFn(mirText, "pos_subslice_loop")
	if bb1 := strings.Index(subBody, "  bb1:"); bb1 >= 0 {
		if strings.Contains(subBody[bb1:], "bounds_check") {
			t.Fatalf("expected 0 bounds_check inside pos_subslice_loop loop blocks, got:\n%s", subBody)
		}
	}
	if code, _, stderr := runBinWin(t, pillc, posPath, filepath.Join(dir, "bce_pos_win.exe")); code != 0 {
		t.Fatalf("Windows bce_pos failed: exit=%d stderr=%q", code, stderr)
	}
	if lcode, _, lstderr, ran := runBinLinux(t, pillc, posPath, filepath.Join(dir, "bce_pos_lin")); ran && lcode != 0 {
		t.Fatalf("Linux bce_pos failed: exit=%d stderr=%q", lcode, lstderr)
	}

	negCases := []struct {
		name string
		src  string
	}{
		{
			name: "u64_max_add_wrap",
			src: `@noinline
fn bad_u64_wrap(s: [u8], i0: usize) -> u8 {
    var i = i0
    if i + 1 < s.len {
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_u64_wrap("abcd", 0xFFFFFFFFFFFFFFFF))
}
`,
		},
		{
			name: "u64_const_max_wrap",
			src: `@noinline
fn bad_const_wrap(s: [u8]) -> u8 {
    var i: usize = 0xFFFFFFFFFFFFFFFF
    if i + 1 < s.len {
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_const_wrap("abcd"))
}
`,
		},
		{
			name: "u64_sub_underflow_wrap",
			src: `@noinline
fn bad_sub_wrap(s: [u8]) -> u8 {
    var i: usize = 0
    i -= 1
    if i + 1 < s.len {
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_sub_wrap("abcd"))
}
`,
		},
		{
			name: "diamond_side_mutate",
			src: `@noinline
fn bad_diamond(s: [u8], cond: bool) -> u8 {
    var i: usize = 0
    if i < s.len {
        if cond {
            i = 999999
        }
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_diamond("abcd", true))
}
`,
		},
		{
			name: "inner_loop_backedge_mutate",
			src: `@noinline
fn bad_loop_mutate(s: [u8]) -> i64 {
    var i: usize = 0
    var acc: i64 = 0
    if i < s.len {
        var k: i32 = 0
        while k < 10 {
            acc += i64(s[i])
            i += 1
            k += 1
        }
    }
    return acc
}
fn main() -> i32 {
    return i32(bad_loop_mutate("abcd"))
}
`,
		},
		{
			name: "snapshot_alias_trap",
			src: `@noinline
fn bad_snapshot(s: [u8]) -> u8 {
    var i: usize = 0
    let saved = i
    if saved < s.len {
        i = 999999
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_snapshot("abcd"))
}
`,
		},
		{
			name: "wrong_branch_polarity",
			src: `@noinline
fn bad_polarity(s: [u8], i: usize) -> u8 {
    if i < s.len {
        return 0
    }
    return s[i]
}
fn main() -> i32 {
    return i32(bad_polarity("abcd", 4))
}
`,
		},
		{
			name: "escaped_index_call_mutate",
			src: `@noinline
fn bump(x: inout usize) {
    x = 999999
}
@noinline
fn bad_escaped_call(s: [u8]) -> u8 {
    var i: usize = 0
    if i < s.len {
        bump(inout i)
        return s[i]
    }
    return 0
}
fn main() -> i32 {
    return i32(bad_escaped_call("abcd"))
}
`,
		},
	}

	for _, tc := range negCases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			code, _, stderr := runBinWin(t, pillc, srcPath, filepath.Join(dir, tc.name+"_win.exe"))
			if code != 101 {
				t.Fatalf("Windows %s: exit=%d want 101 (stderr=%q)", tc.name, code, stderr)
			}
			lcode, _, lstderr, ran := runBinLinux(t, pillc, srcPath, filepath.Join(dir, tc.name+"_lin"))
			if ran && lcode != 101 {
				t.Fatalf("Linux %s: exit=%d want 101 (stderr=%q)", tc.name, lcode, lstderr)
			}
		})
	}
}

// TestStage1UseAfterFreeDoubleFreeAndAliasRejected verifies Stage 1 Attacks #4 and #5:
// affine ownership for VecI64, HashMapI64, Arena, and FsBytes blocks use-after-free,
// double-free, implicit aliasing, stealing from borrowed params, and mode mismatches.
func TestStage1UseAfterFreeDoubleFreeAndAliasRejected(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	cases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "vec_uaf",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_free(sink v)
    let _ = vec_i64_get(v, 0)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "vec_double_free",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_free(sink v)
    vec_i64_free(sink v)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "vec_alias_uaf",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    let v = vec_i64_new(4)
    let v2 = v
    vec_i64_free(sink v)
    let _ = vec_i64_get(v2, 0)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "vec_steal_let_param",
			src: `import std.alloc.vec { * }
fn steal(v: let VecI64) {
    vec_i64_free(sink v)
}
fn main() -> i32 { return 0 }
`,
			wantErr: "cannot move owned value out of borrowed parameter",
		},
		{
			name: "vec_steal_inout_param",
			src: `import std.alloc.vec { * }
fn steal(v: inout VecI64) {
    vec_i64_free(sink v)
}
fn main() -> i32 { return 0 }
`,
			wantErr: "cannot move owned value out of borrowed parameter",
		},
		{
			name: "vec_free_in_if",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    if true {
        vec_i64_free(sink v)
    }
    let _ = vec_i64_get(v, 0)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "vec_free_in_while",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    var k: i32 = 0
    while k < 2 {
        vec_i64_free(sink v)
        k += 1
    }
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "vec_inout_to_sink_mismatch",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_free(inout v)
    return 0
}
`,
			wantErr: "cannot pass 'inout' argument to 'sink' parameter",
		},
		{
			name: "hashmap_uaf",
			src: `import std.alloc.hashmap { * }
fn main() -> i32 {
    var m = map_i64_new(8)
    map_i64_free(sink m)
    let _ = map_i64_get(m, 1, 0)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "hashmap_double_free",
			src: `import std.alloc.hashmap { * }
fn main() -> i32 {
    var m = map_i64_new(8)
    map_i64_free(sink m)
    map_i64_free(sink m)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "arena_uaf",
			src: `import std.core.arena { * }
fn main() -> i32 {
    var a = arena_new(64)
    arena_destroy(sink a)
    let _ = arena_used(a)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "arena_double_free",
			src: `import std.core.arena { * }
fn main() -> i32 {
    var a = arena_new(64)
    arena_destroy(sink a)
    arena_destroy(sink a)
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "fs_uaf",
			src: `import std.core.fs { * }
fn main() -> i32 {
    var f = fs_read_file("missing")
    fs_free_bytes(sink f)
    let _ = f.data.len
    return 0
}
`,
			wantErr: "use of moved value",
		},
		{
			name: "fs_double_free",
			src: `import std.core.fs { * }
fn main() -> i32 {
    var f = fs_read_file("missing")
    fs_free_bytes(sink f)
    fs_free_bytes(sink f)
    return 0
}
`,
			wantErr: "use of moved value",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			out, err := runPillcCheck(t, pillc, root, srcPath)
			if err == nil {
				t.Fatalf("%s: expected compile error %q, got success:\n%s", tc.name, tc.wantErr, out)
			}
			if !strings.Contains(out, tc.wantErr) {
				t.Fatalf("%s: expected %q, got:\n%s", tc.name, tc.wantErr, out)
			}
		})
	}
}

// TestStage1ViewInvalidationAndEscapeRejected verifies Stage 1 Attacks #6 and #7:
// views cannot be used after their owned source is mutated/freed, cannot return referencing
// locals (including inside structs), and cannot be stored in longer-lived outer bindings.
func TestStage1ViewInvalidationAndEscapeRejected(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	rejectCases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "attack6_vec_push_invalidates_slice",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 10)
    let sl = vec_i64_as_slice(v)
    vec_i64_push(inout v, 99)
    let x = sl[0]
    vec_i64_free(sink v)
    return i32(x)
}
`,
			wantErr: "cannot use view 'sl' after its source 'v'",
		},
		{
			name: "attack6_vec_free_invalidates_slice",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 10)
    let sl = vec_i64_as_slice(v)
    vec_i64_free(sink v)
    return i32(sl[0])
}
`,
			wantErr: "cannot use view 'sl' after its source 'v'",
		},
		{
			name: "attack6_fs_free_invalidates_http_req",
			src: `import std.core.fs { * }
import std.http.http { * }
fn main() -> i32 {
    var fb = fs_read_file("missing")
    let req = http_parse_request(fb.data)
    fs_free_bytes(sink fb)
    return i32(req.path[0])
}
`,
			wantErr: "cannot use view 'req' after its source 'fb'",
		},
		{
			name: "attack7_return_local_vec_slice",
			src: `import std.alloc.vec { * }
fn bad() -> [i64] {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 1)
    return vec_i64_as_slice(v)
}
fn main() -> i32 {
    let _ = bad()
    return 0
}
`,
			wantErr: "cannot return view referencing local variable",
		},
		{
			name: "attack7_return_holder_struct_local_slice",
			src: `import std.alloc.vec { * }
struct Holder { s: [i64] }
fn bad() -> Holder {
    var v = vec_i64_new(4)
    return Holder { s: vec_i64_as_slice(v) }
}
fn main() -> i32 {
    let _ = bad()
    return 0
}
`,
			wantErr: "cannot return view referencing local variable",
		},
		{
			name: "attack7_store_inner_view_in_outer",
			src: `import std.alloc.vec { * }
fn main() -> i32 {
    var v0 = vec_i64_new(4)
    var out = vec_i64_as_slice(v0)
    if true {
        var inner = vec_i64_new(4)
        out = vec_i64_as_slice(inner)
        vec_i64_free(sink inner)
    }
    vec_i64_free(sink v0)
    return 0
}
`,
			wantErr: "cannot store view into longer-lived binding",
		},
	}

	for _, tc := range rejectCases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			out, err := runPillcCheck(t, pillc, root, srcPath)
			if err == nil {
				t.Fatalf("%s: expected compile error %q, got success:\n%s", tc.name, tc.wantErr, out)
			}
			if !strings.Contains(out, tc.wantErr) {
				t.Fatalf("%s: expected %q, got:\n%s", tc.name, tc.wantErr, out)
			}
		})
	}

	// Positive NLL + parameter-view + static-slice test on Windows and Linux
	okSrc := `import std.alloc.vec { * }
import std.http.http { * }

fn parse_from_param(raw: [u8]) -> HttpRequest {
    return http_parse_request(raw)
}

fn static_greeting() -> [u8] {
    return "hello"
}

fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 11)
    vec_i64_push(inout v, 31)
    let sl = vec_i64_as_slice(v)
    let sum = sl[0] + sl[1]
    // NLL: view sl is dead after sum, so mutating and freeing v is valid.
    vec_i64_push(inout v, 99)
    vec_i64_free(sink v)
    if sum != 42 { return 1 }

    let req = parse_from_param("GET /ok HTTP/1.1\r\n\r\n")
    if not req.ok or req.path.len != 3 { return 2 }
    if static_greeting().len != 5 { return 3 }
    return 0
}
`
	okPath := filepath.Join(dir, "view_ok.pill")
	if err := os.WriteFile(okPath, []byte(okSrc), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, werr := runBinWinInDir(t, pillc, root, okPath, filepath.Join(dir, "view_ok_win.exe"))
	if wcode != 0 {
		t.Fatalf("Windows view_ok failed: code=%d stderr=%q", wcode, werr)
	}
	lcode, _, lerr, ran := runBinLinuxInDir(t, pillc, root, okPath, filepath.Join(dir, "view_ok_lin"))
	if ran && lcode != 0 {
		t.Fatalf("Linux view_ok failed: code=%d stderr=%q", lcode, lerr)
	}
}

// TestStage1LocalPointerEscapeHardened verifies Attack #3 indirect escape paths are rejected.
func TestStage1LocalPointerEscapeHardened(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	cases := []struct {
		name    string
		src     string
		wantErr string
	}{
		{
			name: "return_struct_with_local_ptr",
			src: `struct Wrap { p: *i64 }
fn bad() -> Wrap {
    let x: i64 = 7
    return Wrap { p: &x }
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
			wantErr: "cannot return pointer to local variable",
		},
		{
			name: "return_make_slice_of_local",
			src: `fn bad() -> [i64] {
    let x: i64 = 7
    return unsafe { make_slice(&x, 1) }
}
fn main() -> i32 { let _ = bad(); return 0 }
`,
			wantErr: "cannot return pointer to local variable",
		},
		{
			name: "store_local_ptr_in_inout_param",
			src: `struct Wrap { p: *i64 }
fn bad(w: inout Wrap) {
    let x: i64 = 7
    w.p = &x
}
fn main() -> i32 { return 0 }
`,
			wantErr: "cannot store pointer to local variable into parameter",
		},
		{
			name: "assign_inner_local_ptr_to_outer",
			src: `fn main() -> i32 {
    var p: *i64 = unsafe { 0 as *i64 }
    if true {
        let x: i64 = 9
        p = &x
    }
    let _ = p
    return 0
}
`,
			wantErr: "cannot assign pointer to inner-scope local variable to outer-scope binding",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			out, err := runPillcCheck(t, pillc, root, srcPath)
			if err == nil {
				t.Fatalf("%s: expected compile error %q, got success:\n%s", tc.name, tc.wantErr, out)
			}
			if !strings.Contains(out, tc.wantErr) {
				t.Fatalf("%s: expected %q, got:\n%s", tc.name, tc.wantErr, out)
			}
		})
	}
}

// TestStage1ContainerPrivateAndOverflowHardened verifies private fields on HashMapI64, Arena,
// HandlePoolI64, RingBufI64, and FsBytes, plus overflow checks and Linux parity.
func TestStage1ContainerPrivateAndOverflowHardened(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	privCases := []struct {
		name string
		src  string
	}{
		{"hashmap_priv_cap", `import std.alloc.hashmap { * }
fn main() -> i32 { var m = map_i64_new(8); m.cap = 0; map_i64_free(sink m); return 0 }`},
		{"arena_priv_offset", `import std.core.arena { * }
fn main() -> i32 { var a = arena_new(64); a.offset = 999; arena_destroy(sink a); return 0 }`},
		{"pool_priv_len", `import std.core.arena { * }
fn main() -> i32 { var p = pool_i64_new(16); p.len = 999; pool_i64_destroy(sink p); return 0 }`},
		{"ringbuf_priv_len", `import std.ds.ringbuf { * }
fn main() -> i32 { var rb = ring_new(unsafe { 0 as *mut i64 }, 4); let _ = rb.len; return 0 }`},
		{"fs_priv_cap", `import std.core.fs { * }
fn main() -> i32 { var f = fs_read_file("missing"); f.cap = 999; fs_free_bytes(sink f); return 0 }`},
	}

	for _, tc := range privCases {
		t.Run(tc.name, func(t *testing.T) {
			srcPath := filepath.Join(dir, tc.name+".pill")
			if err := os.WriteFile(srcPath, []byte(tc.src), 0644); err != nil {
				t.Fatal(err)
			}
			out, err := runPillcCheck(t, pillc, root, srcPath)
			if err == nil || !strings.Contains(out, "private struct field") {
				t.Fatalf("%s: expected private struct field error, err=%v out=%s", tc.name, err, out)
			}
		})
	}

	// Overflow panic for map_i64_new
	mapOvfPath := filepath.Join(dir, "map_ovf.pill")
	mapOvfSrc := `import std.alloc.hashmap { * }
fn main() -> i32 {
    var m = map_i64_new(0x4000000000000000)
    map_i64_free(sink m)
    return 0
}
`
	if err := os.WriteFile(mapOvfPath, []byte(mapOvfSrc), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, werr := runBinWinInDir(t, pillc, root, mapOvfPath, filepath.Join(dir, "map_ovf_win.exe"))
	if wcode != 101 || !strings.Contains(werr, "allocation size overflow") {
		t.Fatalf("Windows map_ovf: code=%d stderr=%q", wcode, werr)
	}
	lcode, _, lerr, ran := runBinLinuxInDir(t, pillc, root, mapOvfPath, filepath.Join(dir, "map_ovf_lin"))
	if ran && (lcode != 101 || !strings.Contains(lerr, "allocation size overflow")) {
		t.Fatalf("Linux map_ovf: code=%d stderr=%q", lcode, lerr)
	}

	// Positive cross-platform HashMapI64 + Arena + HandlePoolI64 + arena overflow check
	okPath := filepath.Join(dir, "containers_ok.pill")
	okSrc := `import std.alloc.hashmap { * }
import std.core.arena { * }
fn main() -> i32 {
    var m = map_i64_new(8)
    map_i64_set(inout m, 7, 42)
    if map_i64_len(m) != 1 or map_i64_get(m, 7, -1) != 42 { return 1 }
    map_i64_free(sink m)

    var a = arena_new(128)
    let bad_p = arena_alloc_aligned(inout a, 0xFFFFFFFFFFFFFFF0, 16)
    if (bad_p as usize) != 0 { return 2 }
    let good_p = arena_alloc_aligned(inout a, 32, 16)
    if (good_p as usize) == 0 { return 3 }
    if arena_used(a) != 32 or arena_cap(a) != 128 { return 4 }
    arena_destroy(sink a)

    var p = pool_i64_new(16)
    let h = pool_i64_insert(inout p, 99)
    if pool_i64_len(p) != 1 or pool_i64_get(p, h) != 99 { return 5 }
    pool_i64_destroy(sink p)
    return 0
}
`
	if err := os.WriteFile(okPath, []byte(okSrc), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, werr = runBinWinInDir(t, pillc, root, okPath, filepath.Join(dir, "containers_ok_win.exe"))
	if wcode != 0 {
		t.Fatalf("Windows containers_ok failed: code=%d stderr=%q", wcode, werr)
	}
	lcode, _, lerr, ran = runBinLinuxInDir(t, pillc, root, okPath, filepath.Join(dir, "containers_ok_lin"))
	if ran && lcode != 0 {
		t.Fatalf("Linux containers_ok failed: code=%d stderr=%q", lcode, lerr)
	}
}

// TestStage1StackOverflowAndLargeFrameWinAndLinux verifies Attack #11 (unbounded recursion
// stops with a non-zero fault) and descending 4 KB stack probing on >= 8 KB frames on both OSes.
func TestStage1StackOverflowAndLargeFrameWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	// 1. Infinite recursion must terminate abnormally (non-zero)
	boomSrc := `@noinline
fn boom(x: i64) -> i64 {
    return boom(x + 1) + 1
}
fn main() -> i32 {
    return i32(boom(0))
}
`
	boomPath := filepath.Join(dir, "boom.pill")
	if err := os.WriteFile(boomPath, []byte(boomSrc), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, _ := runBinWin(t, pillc, boomPath, filepath.Join(dir, "boom_win.exe"))
	if wcode == 0 {
		t.Fatalf("Windows infinite recursion unexpectedly exited 0")
	}
	lcode, _, _, ran := runBinLinux(t, pillc, boomPath, filepath.Join(dir, "boom_lin"))
	if ran && lcode == 0 {
		t.Fatalf("Linux infinite recursion unexpectedly exited 0")
	}

	// 2. Large >= 8192-byte stack frame triggering __chkstk probing on Windows AND Linux
	bigSrc := `struct B128 {
    a0: i64, a1: i64, a2: i64, a3: i64, a4: i64, a5: i64, a6: i64, a7: i64,
    a8: i64, a9: i64, a10: i64, a11: i64, a12: i64, a13: i64, a14: i64, a15: i64,
}
struct B1024 {
    b0: B128, b1: B128, b2: B128, b3: B128, b4: B128, b5: B128, b6: B128, b7: B128,
}
struct B8192 {
    c0: B1024, c1: B1024, c2: B1024, c3: B1024, c4: B1024, c5: B1024, c6: B1024, c7: B1024,
}
@noinline
fn touch_big(b: inout B8192, v: i64) -> i64 {
    b.c0.b0.a0 = v
    b.c7.b7.a15 = v * 3
    return b.c0.b0.a0 + b.c7.b7.a15
}
@noinline
fn use_large_frame(v: i64) -> i64 {
    let z = B128 { a0: 0, a1: 0, a2: 0, a3: 0, a4: 0, a5: 0, a6: 0, a7: 0, a8: 0, a9: 0, a10: 0, a11: 0, a12: 0, a13: 0, a14: 0, a15: 0 }
    let k = B1024 { b0: z, b1: z, b2: z, b3: z, b4: z, b5: z, b6: z, b7: z }
    var big = B8192 { c0: k, c1: k, c2: k, c3: k, c4: k, c5: k, c6: k, c7: k }
    return touch_big(inout big, v)
}
fn main() -> i32 {
    if use_large_frame(11) != 44 { return 1 }
    return 0
}
`
	bigPath := filepath.Join(dir, "big_frame.pill")
	if err := os.WriteFile(bigPath, []byte(bigSrc), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, werr := runBinWin(t, pillc, bigPath, filepath.Join(dir, "big_frame_win.exe"))
	if wcode != 0 {
		t.Fatalf("Windows large stack frame failed: code=%d stderr=%q", wcode, werr)
	}
	lcode, _, lerr, ran := runBinLinux(t, pillc, bigPath, filepath.Join(dir, "big_frame_lin"))
	if ran && lcode != 0 {
		t.Fatalf("Linux large stack frame failed: code=%d stderr=%q", lcode, lerr)
	}
}

// TestStage1BinaryHardeningWinAndLinux verifies PE32+ ASLR/DEP/NO_SEH and ELF64 static PIE/W^X/NX.
func TestStage1BinaryHardeningWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	// 1. Windows PE32+ hardening checks
	winSrc := filepath.Join(dir, "pe_hard.pill")
	winExe := filepath.Join(dir, "pe_hard.exe")
	if err := os.WriteFile(winSrc, []byte("fn main() -> i32 { return 0 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	code, _, stderr := runBinWin(t, pillc, winSrc, winExe)
	if code != 0 {
		t.Fatalf("Windows pe_hard failed: code=%d stderr=%q", code, stderr)
	}
	pf, err := pe.Open(winExe)
	if err != nil {
		t.Fatalf("pe.Open failed: %v", err)
	}
	oh, ok := pf.OptionalHeader.(*pe.OptionalHeader64)
	pf.Close()
	if !ok {
		t.Fatalf("expected PE32+ OptionalHeader64")
	}
	const wantFlags uint16 = 0x0020 | 0x0040 | 0x0100 | 0x0400 // HIGH_ENTROPY_VA | DYNAMIC_BASE | NX_COMPAT | NO_SEH
	if (oh.DllCharacteristics & wantFlags) != wantFlags {
		t.Fatalf("DllCharacteristics=0x%x missing required hardening flags 0x%x", oh.DllCharacteristics, wantFlags)
	}
	if oh.DataDirectory[5].Size == 0 {
		t.Fatalf("expected non-empty DataDirectory[5] (.reloc) for ASLR")
	}
	pf2, err := pe.Open(winExe)
	if err != nil {
		t.Fatal(err)
	}
	defer pf2.Close()
	hasReloc := false
	for _, s := range pf2.Sections {
		if (s.Characteristics&0x80000000) != 0 && (s.Characteristics&0x20000000) != 0 {
			t.Fatalf("PE section %q is W|X (0x%x)", s.Name, s.Characteristics)
		}
		if s.Name == ".reloc" {
			hasReloc = true
			if (s.Characteristics&0x02000000) == 0 || (s.Characteristics&0xA0000000) != 0 {
				t.Fatalf(".reloc section flags unexpected: 0x%x", s.Characteristics)
			}
		}
	}
	if !hasReloc {
		t.Fatalf("missing .reloc section in PE32+ executable")
	}

	// 2. Linux ELF64 PIE + strict W^X + PT_GNU_STACK NX + live /proc/self/maps ASLR check
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available")
	}
	linSrc := filepath.Join(dir, "elf_hard.pill")
	linBin := filepath.Join(dir, "elf_hard")
	mapsSrc := `extern "C" fn open(path: *u8, flags: i32, mode: i32) -> i32
extern "C" fn read(fd: i32, buf: *mut u8, len: usize) -> i64
extern "C" fn write(fd: i32, buf: *u8, len: usize) -> i64
extern "C" fn close(fd: i32) -> i32
extern "C" fn mmap(addr: i64, len: u64, prot: i32, flags: i32, fd: i32, off: i64) -> *mut u8
extern "C" fn munmap(addr: *mut u8, len: u64) -> i32

fn main() -> i32 {
    unsafe {
        let heap = mmap(0, 4096, 3, 34, -1, 0)
        if (heap as usize) == 0 or i64(heap as usize) < 0 { return 1 }
        let buf = mmap(0, 16384, 3, 34, -1, 0)
        if (buf as usize) == 0 or i64(buf as usize) < 0 { return 2 }
        let p = "/proc/self/maps\x00"
        let fd = open(p.ptr, 0, 0)
        if fd < 0 { return 3 }
        let n = read(fd, buf, 16384)
        close(fd)
        if n > 0 { write(1, buf as *u8, usize(n)) }
        munmap(buf, 16384)
        munmap(heap, 4096)
        return 0
    }
}
`
	if err := os.WriteFile(linSrc, []byte(mapsSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", "--target=linux", linSrc, "-o", linBin).CombinedOutput(); err != nil {
		t.Fatalf("build Linux elf_hard failed: %v\n%s", err, string(out))
	}
	ef, err := elf.Open(linBin)
	if err != nil {
		t.Fatalf("elf.Open failed: %v", err)
	}
	defer ef.Close()
	if ef.Type != elf.ET_DYN {
		t.Fatalf("expected ET_DYN (static PIE), got %v", ef.Type)
	}
	hasGnuStack := false
	hasRoHdr := false
	for _, pr := range ef.Progs {
		if pr.Type == elf.PT_LOAD {
			if (pr.Flags&elf.PF_W) != 0 && (pr.Flags&elf.PF_X) != 0 {
				t.Fatalf("ELF PT_LOAD is W|X: %+v", pr)
			}
			if pr.Vaddr == 0 && pr.Flags == elf.PF_R {
				hasRoHdr = true
			}
		}
		if pr.Type == elf.ProgType(0x6474e551) && pr.Flags == (elf.PF_R|elf.PF_W) {
			hasGnuStack = true
		}
	}
	if !hasRoHdr {
		t.Fatalf("expected read-only ELF header PT_LOAD segment at vaddr 0")
	}
	if !hasGnuStack {
		t.Fatalf("expected PT_GNU_STACK (PF_R|PF_W) segment")
	}

	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(linBin, "\\", "/")).Output()
	if err != nil {
		t.Skip("wslpath failed")
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))
	runMaps := func() string {
		script := "f=$(mktemp)\ncp '" + wslBin + "' \"$f\"\nchmod +x \"$f\"\n\"$f\"\nrc=$?\nrm -f \"$f\"\nexit $rc\n"
		cmd := exec.Command("wsl", "bash", "-s")
		cmd.Stdin = strings.NewReader(script)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("run elf_hard failed: %v\n%s", err, string(out))
		}
		return string(out)
	}
	maps1 := runMaps()
	maps2 := runMaps()
	firstBase := func(m string) string {
		for _, ln := range strings.Split(m, "\n") {
			if strings.Contains(ln, "r--p") {
				return strings.SplitN(ln, "-", 2)[0]
			}
		}
		return ""
	}
	b1 := firstBase(maps1)
	b2 := firstBase(maps2)
	if b1 == "" || b2 == "" || b1 == b2 {
		t.Fatalf("expected live Linux PIE ASLR across runs, got base1=%q base2=%q\nmaps1:\n%s", b1, b2, maps1)
	}
	foundStack := false
	for _, ln := range strings.Split(maps1, "\n") {
		if strings.Contains(ln, "[stack]") {
			foundStack = true
			if !strings.Contains(ln, " rw-p ") {
				t.Fatalf("expected [stack] to be rw-p (NX), got: %s", ln)
			}
		}
		if strings.Contains(ln, "rwxp") {
			t.Fatalf("found RWX mapping in /proc/self/maps: %s", ln)
		}
	}
	if !foundStack {
		t.Fatalf("missing [stack] in /proc/self/maps:\n%s", maps1)
	}
}

// TestStage1AutomaticDropWinAndLinux verifies RAII @drop across normal exit, early return,
// break, continue, `?` error propagation, reassignment, conditional move (hidden drop flag),
// composite struct reverse-declaration field drop order, and stdlib containers on Win & Linux.
func TestStage1AutomaticDropWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `import std.alloc.vec { * }
import std.alloc.hashmap { * }
import std.core.arena { * }

enum Res {
    Ok(i64),
    Err(i64),
}

struct Guard {
    log: *mut i64,
    cnt: *mut i64,
    id: i64,
}

@drop
fn guard_drop(g: sink Guard) {
    unsafe {
        let k = g.cnt[0]
        if k >= 0 and k < 32 {
            g.log[usize(k)] = g.id
        }
        g.cnt[0] = k + 1
    }
}

struct Pair {
    first: Guard,
    second: Guard,
}

fn consume(g: sink Guard) {
    let _id = g.id
}

fn test_early_return(log: *mut i64, cnt: *mut i64, early: bool) -> i64 {
    let g1 = Guard { log: log, cnt: cnt, id: 1 }
    if early {
        let g2 = Guard { log: log, cnt: cnt, id: 2 }
        return g1.id + g2.id
    }
    return g1.id
}

fn test_loops(log: *mut i64, cnt: *mut i64) {
    var i: i64 = 0
    while i < 3 {
        let g = Guard { log: log, cnt: cnt, id: 10 + i }
        if i == 1 {
            i += 1
            continue
        }
        if i == 2 {
            break
        }
        let _x = g.id
        i += 1
    }
}

fn fail_res(v: i64) -> Res {
    if v < 0 { return Err(v) }
    return Ok(v)
}

fn test_try(log: *mut i64, cnt: *mut i64, v: i64) -> Res {
    let g = Guard { log: log, cnt: cnt, id: 20 }
    let x = fail_res(v)?
    return Ok(x + g.id)
}

fn test_reassign(log: *mut i64, cnt: *mut i64) {
    var g = Guard { log: log, cnt: cnt, id: 30 }
    g = Guard { log: log, cnt: cnt, id: 31 }
}

fn test_cond_move(log: *mut i64, cnt: *mut i64, do_move: bool) {
    var g = Guard { log: log, cnt: cnt, id: 40 }
    if do_move {
        consume(sink g)
    }
}

fn test_pair_order(log: *mut i64, cnt: *mut i64) {
    let p = Pair {
        first: Guard { log: log, cnt: cnt, id: 51 },
        second: Guard { log: log, cnt: cnt, id: 52 },
    }
    let _x = p.first.id
}

fn test_stdlib_auto_drop() -> i64 {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 10)
    vec_i64_push(inout v, 32)
    var m = map_i64_new(8)
    map_i64_set(inout m, 1, vec_i64_get(v, 0) + vec_i64_get(v, 1))
    var a = arena_new(128)
    let _p = arena_alloc_aligned(inout a, 16, 8)
    return map_i64_get(m, 1, -1)
}

fn main() -> i32 {
    var a = arena_new(512)
    let log = unsafe { arena_alloc_aligned(inout a, 32 * 8, 8) as *mut i64 }
    let cnt = unsafe { arena_alloc_aligned(inout a, 8, 8) as *mut i64 }
    unsafe {
        cnt[0] = 0
        // 1. early return: g2(2), g1(1)
        if test_early_return(log, cnt, true) != 3 { return 1 }
        if cnt[0] != 2 or log[0] != 2 or log[1] != 1 { return 2 }

        // 2. loops: iter0=10, iter1(continue)=11, iter2(break)=12
        cnt[0] = 0
        test_loops(log, cnt)
        if cnt[0] != 3 or log[0] != 10 or log[1] != 11 or log[2] != 12 { return 3 }

        // 3. '?' error return drops g(20)
        cnt[0] = 0
        let _r = test_try(log, cnt, -5)
        if cnt[0] != 1 or log[0] != 20 { return 4 }

        // 4. reassignment drops old(30) then new(31)
        cnt[0] = 0
        test_reassign(log, cnt)
        if cnt[0] != 2 or log[0] != 30 or log[1] != 31 { return 5 }

        // 5. conditional move: drops ONCE on BOTH branches (no double-drop, no leak)
        cnt[0] = 0
        test_cond_move(log, cnt, true)
        if cnt[0] != 1 or log[0] != 40 { return 6 }
        cnt[0] = 0
        test_cond_move(log, cnt, false)
        if cnt[0] != 1 or log[0] != 40 { return 7 }

        // 6. composite struct drops in reverse declaration order: second(52), first(51)
        cnt[0] = 0
        test_pair_order(log, cnt)
        if cnt[0] != 2 or log[0] != 52 or log[1] != 51 { return 8 }

        // 7. stdlib containers auto-drop without explicit free
        if test_stdlib_auto_drop() != 42 { return 9 }
    }
    return 0
}
`
	srcPath := filepath.Join(dir, "auto_drop.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, werr := runBinWinInDir(t, pillc, root, srcPath, filepath.Join(dir, "auto_drop_win.exe"))
	if wcode != 0 {
		t.Fatalf("Windows auto_drop failed: code=%d stderr=%q", wcode, werr)
	}
	lcode, _, lerr, ran := runBinLinuxInDir(t, pillc, root, srcPath, filepath.Join(dir, "auto_drop_lin"))
	if ran && lcode != 0 {
		t.Fatalf("Linux auto_drop failed: code=%d stderr=%q", lcode, lerr)
	}

	// Negative: invalid @drop signature rejected
	badDrop := filepath.Join(dir, "bad_drop.pill")
	if err := os.WriteFile(badDrop, []byte("struct S { x: i64 }\n@drop\nfn bad(s: inout S) {}\nfn main() -> i32 { return 0 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := runPillcCheck(t, pillc, root, badDrop)
	if err == nil || !strings.Contains(out, "@drop function must take a single 'sink' struct parameter") {
		t.Fatalf("expected invalid @drop error, err=%v out=%s", err, out)
	}
}

// TestStage1VectorLoopHoistedBoundsCheckWinAndLinux verifies safe plow loops over slices
// vectorize with hoisted pre-loop whole-range bounds checks, run accurately in-bounds,
// and fall back to scalar panic (exit 101) when n > s.len.
func TestStage1VectorLoopHoistedBoundsCheckWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `import std.alloc.vec { * }

@noinline
fn sum_slice(s: [i64], n: usize) -> i64 {
    var acc: i64 = 0
    plow i in 0..n {
        acc += s[i]
    }
    return acc
}

@noinline
fn add_slice(a: [f64], b: [f64], n: usize) -> f64 {
    var acc: f64 = 0.0
    plow i in 0..n {
        acc = acc + a[i] * b[i]
    }
    return acc
}

fn main() -> i32 {
    var v = vec_i64_new(64)
    var i: i64 = 0
    while i < 64 {
        vec_i64_push(inout v, i + 1)
        i += 1
    }
    let sl = vec_i64_as_slice(v)
    // sum(1..=64) = 64 * 65 / 2 = 2080
    if sum_slice(sl, 64) != 2080 { return 1 }
    // sum(1..=37) = 37 * 38 / 2 = 703 (exercises SIMD + scalar tail!)
    if sum_slice(sl, 37) != 703 { return 2 }
    // Floating-point check on zero-len slice doesn't crash
    let _f = add_slice(unsafe { make_slice(0 as *f64, 0) }, unsafe { make_slice(0 as *f64, 0) }, 0)
    return 0
}
`
	srcPath := filepath.Join(dir, "vec_bc_ok.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	mirCmd := exec.Command(pillc, "mir", "--explain-vec", srcPath)
	mirCmd.Dir = root
	mirOut, err := mirCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("mir --explain-vec failed: %v\n%s", err, string(mirOut))
	}
	if !strings.Contains(string(mirOut), "vec @sum_slice") || !strings.Contains(string(mirOut), "vectorized") {
		t.Fatalf("expected sum_slice slice loop to vectorize with hoisted bounds check, got:\n%s", string(mirOut))
	}
	wcode, _, werr := runBinWinInDir(t, pillc, root, srcPath, filepath.Join(dir, "vec_bc_ok_win.exe"))
	if wcode != 0 {
		t.Fatalf("Windows vec_bc_ok failed: code=%d stderr=%q", wcode, werr)
	}
	lcode, _, lerr, ran := runBinLinuxInDir(t, pillc, root, srcPath, filepath.Join(dir, "vec_bc_ok_lin"))
	if ran && lcode != 0 {
		t.Fatalf("Linux vec_bc_ok failed: code=%d stderr=%q", lcode, lerr)
	}

	// OOB n > s.len MUST fall back to scalar and panic with exit 101 at index=8
	oobSrc := `import std.alloc.vec { * }
@noinline
fn sum_slice(s: [i64], n: usize) -> i64 {
    var acc: i64 = 0
    plow i in 0..n {
        acc += s[i]
    }
    return acc
}
fn main() -> i32 {
    var v = vec_i64_new(8)
    var i: i64 = 0
    while i < 8 {
        vec_i64_push(inout v, i)
        i += 1
    }
    let sl = vec_i64_as_slice(v)
    return i32(sum_slice(sl, 16))
}
`
	oobPath := filepath.Join(dir, "vec_bc_oob.pill")
	if err := os.WriteFile(oobPath, []byte(oobSrc), 0644); err != nil {
		t.Fatal(err)
	}
	wcode, _, werr = runBinWinInDir(t, pillc, root, oobPath, filepath.Join(dir, "vec_bc_oob_win.exe"))
	if wcode != 101 || !strings.Contains(werr, "index=8") || !strings.Contains(werr, "len=8") {
		t.Fatalf("Windows vec_bc_oob: code=%d stderr=%q, want 101 + index=8, len=8", wcode, werr)
	}
	lcode, _, lerr, ran = runBinLinuxInDir(t, pillc, root, oobPath, filepath.Join(dir, "vec_bc_oob_lin"))
	if ran && (lcode != 101 || !strings.Contains(lerr, "index=8") || !strings.Contains(lerr, "len=8")) {
		t.Fatalf("Linux vec_bc_oob: code=%d stderr=%q, want 101 + index=8, len=8", lcode, lerr)
	}
}

// TestStage1ViewRules40Pass40Reject verifies Stage 1 Part D with 40 distinct valid programs
// (must pass pillc check) and 40 distinct invalid programs (must fail with clear diagnostics).
func TestStage1ViewRules40Pass40Reject(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	header := `import std.alloc.vec { * }
import std.alloc.hashmap { * }
import std.core.arena { * }
import std.core.fs { * }
import std.http.http { * }
struct ViewBox { s: [i64] }
struct ByteBox { s: [u8] }
struct NestedView { b: ByteBox }
struct OwnPair { a: VecI64, b: VecI64 }
struct PtrBox { p: *i64 }
struct UserRes { id: i64 }
@drop fn user_res_drop(r: sink UserRes) { let _x = r.id }
fn read_sl(s: [i64]) -> i64 { if s.len > 0 { return s[0] }; return 0 }
fn read_u8(s: [u8]) -> u8 { if s.len > 0 { return s[0] }; return 0 }
fn id_sl(s: [i64]) -> [i64] { return s }
fn id_u8(s: [u8]) -> [u8] { return s }
fn first_half(s: [u8]) -> [u8] { return s[0..(s.len / 2)] }
fn pick_sl(a: [i64], b: [i64], c: bool) -> [i64] { if c { return a }; return b }
fn parse_req(s: [u8]) -> HttpRequest { return http_parse_request(s) }
fn wrap_sl(s: [i64]) -> ViewBox { return ViewBox { s: s } }
fn wrap_u8(s: [u8]) -> ByteBox { return ByteBox { s: s } }
fn borrow_vec(v: let VecI64) -> i64 { return vec_i64_get(v, 0) }
fn take_vec(v: sink VecI64) { vec_i64_free(sink v) }
fn take_res(r: sink UserRes) { let _x = r.id }
`

	passCases := []string{
		`fn t() -> [u8] { return "hello" }`,
		`fn t(s: [u8]) -> [u8] { return s }`,
		`fn t(s: [u8]) -> [u8] { return s[0..1] }`,
		`fn t(s: [u8]) -> [u8] { return first_half(s) }`,
		`fn t(s: [u8]) -> [u8] { let a = s; return a }`,
		`fn t(s: [u8]) -> [u8] { let a = id_u8(s); return a }`,
		`fn t(s: [u8]) -> HttpRequest { return http_parse_request(s) }`,
		`fn t(s: [u8]) -> HttpRequest { return parse_req(s) }`,
		`fn t(s: [i64]) -> [i64] { return id_sl(s) }`,
		`fn t(s: [i64]) -> ViewBox { return wrap_sl(s) }`,
		`fn t(s: [u8]) -> ByteBox { return wrap_u8(s) }`,
		`fn t(s: [u8]) -> NestedView { return NestedView { b: ByteBox { s: s } } }`,
		`fn t(a: [i64], b: [i64], c: bool) -> [i64] { return pick_sl(a, b, c) }`,
		`fn t(s: [u8]) -> [u8] { let b = ByteBox { s: s }; return b.s }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let s = vec_i64_as_slice(v); return read_sl(s) }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let s = vec_i64_as_slice(v); let r = s[0]; vec_i64_push(inout v, 2); return r }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let s = vec_i64_as_slice(v); let r = read_sl(s); vec_i64_free(sink v); return r }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let s1 = vec_i64_as_slice(v); let s2 = vec_i64_as_slice(v); return s1[0] + s2[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let vb = ViewBox { s: vec_i64_as_slice(v) }; return vb.s[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); let s = vec_i64_as_slice(v); let t2 = s[0..1]; return t2[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); var s = vec_i64_as_slice(v); let r = s[0]; vec_i64_push(inout v, 2); s = vec_i64_as_slice(v); return r + s[1] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 1); var r: i64 = 0; if true { let s = vec_i64_as_slice(v); r = s[0] }; vec_i64_push(inout v, 2); return r }`,
		`fn t() -> i64 { var v1 = vec_i64_new(4); var v2 = vec_i64_new(4); vec_i64_push(inout v1, 1); vec_i64_push(inout v2, 2); let s1 = vec_i64_as_slice(v1); vec_i64_push(inout v2, 3); return s1[0] }`,
		`fn t() -> u8 { var fb = fs_read_file("x"); let req = http_parse_request(fb.data); return read_u8(req.path) }`,
		`fn t() -> u8 { var fb = fs_read_file("x"); let n = read_u8(fb.data); fs_free_bytes(sink fb); return n }`,
		`fn t() -> FsBytes { return fs_read_file("x") }`,
		`fn t() -> VecI64 { var v = vec_i64_new(4); vec_i64_push(inout v, 7); return v }`,
		`fn t() -> i64 { var p = OwnPair { a: vec_i64_new(4), b: vec_i64_new(4) }; vec_i64_push(inout p.a, 1); return vec_i64_get(p.a, 0) }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 5); let a = borrow_vec(v); let b = borrow_vec(v); return a + b }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_push(inout v, 5); let _a = borrow_vec(v); take_vec(sink v); return 1 }`,
		`fn t() -> i64 { var v = vec_i64_new(4); var v2 = v; vec_i64_push(inout v2, 5); return vec_i64_get(v2, 0) }`,
		`fn t() -> i64 { var r = UserRes { id: 3 }; take_res(sink r); r = UserRes { id: 4 }; return r.id }`,
		`fn t() -> i64 { var r = UserRes { id: 3 }; if false { take_res(sink r) }; return 0 }`,
		`fn t() -> i64 { var p = UserRes { id: 1 }; return p.id }`,
		`fn t(b: inout PtrBox) -> *i64 { return b.p }`,
		`fn t() -> [u8] { let a = "abc"; if true { return a }; return "def" }`,
		`fn t() -> i64 { var m = map_i64_new(8); map_i64_set(inout m, 1, 2); return map_i64_get(m, 1, 0) }`,
		`fn t() -> i64 { var a = arena_new(64); let u = arena_used(a); return i64(u) }`,
		`fn t() -> [i64] { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); let _ = s.len; return unsafe { make_slice(0 as *i64, 0) } }`,
		`fn t(raw: [u8]) -> ByteBox { let req = http_parse_request(raw); return ByteBox { s: req.path } }`,
	}

	rejectCases := []string{
		`fn t() -> [i64] { var v = vec_i64_new(4); return vec_i64_as_slice(v) }`,
		`fn t() -> [i64] { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); return s }`,
		`fn t() -> [i64] { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); s }`,
		`fn t() -> [i64] { var v = vec_i64_new(4); return id_sl(vec_i64_as_slice(v)) }`,
		`fn t() -> [i64] { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); return s[0..0] }`,
		`fn t() -> ViewBox { var v = vec_i64_new(4); return ViewBox { s: vec_i64_as_slice(v) } }`,
		`fn t() -> ViewBox { var v = vec_i64_new(4); return wrap_sl(vec_i64_as_slice(v)) }`,
		`fn t() -> [u8] { var fb = fs_read_file("x"); return fb.data }`,
		`fn t() -> HttpRequest { var fb = fs_read_file("x"); return http_parse_request(fb.data) }`,
		`fn t() -> ByteBox { var fb = fs_read_file("x"); return ByteBox { s: fb.data } }`,
		`fn t() -> NestedView { var fb = fs_read_file("x"); return NestedView { b: ByteBox { s: fb.data } } }`,
		`fn t() -> [u8] { var fb = fs_read_file("x"); let req = http_parse_request(fb.data); return req.path }`,
		`fn t() -> [i64] { var v = vec_i64_new(4); let vb = ViewBox { s: vec_i64_as_slice(v) }; return vb.s }`,
		`fn t(a: [i64]) -> [i64] { var v = vec_i64_new(4); if true { return vec_i64_as_slice(v) }; return a }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); vec_i64_push(inout v, 1); return s[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); vec_i64_clear(inout v); return s[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); vec_i64_free(sink v); return s[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); take_vec(sink v); return read_sl(s) }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); let s2 = s; vec_i64_push(inout v, 1); return s2[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let vb = ViewBox { s: vec_i64_as_slice(v) }; vec_i64_push(inout v, 1); return vb.s[0] }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let s = vec_i64_as_slice(v); let t2 = s[0..1]; vec_i64_push(inout v, 1); return t2[0] }`,
		`fn t() -> u8 { var fb = fs_read_file("x"); let req = http_parse_request(fb.data); fs_free_bytes(sink fb); return req.method[0] }`,
		`fn t() -> u8 { var fb = fs_read_file("x"); let d = fb.data; fs_free_bytes(sink fb); return d[0] }`,
		`fn t() -> u8 { var fb = fs_read_file("x"); let nb = NestedView { b: ByteBox { s: fb.data } }; fs_free_bytes(sink fb); return nb.b.s[0] }`,
		`fn t() -> i64 { var v0 = vec_i64_new(4); var out = vec_i64_as_slice(v0); if true { var v1 = vec_i64_new(4); out = vec_i64_as_slice(v1) }; return out.len }`,
		`fn t(out: inout ViewBox) { var v = vec_i64_new(4); out.s = vec_i64_as_slice(v) }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_free(sink v); return vec_i64_get(v, 0) }`,
		`fn t() -> i64 { var v = vec_i64_new(4); vec_i64_free(sink v); vec_i64_free(sink v); return 0 }`,
		`fn t() -> i64 { var v = vec_i64_new(4); let v2 = v; vec_i64_free(sink v); return vec_i64_get(v2, 0) }`,
		`fn t(v: let VecI64) { vec_i64_free(sink v) }`,
		`fn t(v: inout VecI64) { vec_i64_free(sink v) }`,
		`fn t() -> i64 { var r = UserRes { id: 1 }; take_res(sink r); return r.id }`,
		`fn t() -> i64 { var r = UserRes { id: 1 }; let r2 = r; take_res(sink r); return r2.id }`,
		`fn t() -> i64 { var r = UserRes { id: 1 }; if true { take_res(sink r) }; return r.id }`,
		`fn t(r: let UserRes) { take_res(sink r) }`,
		`fn t() -> *i64 { let x: i64 = 1; return &x }`,
		`fn t() -> PtrBox { let x: i64 = 1; return PtrBox { p: &x } }`,
		`fn t() -> [i64] { let x: i64 = 1; return unsafe { make_slice(&x, 1) } }`,
		`fn t(b: inout PtrBox) { let x: i64 = 1; b.p = &x }`,
		`fn t() -> *i64 { var p = unsafe { 0 as *i64 }; if true { let x: i64 = 1; p = &x }; return p }`,
	}

	if len(passCases) != 40 || len(rejectCases) != 40 {
		t.Fatalf("expected 40 pass and 40 reject cases, got %d / %d", len(passCases), len(rejectCases))
	}
	for i, body := range passCases {
		p := filepath.Join(dir, "pass_"+strconv.Itoa(i)+".pill")
		if err := os.WriteFile(p, []byte(header+body+"\nfn main() -> i32 { return 0 }\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if out, err := runPillcCheck(t, pillc, root, p); err != nil {
			t.Errorf("pass[%d] falsely rejected: %s\nerr=%v\n%s", i, body, err, out)
		}
	}
	for i, body := range rejectCases {
		p := filepath.Join(dir, "reject_"+strconv.Itoa(i)+".pill")
		if err := os.WriteFile(p, []byte(header+body+"\nfn main() -> i32 { return 0 }\n"), 0644); err != nil {
			t.Fatal(err)
		}
		if out, err := runPillcCheck(t, pillc, root, p); err == nil {
			t.Errorf("reject[%d] falsely accepted: %s\n%s", i, body, out)
		}
	}
}

// TestStage1CheckMemoryCatchesOobAndUafWinAndLinux verifies --check-memory guard pages
// on both Windows (VirtualAlloc/VirtualProtect) and Linux (mmap/mprotect PROT_NONE).
func TestStage1CheckMemoryCatchesOobAndUafWinAndLinux(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	runMode := func(name, src string, wantZero bool) {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, name+".pill")
			if err := os.WriteFile(p, []byte(src), 0644); err != nil {
				t.Fatal(err)
			}
			wExe := filepath.Join(dir, name+"_win.exe")
			bw := exec.Command(pillc, "build", "--check-memory", p, "-o", wExe)
			bw.Dir = root
			if out, err := bw.CombinedOutput(); err != nil {
				t.Fatalf("Windows --check-memory build failed: %v\n%s", err, string(out))
			}
			wErr := exec.Command(wExe).Run()
			if wantZero && wErr != nil {
				t.Fatalf("Windows %s: expected exit 0, got %v", name, wErr)
			}
			if !wantZero && wErr == nil {
				t.Fatalf("Windows %s: expected hardware guard-page fault, got exit 0", name)
			}

			if _, err := exec.LookPath("wsl"); err == nil {
				lBin := filepath.Join(dir, name+"_lin")
				bl := exec.Command(pillc, "build", "--target=linux", "--check-memory", p, "-o", lBin)
				bl.Dir = root
				if out, err := bl.CombinedOutput(); err != nil {
					t.Fatalf("Linux --check-memory build failed: %v\n%s", err, string(out))
				}
				wslBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(lBin, "\\", "/")).Output()
				if err == nil {
					wslBin := strings.TrimSpace(string(wslBytes))
					script := "f=$(mktemp)\ncp '" + wslBin + "' \"$f\"\nchmod +x \"$f\"\nset +e\n\"$f\"\nrc=$?\nrm -f \"$f\"\nexit $rc\n"
					lc := exec.Command("wsl", "bash", "-s")
					lc.Stdin = strings.NewReader(script)
					lErr := lc.Run()
					if wantZero && lErr != nil {
						t.Fatalf("Linux %s: expected exit 0, got %v", name, lErr)
					}
					if !wantZero && lErr == nil {
						t.Fatalf("Linux %s: expected hardware guard-page fault, got exit 0", name)
					}
				}
			}
		})
	}

	runMode("check_mem_valid", `import std.alloc.vec { * }
import std.alloc.hashmap { * }
import std.core.arena { * }
fn main() -> i32 {
    var v = vec_i64_new(8)
    var i: i64 = 0
    while i < 20 {
        vec_i64_push(inout v, i * 2)
        i += 1
    }
    var m = map_i64_new(8)
    map_i64_set(inout m, 3, vec_i64_get(v, 10))
    var a = arena_new(128)
    let _p = arena_alloc_aligned(inout a, 32, 8)
    if map_i64_get(m, 3, -1) != 20 { return 1 }
    return 0
}
`, true)

	runMode("check_mem_oob_fault", `import std.core.alloc { * }
fn main() -> i32 {
    let p = pill_alloc_zeroed(16, 1)
    let b = unsafe { p[16] }
    pill_alloc_free(p, 16, 1)
    return i32(b)
}
`, false)

	runMode("check_mem_uaf_fault", `import std.core.alloc { * }
fn main() -> i32 {
    let p = pill_alloc_zeroed(16, 1)
    unsafe { p[0] = 42 }
    pill_alloc_free(p, 16, 1)
    let b = unsafe { p[0] }
    return i32(b)
}
`, false)
}
