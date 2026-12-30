package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestStage0SmallIntWrapAndPlowOverlap verifies:
//  1. Narrow integer wrap-around (i8/u8/i16/u16/i32/u32) works identically for runtime and constant-folded ops
//     (specifically i32(2147483647) + 1 wraps to -2147483648 and compares < 0).
//  2. `plow` with overlapping pointers (`y = x + 1; y[i] = x[i] + 1` over 100 elements) safely falls back
//     to scalar and produces 100 (matching `for`), never silently returning 5.
func TestStage0SmallIntWrapAndPlowOverlap(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

@noinline
fn add_i32(a: i32, b: i32) -> i32 { return a + b }

@noinline
fn add_i16(a: i16, b: i16) -> i16 { return a + b }

@noinline
fn add_i8(a: i8, b: i8) -> i8 { return a + b }

@noinline
fn add_u32(a: u32, b: u32) -> u32 { return a + b }

@noinline
fn add_u8(a: u8, b: u8) -> u8 { return a + b }

@noinline
fn neg_i32(a: i32) -> i32 { return -a }

@noinline
fn plow_overlap(x: *i64, y: *mut i64, n: usize) {
    unsafe {
        plow i in 0..n {
            y[i] = x[i] + 1
        }
    }
}

fn main() -> i32 {
    // 1. Runtime i32 wrap: 2147483647 + 1 == -2147483648 (< 0)
    let w32 = add_i32(2147483647, 1)
    if not (w32 < 0) { return 1 }
    if w32 != -2147483648 { return 2 }

    // 2. Constant-folded i32 wrap
    let c32: i32 = 2147483647
    let c32_wrap: i32 = c32 + 1
    if not (c32_wrap < 0) { return 3 }

    // 3. Narrow i16, i8, u32, u8 wrap + neg
    let w16 = add_i16(32767, 1)
    if not (w16 < 0) { return 4 }
    let w8 = add_i8(127, 1)
    if not (w8 < 0) { return 5 }
    if add_u32(4294967295, 1) != 0 { return 6 }
    if add_u8(255, 1) != 0 { return 7 }
    if not (neg_i32(-2147483648) < 0) { return 8 }

    // 4. Overlapping plow: y starts 1 element after x; must propagate 0->1->2->...->100
    let res = unsafe {
        let heap = GetProcessHeap()
        let buf = HeapAlloc(heap, 8, 101 * 8) as *mut i64
        buf[0] = 0
        let y = ((buf as usize) + 8) as *mut i64
        plow_overlap(buf as *i64, y, 100)
        let r = buf[100]
        HeapFree(heap, 0, buf as *mut u8)
        r
    }
    if res != 100 { return 9 }

    return 0
}
`
	srcPath := filepath.Join(dir, "stage0_bugs.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "run", srcPath).CombinedOutput(); err != nil {
		t.Fatalf("stage0 small-int/plow-overlap test failed: %v\n%s", err, string(out))
	}
}

// TestStage0VecOnLinux verifies `import std.alloc.vec` compiles and runs cleanly on Linux
// (using stdlib/alloc/vec_linux.pill via mmap/munmap instead of crashing on Win32 HeapAlloc).
func TestStage0VecOnLinux(t *testing.T) {
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available")
	}
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `import std.alloc.vec { * }

fn main() -> i32 {
    var v = vec_i64_new(8)
    var i: i64 = 0
    while i < 32 {
        vec_i64_push(inout v, i * 3 + 1)
        i += 1
    }
    var sum: i64 = 0
    var j: usize = 0
    while j < vec_i64_len(v) {
        sum += vec_i64_get(v, j)
        j += 1
    }
    vec_i64_free(sink v)
    // sum_{i=0..31}(3*i + 1) = 3*(31*32/2) + 32 = 1488 + 32 = 1520
    if sum != 1520 { return 1 }

    var v32 = vec_i32_new(8)
    var k: i32 = 0
    while k < 20 {
        vec_i32_push(inout v32, k)
        k += 1
    }
    let ok = vec_i32_len(v32) == 20
    vec_i32_free(sink v32)
    if not ok { return 2 }
    return 42
}
`
	srcPath := filepath.Join(dir, "vec_linux_test.pill")
	binPath := filepath.Join(dir, "vec_linux_test")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "build", "--target=linux", srcPath, "-o", binPath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build vec_linux_test failed: %v\n%s", err, string(out))
	}

	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(binPath, "\\", "/")).Output()
	if err != nil {
		t.Skip("wslpath failed")
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))
	script := `f=$(mktemp)
cp '` + wslBin + `' "$f"
chmod +x "$f"
set +e
"$f"
rc=$?
rm -f "$f"
echo "RC=$rc"
`
	runCmd := exec.Command("wsl", "bash", "-s")
	runCmd.Stdin = strings.NewReader(script)
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("vec_linux_test run failed: %v\n%s", err, string(out))
	}
	if strings.TrimSpace(string(out)) != "RC=42" {
		t.Fatalf("vec_linux_test returned %q, want RC=42", strings.TrimSpace(string(out)))
	}
}
