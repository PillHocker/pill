package main

import (
	"bytes"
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
	privMutSrc := `import std.alloc.vec
fn main() -> i32 {
    var v = vec_i64_new(4)
    v.len = 999
    vec_i64_free(inout v)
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
	privLitSrc := `import std.alloc.vec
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
			src: `import std.alloc.vec
fn main() -> i32 {
    var v = vec_i64_new(4)
    vec_i64_push(inout v, 11)
    vec_i64_set(inout v, 5, 99)
    vec_i64_free(inout v)
    return 0
}
`,
			wantStderr: "VecI64 index out of bounds",
		},
		{
			name: "attack12_vec_alloc_overflow",
			src: `import std.alloc.vec
fn main() -> i32 {
    var v = vec_i64_new(0x2000000000000000)
    vec_i64_free(inout v)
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
