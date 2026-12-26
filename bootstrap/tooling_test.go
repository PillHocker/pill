package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestToolingPillarA(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	// 1. `pillc pkg init`, `pillc pkg lock`, `pillc pkg check` (and detect tamper)
	cmdInit := exec.Command(pillc, "pkg", "init", "demo-svc")
	cmdInit.Dir = dir
	if out, err := cmdInit.CombinedOutput(); err != nil {
		t.Fatalf("pillc pkg init failed: %v\n%s", err, string(out))
	}
	depFile := filepath.Join(dir, "helper.pill")
	if err := os.WriteFile(depFile, []byte("pub fn answer() -> i64 { return 42 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	tomlPath := filepath.Join(dir, "pill.toml")
	tomlData := "[package]\nname = \"demo-svc\"\nversion = \"0.1.0\"\n\n[dependencies]\nhelper = { path = \"helper.pill\" }\n"
	if err := os.WriteFile(tomlPath, []byte(tomlData), 0644); err != nil {
		t.Fatal(err)
	}
	cmdLock := exec.Command(pillc, "pkg", "lock", tomlPath)
	if out, err := cmdLock.CombinedOutput(); err != nil {
		t.Fatalf("pillc pkg lock failed: %v\n%s", err, string(out))
	}
	lockBytes, err := os.ReadFile(filepath.Join(dir, "pill.lock"))
	if err != nil {
		t.Fatalf("missing pill.lock: %v", err)
	}
	if !strings.Contains(string(lockBytes), "manifest_sha256") || !strings.Contains(string(lockBytes), "helper.pill") {
		t.Fatalf("unexpected pill.lock:\n%s", string(lockBytes))
	}
	cmdCheck := exec.Command(pillc, "pkg", "check", tomlPath)
	if out, err := cmdCheck.CombinedOutput(); err != nil {
		t.Fatalf("pillc pkg check failed: %v\n%s", err, string(out))
	}
	// Mutate dependency and verify `pillc pkg check` catches hash mismatch
	if err := os.WriteFile(depFile, []byte("pub fn answer() -> i64 { return 99 }\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := exec.Command(pillc, "pkg", "check", tomlPath).Run(); err == nil {
		t.Fatalf("expected pillc pkg check to fail after modifying helper.pill")
	}

	// 2. `@test fn` discovery & runner (no main() needed!)
	testSrc := `@test
fn test_math() -> i32 {
    if 2 + 2 != 4 { return 1 }
    return 0
}

@test
fn test_loop() -> i32 {
    var s: usize = 0
    for i in 0..5 { s += i }
    if s != 10 { return 1 }
    return 0
}
`
	testPath := filepath.Join(dir, "unit_pass.pill")
	if err := os.WriteFile(testPath, []byte(testSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmdTest := exec.Command(pillc, "test", testPath)
	cmdTest.Dir = dir
	if out, err := cmdTest.CombinedOutput(); err != nil {
		t.Fatalf("pillc test (passing @test fns) failed: %v\n%s", err, string(out))
	}

	failSrc := `@test
fn test_ok() -> i32 { return 0 }

@test
fn test_bad() -> i32 { return 1 }
`
	failPath := filepath.Join(dir, "unit_fail.pill")
	if err := os.WriteFile(failPath, []byte(failSrc), 0644); err != nil {
		t.Fatal(err)
	}
	cmdFail := exec.Command(pillc, "test", failPath)
	cmdFail.Dir = dir
	if err := cmdFail.Run(); err == nil {
		t.Fatalf("expected pillc test to fail when @test fn returns non-zero")
	}

	// 3. LSP `textDocument/completion`
	uri := "file:///" + strings.ReplaceAll(filepath.Join(dir, "comp.pill"), "\\", "/")
	compSrc := "fn compute_sum(a: i64) -> i64 { return a }\nfn main() -> i32 {\n    let x = comp\n    return 0\n}\n"
	var input bytes.Buffer
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{}}))
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0", "method": "textDocument/didOpen",
		"params": map[string]any{"textDocument": map[string]any{"uri": uri, "languageId": "pill", "version": 1, "text": compSrc}},
	}))
	input.Write(lspFrame(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "textDocument/completion",
		"params": map[string]any{"textDocument": map[string]any{"uri": uri}, "position": map[string]any{"line": 2, "character": 15}},
	}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "shutdown", "params": nil}))
	input.Write(lspFrame(map[string]any{"jsonrpc": "2.0", "method": "exit", "params": nil}))
	lspCmd := exec.Command(pillc, "lsp")
	lspCmd.Stdin = &input
	outBytes, err := lspCmd.Output()
	if err != nil {
		t.Fatalf("pillc lsp failed: %v", err)
	}
	msgs, err := lspReadAllMessages(bytes.NewReader(outBytes))
	if err != nil {
		t.Fatalf("parse LSP output: %v", err)
	}
	foundComp := false
	for _, m := range msgs {
		if idf, ok := m["id"].(float64); ok && int(idf) == 2 {
			items, _ := m["result"].([]any)
			for _, it := range items {
				if im, ok := it.(map[string]any); ok && im["label"] == "compute_sum" {
					foundComp = true
				}
			}
		}
	}
	if !foundComp {
		t.Fatalf("expected completion item 'compute_sum', got: %+v", msgs)
	}
}
