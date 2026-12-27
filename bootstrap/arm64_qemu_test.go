package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestArm64FloatStructsAndPlyOnQemu compiles a real program exercising f64/f32 arithmetic,
// float comparisons & casts, structs (by-value + memcopy), plow loops, and ply algebraic
// effects (indirect dispatch) to both arm64-linux (ELF64) and arm64-macos (Mach-O),
// and executes the arm64-linux binary live under qemu-aarch64 in WSL.
func TestArm64FloatStructsAndPlyOnQemu(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn write(fd: i32, buf: *u8, len: usize) -> i64
extern "C" fn mmap(addr: i64, len: u64, prot: i32, flags: i32, fd: i32, off: i64) -> *mut f64

struct Vec2 {
    x: f64,
    y: f64,
}

struct Vec3 {
    x: i64,
    y: i64,
    z: i64,
}

effect Math {
    fn op(a: i64, b: i64) -> i64
}

pea fn op_add(a: i64, b: i64) -> i64 { return a + b }
pea fn op_mul(a: i64, b: i64) -> i64 { return a * b }

// Non-lexical callee forces real MOP_EV_LOAD + MOP_CALL_INDIRECT (BLR) on ARM64
fn apply_twice(a: i64, b: i64) -> i64 / Math {
    let r = Math.op(a, b)
    return Math.op(r, 2)
}

pea fn vec2_add(a: Vec2, b: Vec2) -> Vec2 {
    return Vec2 { x: a.x + b.x, y: a.y + b.y }
}

pea fn vec3_add(a: Vec3, b: Vec3) -> Vec3 {
    return Vec3 { x: a.x + b.x, y: a.y + b.y, z: a.z + b.z }
}

// Vectorized by PASS_VEC -> lowered to 2x128-bit AArch64 NEON FMLA (.2D)
pea fn saxpy_neon_f64(alpha: f64, x: *f64, y: *mut f64, n: usize) {
    unsafe {
        plow i in 0..n {
            y[i] = alpha * x[i] + y[i]
        }
    }
}

// Vectorized by PASS_VEC -> lowered to 2x128-bit AArch64 NEON FADD + FADDP (.2D)
pea fn sum_neon_f64(x: *f64, n: usize) -> f64 {
    unsafe {
        var acc: f64 = 0.0
        plow i in 0..n {
            acc = acc + x[i]
        }
        return acc
    }
}

fn main() -> i32 {
    unsafe {
        // 1. f64 arithmetic, negation, cast, comparison
        let a: f64 = 12.5
        let b: f64 = 3.5
        let c = (a + b) * 2.0 - 1.0 // 31.0
        if c < 30.5 or c > 31.5 { return 1 }
        let neg_c = -c
        if neg_c > -30.0 { return 2 }

        // 2. f32 arithmetic + f32 <-> f64 conversion
        let f1: f32 = 4.5
        let f2: f32 = 2.0
        let f3 = f1 * f2 // 9.0
        if f64(f3) < 8.5 or f64(f3) > 9.5 { return 3 }

        // 3. Structs (16-byte reg return Vec2 + 24-byte memcopy Vec3)
        let v2 = vec2_add(Vec2 { x: 1.5, y: 2.5 }, Vec2 { x: 4.5, y: 5.5 })
        if i64(v2.x + v2.y) != 14 { return 4 }
        let v3 = vec3_add(Vec3 { x: 10, y: 20, z: 30 }, Vec3 { x: 1, y: 2, z: 3 })
        if v3.x + v3.y + v3.z != 66 { return 5 }

        // 4. ply algebraic effects (indirect BLR dispatch + handler swap)
        let r1 = ply Math(op_add) { apply_twice(5, 7) } // (5+7)+2 = 14
        let r2 = ply Math(op_mul) { apply_twice(5, 7) } // (5*7)*2 = 70
        if r1 != 14 or r2 != 70 { return 6 }

        // 5. plow loop inside pea capsule
        let sum = pea {
            var acc: i64 = 0
            plow i in 1..=10 { acc += i64(i) }
            acc
        }
        if sum != 55 { return 7 }

        // 6. Real Linux ARM64 mmap syscall (222) + NEON-vectorized plow SAXPY & horizontal sum reduction
        let x = mmap(0, 128, 3, 34, -1, 0)
        let y = mmap(0, 128, 3, 34, -1, 0)
        var k: usize = 0
        while k < 16 {
            x[k] = f64(i64(k + 1)) // 1..16 (sum = 136)
            y[k] = 1.0             // 16 * 1.0 = 16
            k += 1
        }
        saxpy_neon_f64(2.0, x as *f64, y, 16) // sum(2*x + 1) = 2*136 + 16 = 288
        let arr_sum = sum_neon_f64(y as *f64, 16)
        if i64(arr_sum) != 288 { return 8 }

        // 7. .rdata string literal + real Linux ARM64 write syscall (64)
        let msg = "Hello ARM64!\n"
        write(1, msg.ptr, msg.len)

        return 42
    }
}
`
	srcPath := filepath.Join(dir, "arm64_full.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	linBin := filepath.Join(dir, "arm64_full.elf")
	if out, err := exec.Command(pillc, "build", "--target=arm64-linux", srcPath, "-o", linBin).CombinedOutput(); err != nil {
		t.Fatalf("build --target=arm64-linux failed: %v\n%s", err, string(out))
	}
	macBin := filepath.Join(dir, "arm64_full.macho")
	if out, err := exec.Command(pillc, "build", "--target=arm64-macos", srcPath, "-o", macBin).CombinedOutput(); err != nil {
		t.Fatalf("build --target=arm64-macos failed: %v\n%s", err, string(out))
	}

	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available for live qemu-aarch64 execution")
	}
	if err := exec.Command("wsl", "which", "qemu-aarch64").Run(); err != nil {
		t.Skip("qemu-aarch64 not installed in WSL")
	}
	wslPathBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(linBin, "\\", "/")).Output()
	if err != nil {
		t.Skip("wslpath failed")
	}
	wslBin := strings.TrimSpace(string(wslPathBytes))
	script := `f=$(mktemp)
cp '` + wslBin + `' "$f"
chmod +x "$f"
set +e
qemu-aarch64 "$f"
rc=$?
rm -f "$f"
echo "RC=$rc"
`
	runCmd := exec.Command("wsl", "bash", "-s")
	runCmd.Stdin = strings.NewReader(script)
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("qemu-aarch64 run failed: %v\n%s", err, string(out))
	}
	if strings.TrimSpace(string(out)) != "Hello ARM64!\nRC=42" {
		t.Fatalf("qemu-aarch64 returned %q, want \"Hello ARM64!\\nRC=42\"", strings.TrimSpace(string(out)))
	}
}
