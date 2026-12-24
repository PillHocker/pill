package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompilerPhase2Demo(t *testing.T) {
	bin := buildCompilerBinary(t)
	cmd := exec.Command(bin, "phase2-demo")
	out, err := cmd.CombinedOutput()
	s := string(out)
	if err != nil {
		t.Fatalf("phase2-demo failed: %v\n%s", err, s)
	}
	wants := []string{
		"comptime_loop_sum: 55",
		"comptime_vec_i64_size: 24",
		"comptime_result_u16_i32_size: 16",
		"no_alloc_clean_violations: 0",
		"no_alloc_caught_violations: 1",
		"mir_verify_errors: 0",
		"ev_load %0[0]",
		"call_indirect %3(%0, %2, %4)",
		"ev_load %0[1]",
		"fn @vec_at_inlined_no_alloc / no_alloc",
		"%4 = const 14",
	}
	for _, w := range wants {
		if !strings.Contains(s, w) {
			t.Fatalf("phase2-demo missing %q in output:\n%s", w, s)
		}
	}
	t.Logf("phase2-demo output:\n%s", s)
}

func TestCompilerMIRLoweringAndOpt(t *testing.T) {
	bin := buildCompilerBinary(t)
	dir := t.TempDir()
	src := `
fn compute(x: i64) -> i64 {
	let c = 2 + 3 * 4
	100 + 200
	if x > 0 {
		return x + c
	}
	return c
}
`
	p := filepath.Join(dir, "opt.pill")
	if err := os.WriteFile(p, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "mir", p)
	out, err := cmd.CombinedOutput()
	s := string(out)
	if err != nil {
		t.Fatalf("mir failed: %v\n%s", err, s)
	}
	if !strings.Contains(s, "const 14") {
		t.Fatalf("expected constant folding of 2 + 3 * 4 -> const 14, got:\n%s", s)
	}
	if strings.Contains(s, "const 300") {
		t.Fatalf("expected DCE to remove dead 100 + 200, got:\n%s", s)
	}
}

func TestCompilerMIRLowersItself(t *testing.T) {
	bin := buildCompilerBinary(t)
	entry, err := filepath.Abs(filepath.Join("..", "compiler", "main.pill"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bin, "mir-stats", entry)
	out, err := cmd.CombinedOutput()
	s := string(out)
	if err != nil {
		t.Fatalf("compiler mir-stats failed: %v\n%s", err, s)
	}
	if !strings.Contains(s, "mir_verify_errors: 0") {
		t.Fatalf("expected mir_verify_errors: 0, got:\n%s", s)
	}
	t.Logf("compiler self-MIR stats:\n%s", s)
}
