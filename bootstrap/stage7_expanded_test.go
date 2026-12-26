package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage7MlKernelsAndClusterMesh(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `import std.ml.kernels
import std.cluster.mesh
import std.cluster.wire

extern "C" fn GetProcessHeap() -> i64
extern "C" fn HeapAlloc(h: i64, flags: u32, bytes: u64) -> *mut u8
extern "C" fn HeapFree(h: i64, flags: u32, p: *mut u8) -> i32

fn main() -> i32 {
    let heap = GetProcessHeap()

    // 1. ML GEMM 2x2 f32: [[1,2],[3,4]] * [[5,6],[7,8]] = [[19,22],[43,50]]
    let a = HeapAlloc(heap, 8, 16) as *mut f32
    let b = HeapAlloc(heap, 8, 16) as *mut f32
    let c = HeapAlloc(heap, 8, 16) as *mut f32
    a[0] = 1.0; a[1] = 2.0; a[2] = 3.0; a[3] = 4.0
    b[0] = 5.0; b[1] = 6.0; b[2] = 7.0; b[3] = 8.0
    ml_gemm_f32(a as *f32, b as *f32, c, 2, 2, 2)
    if i64(c[0]) != 19 or i64(c[1]) != 22 or i64(c[2]) != 43 or i64(c[3]) != 50 { return 1 }

    // 2. ReLU + ReLU grad
    a[0] = -2.0; a[1] = 3.0; a[2] = 0.0; a[3] = 5.0
    ml_relu_f32(a as *f32, c, 4)
    if i64(c[0]) != 0 or i64(c[1]) != 3 or i64(c[2]) != 0 or i64(c[3]) != 5 { return 2 }

    // 3. SGD step
    let w = HeapAlloc(heap, 8, 16) as *mut f64
    let g = HeapAlloc(heap, 8, 16) as *mut f64
    w[0] = 10.0; w[1] = 20.0
    g[0] = 2.0; g[1] = 4.0
    ml_sgd_step_f64(w, g as *f64, 0.5, 2)
    if i64(w[0]) != 9 or i64(w[1]) != 18 { return 3 }

    // 4. ClusterMesh routing, failover, and backpressure
    var mesh = mesh_new(3, 2)
    mesh_mark_down(inout mesh, 1)
    let n0 = mesh_acquire_node(inout mesh)
    let n1 = mesh_acquire_node(inout mesh)
    let n2 = mesh_acquire_node(inout mesh) // hits max_inflight=2 backpressure
    if n0 != 0 or n1 != 2 or n2 != -1 { return 4 }
    if mesh.rejected_backpressure != 1 { return 5 }
    mesh_release_node(inout mesh)
    let n3 = mesh_acquire_node(inout mesh)
    if n3 != 0 { return 6 }

    HeapFree(heap, 0, a as *mut u8); HeapFree(heap, 0, b as *mut u8); HeapFree(heap, 0, c as *mut u8)
    HeapFree(heap, 0, w as *mut u8); HeapFree(heap, 0, g as *mut u8)
    return 0
}
`
	srcPath := filepath.Join(dir, "s7_ml_mesh.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "run", srcPath)
	cmd.Dir = ".."
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("s7 ml/mesh test failed: %v\n%s", err, string(out))
	}
}

func TestStage7GradF32AndCertVerified(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@grad
@verify
pea fn loss_f32(w: f32, x: f32, y: f32) -> f32 {
    let d = w * x - y
    return d * d
}

fn main() -> i32 {
    return i32(loss_f32(2.0, 3.0, 4.0))
}
`
	srcPath := filepath.Join(dir, "grad_cert.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	mirOut, err := exec.Command(pillc, "mir", srcPath).CombinedOutput()
	if err != nil {
		t.Fatalf("mir grad_cert failed: %v\n%s", err, string(mirOut))
	}
	if !strings.Contains(string(mirOut), "fn @grad_loss_f32") {
		t.Fatalf("expected synthesized fn @grad_loss_f32 in MIR, got:\n%s", string(mirOut))
	}

	certOut, err := exec.Command(pillc, "build", "--cert", srcPath, "-o", filepath.Join(dir, "grad_cert.exe")).CombinedOutput()
	if err != nil {
		t.Fatalf("build --cert failed: %v\n%s", err, string(certOut))
	}
	if !strings.Contains(string(certOut), `"verified":true`) || !strings.Contains(string(certOut), `"no_alloc":true`) {
		t.Fatalf("expected verified:true and no_alloc:true in --cert report, got:\n%s", string(certOut))
	}
}
