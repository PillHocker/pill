package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage5ChaCha20RFC8439AndGpuDevice(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	// Official RFC 8439 Section 2.3.2 test vector:
	// key = 00:01:02:...:1f, counter = 1, nonce = 00:00:00:09:00:00:00:4a:00:00:00:00
	// Expected first 8 bytes of keystream: 10 f1 e7 e4 d1 3b 59 15
	src := `import std.crypto.chacha20 { * }

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

fn main() -> i32 {
    unsafe {
        let heap = GetProcessHeap()
        let key = HeapAlloc(heap, 8, 32)
        let nonce = HeapAlloc(heap, 8, 12)
        let out64 = HeapAlloc(heap, 8, 64)
        let scratch = HeapAlloc(heap, 8, 128) as *mut u32
        var i: usize = 0
        while i < 32 { key[i] = u8(i); i += 1 }
        nonce[3] = 0x09
        nonce[7] = 0x4a

        chacha20_block(key as *u8, 1, nonce as *u8, out64, scratch)
        if out64[0] != 0x10 or out64[1] != 0xf1 or out64[2] != 0xe7 or out64[3] != 0xe4 { return 1 }
        if out64[4] != 0xd1 or out64[5] != 0x3b or out64[6] != 0x59 or out64[7] != 0x15 { return 2 }

        // Roundtrip XOR encrypt + decrypt
        let msg = HeapAlloc(heap, 8, 16)
        let ct = HeapAlloc(heap, 8, 16)
        let pt = HeapAlloc(heap, 8, 16)
        i = 0
        while i < 16 { msg[i] = u8(65 + i); i += 1 }
        chacha20_xor(key as *u8, 1, nonce as *u8, msg as *u8, ct, 16, out64, scratch)
        chacha20_xor(key as *u8, 1, nonce as *u8, ct as *u8, pt, 16, out64, scratch)
        i = 0
        while i < 16 {
            if pt[i] != msg[i] { return 3 }
            i += 1
        }

        HeapFree(heap, 0, key); HeapFree(heap, 0, nonce); HeapFree(heap, 0, out64)
        HeapFree(heap, 0, scratch as *mut u8); HeapFree(heap, 0, msg); HeapFree(heap, 0, ct); HeapFree(heap, 0, pt)
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "chacha_test.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "run", srcPath)
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("chacha20/gpu_device test failed: %v\n%s", err, string(out))
	}
}

func TestStage5GpuMatmulPtxAndSpirv(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `extern "C" fn gpu_global_id_x() -> usize
extern "C" fn gpu_global_id_y() -> usize
extern "C" fn gpu_barrier()

@kernel
fn matmul_f32(a: *f32, b: *f32, c: *mut f32, n: usize) / no_alloc {
    unsafe {
        let col = gpu_global_id_x()
        let row = gpu_global_id_y()
        if row < n and col < n {
            var acc: f32 = 0.0
            var k: usize = 0
            while k < n {
                acc = acc + a[row * n + k] * b[k * n + col]
                k += 1
            }
            c[row * n + col] = acc
        }
    }
}

fn main() -> i32 { return 0 }
`
	srcPath := filepath.Join(dir, "matmul_gpu.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	ptxPath := filepath.Join(dir, "matmul_gpu.ptx")
	if out, err := exec.Command(pillc, "build", "--target=ptx", srcPath, "-o", ptxPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=ptx failed: %v\n%s", err, string(out))
	}
	ptxBytes, err := os.ReadFile(ptxPath)
	if err != nil {
		t.Fatal(err)
	}
	ptx := string(ptxBytes)
	for _, want := range []string{".visible .entry matmul_f32", "%ctaid.x", "%ctaid.y", "ld.f32", "mul.f32", "add.f32", "st.f32"} {
		if !strings.Contains(ptx, want) {
			t.Fatalf("PTX output missing %q:\n%s", want, ptx)
		}
	}

	spvPath := filepath.Join(dir, "matmul_gpu.spv")
	if out, err := exec.Command(pillc, "build", "--target=spirv", srcPath, "-o", spvPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=spirv failed: %v\n%s", err, string(out))
	}
}

func TestStage5ConformanceDevVsRelease(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()
	conf := filepath.Join("..", "spec", "conformance", "core_conformance.pill")

	relExe := filepath.Join(dir, "conf_rel.exe")
	if out, err := exec.Command(pillc, "build", conf, "-o", relExe).CombinedOutput(); err != nil {
		t.Fatalf("release build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(relExe).CombinedOutput(); err != nil {
		t.Fatalf("release conformance failed: %v\n%s", err, string(out))
	}

	devExe := filepath.Join(dir, "conf_dev.exe")
	if out, err := exec.Command(pillc, "build", "--ast", conf, "-o", devExe).CombinedOutput(); err != nil {
		t.Fatalf("dev (--ast) build failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(devExe).CombinedOutput(); err != nil {
		t.Fatalf("dev (--ast) conformance failed: %v\n%s", err, string(out))
	}
}
