package main

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestNativeLinuxPillcSelfHost cross-compiles compiler/main.pill to a native
// Linux ELF64 `pillc`, runs it under WSL (`version` + `run examples/hello.pill`),
// and verifies native Linux Stage 2 == Stage 3 byte-identical self-hosting.
func TestNativeLinuxPillcSelfHost(t *testing.T) {
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available")
	}
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	linBin := filepath.Join(dir, "pillc_linux")
	cmd := exec.Command(pillc, "build", "--target=linux", filepath.Join("compiler", "main.pill"), "-o", linBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cross-compile pillc --target=linux failed: %v\n%s", err, string(out))
	}

	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(linBin, "\\", "/")).Output()
	if err != nil {
		t.Skip("wsl not responding")
	}
	wslRootBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(root, "\\", "/")).Output()
	if err != nil {
		t.Skip("wsl not responding")
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))
	wslRoot := strings.TrimSpace(string(wslRootBytes))

	script := `set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp '` + wslBin + `' "$tmp/pillc1"
chmod +x "$tmp/pillc1"
cd '` + wslRoot + `'
"$tmp/pillc1" version | grep -q "pillc 0.3."
out=$("$tmp/pillc1" run examples/hello.pill)
rm -f __pill_run_tmp
[[ "$out" == "Hello, world!" ]]
"$tmp/pillc1" build compiler/main.pill -o "$tmp/pillc2"
"$tmp/pillc2" build compiler/main.pill -o "$tmp/pillc3"
h1=$(sha256sum "$tmp/pillc1" | awk '{print $1}')
h2=$(sha256sum "$tmp/pillc2" | awk '{print $1}')
h3=$(sha256sum "$tmp/pillc3" | awk '{print $1}')
[[ "$h1" == "$h2" && "$h2" == "$h3" ]]
echo "IDENTICAL:$h3"
`
	runCmd := exec.Command("wsl", "bash", "-s")
	runCmd.Stdin = strings.NewReader(script)
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("native Linux self-host test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "IDENTICAL:") {
		t.Fatalf("unexpected output: %s", string(out))
	}
}

// TestGoBootstrapLinuxELF64SelfHost verifies that the Go stage-0 compiler itself
// can bootstrap compiler/main.pill directly to a native Linux ELF64 binary (no Windows PE needed),
// and that the resulting stage-1 binary produces byte-identical stage-2 and stage-3 Linux compilers.
func TestGoBootstrapLinuxELF64SelfHost(t *testing.T) {
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available")
	}
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	stage1 := filepath.Join(dir, "stage1_linux")
	if err := compileFileTarget(filepath.Join(root, "compiler", "main.pill"), stage1, true); err != nil {
		t.Fatalf("Go stage-0 CompileToELF failed: %v", err)
	}

	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(stage1, "\\", "/")).Output()
	if err != nil {
		t.Skip("wsl not responding")
	}
	wslRootBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(root, "\\", "/")).Output()
	if err != nil {
		t.Skip("wsl not responding")
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))
	wslRoot := strings.TrimSpace(string(wslRootBytes))

	script := `set -euo pipefail
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp '` + wslBin + `' "$tmp/stage1"
chmod +x "$tmp/stage1"
cd '` + wslRoot + `'
"$tmp/stage1" build compiler/main.pill -o "$tmp/stage2"
chmod +x "$tmp/stage2"
"$tmp/stage2" build compiler/main.pill -o "$tmp/stage3"
chmod +x "$tmp/stage3"
h2=$(sha256sum "$tmp/stage2" | awk '{print $1}')
h3=$(sha256sum "$tmp/stage3" | awk '{print $1}')
[[ "$h2" == "$h3" ]]
echo "GO_LINUX_SELFHOST_OK:$h3"
`
	runCmd := exec.Command("wsl", "bash", "-s")
	runCmd.Stdin = strings.NewReader(script)
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("Go stage-0 Linux bootstrap test failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "GO_LINUX_SELFHOST_OK:") {
		t.Fatalf("unexpected output: %s", string(out))
	}
}
