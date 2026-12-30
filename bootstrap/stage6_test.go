package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage6RiscV64ElfEmission(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `fn fib(n: i64) -> i64 {
    if n <= 1 { return n }
    return fib(n - 1) + fib(n - 2)
}

fn sum_range(n: i64) -> i64 {
    var acc: i64 = 0
    for i in 1..=n { acc = acc + i64(i) }
    return acc
}

fn main() -> i32 {
    return i32(fib(10) + sum_range(10))
}
`
	srcPath := filepath.Join(dir, "rv_demo.pill")
	outPath := filepath.Join(dir, "rv_demo.elf")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", "--target=riscv64-linux", srcPath, "-o", outPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=riscv64-linux failed: %v\n%s", err, string(out))
	}
	elf, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(elf) < 128 {
		t.Fatalf("RISC-V ELF too small: %d bytes", len(elf))
	}
	if string(elf[0:4]) != "\x7fELF" {
		t.Fatalf("bad ELF magic")
	}
	if binary.LittleEndian.Uint16(elf[18:20]) != 243 {
		t.Fatalf("expected EM_RISCV (243), got %d", binary.LittleEndian.Uint16(elf[18:20]))
	}
}

func TestStage6VerifyRefinementPass(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	// 1. Safe @verify function passes
	safeSrc := `@verify
fn safe_div(x: i64) -> i64 / no_alloc {
    let d: i64 = 4 + 2
    return (x / d) >> 2
}
fn main() -> i32 { return i32(safe_div(96)) }
`
	safePath := filepath.Join(dir, "safe.pill")
	safeExe := filepath.Join(dir, "safe.exe")
	if err := os.WriteFile(safePath, []byte(safeSrc), 0644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(pillc, "build", safePath, "-o", safeExe).CombinedOutput(); err != nil {
		t.Fatalf("safe @verify failed: %v\n%s", err, string(out))
	}

	// 2. Provable division-by-zero in @verify function is rejected at compile time
	badDiv := `@verify
fn bad_div(x: i64) -> i64 / no_alloc {
    let z: i64 = 5 - 5
    return x / z
}
fn main() -> i32 { return i32(bad_div(10)) }
`
	badPath := filepath.Join(dir, "bad_div.pill")
	badExe := filepath.Join(dir, "bad_div.exe")
	if err := os.WriteFile(badPath, []byte(badDiv), 0644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(pillc, "build", badPath, "-o", badExe).CombinedOutput()
	if err == nil {
		t.Fatalf("expected @verify to reject provable division by zero, but build succeeded")
	}
	if !strings.Contains(string(out), "@verify failed") {
		t.Fatalf("expected @verify diagnostic, got:\n%s", string(out))
	}
}

func TestStage6DeterministicSimAndMmio(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `import std.sim.engine { * }
import std.embedded.mmio { * }

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

fn run_sim(seed: u64) -> u64 / no_alloc {
    var sim = sim_new(seed, 150)
    // Partition [0,1] from [2,3,4]
    sim_set_partition(inout sim, 3)
    var step: u64 = 0
    while step < 20 {
        let _ok = sim_send(inout sim, u32(step % 5), u32((step + 2) % 5), step)
        sim_advance_ms(inout sim, 10)
        step += 1
    }
    sim_heal_all(inout sim)
    step = 0
    while step < 20 {
        let _ok = sim_send(inout sim, u32(step % 5), u32((step + 1) % 5), 100 + step)
        sim_advance_ms(inout sim, 5)
        step += 1
    }
    return sim.trace_hash
}

fn main() -> i32 {
    unsafe {
        // 1. 100% seed reproducibility
        let h1 = run_sim(0xDEADBEEF1337)
        let h2 = run_sim(0xDEADBEEF1337)
        let h3 = run_sim(0xCAFEBABE42)
        if h1 != h2 { return 1 }
        if h1 == h3 { return 2 }

        // 2. MMIO register bit manipulation
        let heap = GetProcessHeap()
        let raw = HeapAlloc(heap, 8, 8) as *mut u32
        var reg = mmio32_at(raw)
        mmio_write32(inout reg, 0x00FF)
        mmio_set_bits32(inout reg, 0x0F00)
        mmio_clear_bits32(inout reg, 0x000F)
        let v = mmio_read32(reg)
        HeapFree(heap, 0, raw as *mut u8)
        if v != 0x0FF0 { return 3 }
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "sim_mmio.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "run", srcPath)
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("sim/mmio test failed: %v\n%s", err, string(out))
	}
}
