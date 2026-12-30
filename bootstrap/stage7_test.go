package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage7AutodiffAndDual64(t *testing.T) {
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	// 1. MIR reverse-mode `@grad` synthesis (`pillc mir` shows synthesized `fn @grad_quad`)
	gradSrc := `@grad
fn quad(x: f64, y: f64) -> f64 {
    return x * x + x * y - y
}

fn main() -> i32 {
    return 0
}
`
	gradPath := filepath.Join(dir, "grad_demo.pill")
	if err := os.WriteFile(gradPath, []byte(gradSrc), 0644); err != nil {
		t.Fatal(err)
	}
	mirOut, err := exec.Command(pillc, "mir", gradPath).CombinedOutput()
	if err != nil {
		t.Fatalf("pillc mir on @grad failed: %v\n%s", err, string(mirOut))
	}
	if !strings.Contains(string(mirOut), "fn @grad_quad") {
		t.Fatalf("expected synthesized fn @grad_quad in MIR, got:\n%s", string(mirOut))
	}

	// 2. Runtime forward-mode Dual64 autodiff
	rtSrc := `import std.ml.autodiff { * }

fn main() -> i32 {
    // f(x) = (x*x + 3*x) / (x + 1) at x=2 -> val = 10/3, f'(2) = 11/9
    let x = dual_var(2.0)
    let num = dual_add(dual_mul(x, x), dual_mul(dual_const(3.0), x))
    let den = dual_add(x, dual_const(1.0))
    let res = dual_div(num, den)
    let err_v = res.val - (10.0 / 3.0)
    let err_d = res.dot - (11.0 / 9.0)
    if err_v > 1e-9 or err_v < -1e-9 { return 1 }
    if err_d > 1e-9 or err_d < -1e-9 { return 2 }
    return 0
}
`
	rtPath := filepath.Join(dir, "stage7_rt.pill")
	rtExe := filepath.Join(dir, "stage7_rt.exe")
	if err := os.WriteFile(rtPath, []byte(rtSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(pillc, "build", rtPath, "-o", rtExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build stage7_rt failed: %v\n%s", err, string(out))
	}
	if out, err := exec.Command(rtExe).CombinedOutput(); err != nil {
		t.Fatalf("run stage7_rt failed: %v\n%s", err, string(out))
	}
}
