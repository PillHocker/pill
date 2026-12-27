package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGpuSpirvAndPtxBackends(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@kernel
fn vec_add_kernel(a: *f64, b: *f64, out: *mut f64, idx: usize) / no_alloc {
    unsafe {
        out[idx] = a[idx] + b[idx]
    }
}

fn main() -> i32 {
    return 0
}
`
	srcPath := filepath.Join(dir, "kernel.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. SPIR-V binary
	spvPath := filepath.Join(dir, "kernel.spv")
	if out, err := exec.Command(pillc, "build", "--target=spirv", srcPath, "-o", spvPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=spirv failed: %v\n%s", err, string(out))
	}
	spv, err := os.ReadFile(spvPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(spv) < 40 || len(spv)%4 != 0 {
		t.Fatalf("invalid SPIR-V size: %d", len(spv))
	}
	if binary.LittleEndian.Uint32(spv[0:4]) != 0x07230203 {
		t.Fatalf("bad SPIR-V magic: 0x%X", binary.LittleEndian.Uint32(spv[0:4]))
	}
	if binary.LittleEndian.Uint32(spv[4:8]) != 0x00010500 {
		t.Fatalf("expected SPIR-V 1.5, got 0x%X", binary.LittleEndian.Uint32(spv[4:8]))
	}
	if !strings.Contains(string(spv), "vec_add_kernel") {
		t.Fatalf("SPIR-V binary missing entry point name vec_add_kernel")
	}

	// 2. NVIDIA PTX ISA
	ptxPath := filepath.Join(dir, "kernel.ptx")
	if out, err := exec.Command(pillc, "build", "--target=ptx", srcPath, "-o", ptxPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=ptx failed: %v\n%s", err, string(out))
	}
	ptx, err := os.ReadFile(ptxPath)
	if err != nil {
		t.Fatal(err)
	}
	ptxText := string(ptx)
	for _, want := range []string{".version 7.5", ".target sm_75", ".visible .entry vec_add_kernel", "add.f64", "st.f64", "ret;"} {
		if !strings.Contains(ptxText, want) {
			t.Fatalf("PTX output missing %q:\n%s", want, ptxText)
		}
	}
}
