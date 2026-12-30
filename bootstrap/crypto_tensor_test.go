package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestStdlibCryptoAndTensor(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	src := `import std.crypto.sha256 { * }
import std.gpu.tensor { * }
import std.core.str { * }

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

fn main() -> i32 {
    unsafe {
        let heap = GetProcessHeap()
        let work = HeapAlloc(heap, 8, 320)
        let dig = HeapAlloc(heap, 8, 32)
        let hex = HeapAlloc(heap, 8, 64)

        // 1. NIST FIPS 180-4 SHA-256("")
        sha256_digest_noalloc("", work, dig)
        sha256_to_hex(dig as *u8, hex)
        if not str_eq(hex[0..64], "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855") {
            return 1
        }

        // 2. NIST FIPS 180-4 SHA-256("abc")
        sha256_digest_noalloc("abc", work, dig)
        sha256_to_hex(dig as *u8, hex)
        if not str_eq(hex[0..64], "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad") {
            return 2
        }

        // 3. Strided Tensor2D transpose + matmul
        let a_mem = HeapAlloc(heap, 8, 64) as *mut f64
        let b_mem = HeapAlloc(heap, 8, 64) as *mut f64
        let c_mem = HeapAlloc(heap, 8, 64) as *mut f64
        var a = tensor2d_new(a_mem, 2, 2)
        var b = tensor2d_new(b_mem, 2, 2)
        var c = tensor2d_new(c_mem, 2, 2)
        // A = [[1, 2], [3, 4]], B = [[5, 6], [7, 8]]
        tensor2d_set(inout a, 0, 0, 1.0); tensor2d_set(inout a, 0, 1, 2.0)
        tensor2d_set(inout a, 1, 0, 3.0); tensor2d_set(inout a, 1, 1, 4.0)
        tensor2d_set(inout b, 0, 0, 5.0); tensor2d_set(inout b, 0, 1, 6.0)
        tensor2d_set(inout b, 1, 0, 7.0); tensor2d_set(inout b, 1, 1, 8.0)

        // Zero-copy transpose of B: B^T = [[5, 7], [6, 8]]
        let bt = tensor2d_transpose(b)
        // A * B^T = [[17, 23], [39, 53]]
        tensor2d_matmul(a, bt, inout c)
        if tensor2d_get(c, 0, 0) != 17.0 { return 3 }
        if tensor2d_get(c, 0, 1) != 23.0 { return 4 }
        if tensor2d_get(c, 1, 0) != 39.0 { return 5 }
        if tensor2d_get(c, 1, 1) != 53.0 { return 6 }

        HeapFree(heap, 0, work)
        HeapFree(heap, 0, dig)
        HeapFree(heap, 0, hex)
        HeapFree(heap, 0, a_mem as *mut u8)
        HeapFree(heap, 0, b_mem as *mut u8)
        HeapFree(heap, 0, c_mem as *mut u8)
        return 0
    }
}
`
	srcPath := filepath.Join(dir, "crypto_tensor.pill")
	exePath := filepath.Join(dir, "crypto_tensor.exe")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "build", srcPath, "-o", exePath)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build crypto_tensor failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(exePath).CombinedOutput(); err != nil {
		t.Fatalf("run crypto_tensor failed: %v\n%s", err, string(out))
	}
}
