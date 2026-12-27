package main

import (
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// TestLinuxZeroLibcHttpServer compiles examples/http_server_linux.pill to a standalone
// Linux ELF64 binary, launches it in WSL, hits it with real `curl` requests (/, /health, /missing),
// and verifies real HTTP/1.1 status codes and bodies over loopback TCP.
func TestLinuxZeroLibcHttpServer(t *testing.T) {
	if _, err := exec.LookPath("wsl"); err != nil {
		t.Skip("wsl not available")
	}
	if err := exec.Command("wsl", "which", "curl").Run(); err != nil {
		t.Skip("curl not installed in WSL")
	}
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	srvBin := filepath.Join(dir, "http_srv")
	cmd := exec.Command(pillc, "build", "--target=linux", filepath.Join("examples", "http_server_linux.pill"), "-o", srvBin)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build http_server_linux.pill failed: %v\n%s", err, string(out))
	}

	wslBinBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(srvBin, "\\", "/")).Output()
	if err != nil {
		t.Skip("wslpath failed")
	}
	wslBin := strings.TrimSpace(string(wslBinBytes))

	script := `set -euo pipefail
f=$(mktemp)
trap 'rm -f "$f"' EXIT
cp '` + wslBin + `' "$f"
chmod +x "$f"
"$f" &
srv_pid=$!
sleep 0.15
r1=$(curl -sS -w "|%{http_code}" http://127.0.0.1:18089/)
r2=$(curl -sS -w "|%{http_code}" http://127.0.0.1:18089/health)
r3=$(curl -sS -w "|%{http_code}" http://127.0.0.1:18089/missing)
wait "$srv_pid"
echo "R1=$r1"
echo "R2=$r2"
echo "R3=$r3"
`
	runCmd := exec.Command("wsl", "bash", "-s")
	runCmd.Stdin = strings.NewReader(script)
	out, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("live HTTP server curl test failed: %v\n%s", err, string(out))
	}
	outStr := string(out)
	if !strings.Contains(outStr, "Hello from Pill HTTP/1.1!") || !strings.Contains(outStr, "|200") {
		t.Fatalf("unexpected / response:\n%s", outStr)
	}
	if !strings.Contains(outStr, `{"status":"ok"}`) {
		t.Fatalf("unexpected /health response:\n%s", outStr)
	}
	if !strings.Contains(outStr, "not found") || !strings.Contains(outStr, "|404") {
		t.Fatalf("unexpected /missing response:\n%s", outStr)
	}
}

// TestWindowsWinsock2HttpServer compiles examples/http_server_win.pill to a standalone
// Windows PE32+ binary importing ws2_32.dll directly, launches it natively on Windows,
// and hits it with real Go net/http GET requests (/, /health, /missing).
func TestWindowsWinsock2HttpServer(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows-only test")
	}
	pillc := buildCompilerBinary(t)
	root := filepath.Dir(mustGetwd(t))
	dir := t.TempDir()

	srvExe := filepath.Join(dir, "http_srv.exe")
	cmd := exec.Command(pillc, "build", filepath.Join("examples", "http_server_win.pill"), "-o", srvExe)
	cmd.Dir = root
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build http_server_win.pill failed: %v\n%s", err, string(out))
	}

	srv := exec.Command(srvExe)
	if err := srv.Start(); err != nil {
		t.Fatalf("failed to start http_srv.exe: %v", err)
	}
	defer func() {
		if srv.Process != nil {
			_ = srv.Process.Kill()
		}
	}()

	client := &http.Client{Timeout: 3 * time.Second}
	var resp1 *http.Response
	var err error
	for i := 0; i < 20; i++ {
		resp1, err = client.Get("http://127.0.0.1:18090/")
		if err == nil {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err != nil {
		t.Fatalf("GET / failed: %v", err)
	}
	b1, _ := io.ReadAll(resp1.Body)
	resp1.Body.Close()
	if resp1.StatusCode != 200 || !strings.Contains(string(b1), "Hello from Pill Windows HTTP/1.1!") {
		t.Fatalf("GET / = %d %q", resp1.StatusCode, string(b1))
	}

	resp2, err := client.Get("http://127.0.0.1:18090/health")
	if err != nil {
		t.Fatalf("GET /health failed: %v", err)
	}
	b2, _ := io.ReadAll(resp2.Body)
	resp2.Body.Close()
	if resp2.StatusCode != 200 || !strings.Contains(string(b2), `{"status":"ok"}`) {
		t.Fatalf("GET /health = %d %q", resp2.StatusCode, string(b2))
	}

	resp3, err := client.Get("http://127.0.0.1:18090/missing")
	if err != nil {
		t.Fatalf("GET /missing failed: %v", err)
	}
	b3, _ := io.ReadAll(resp3.Body)
	resp3.Body.Close()
	if resp3.StatusCode != 404 || !strings.Contains(string(b3), "not found") {
		t.Fatalf("GET /missing = %d %q", resp3.StatusCode, string(b3))
	}

	if err := srv.Wait(); err != nil {
		t.Fatalf("http_srv.exe exited with error: %v", err)
	}
}
