package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestArm64ElfAndMachO(t *testing.T) {
	pillc := buildCompilerBinary(t)
	dir := t.TempDir()

	src := `@noinline
fn fib(n: i64) -> i64 {
    if n < 2 { return n }
    return fib(n - 1) + fib(n - 2)
}

fn main() -> i32 {
    var s: i64 = 0
    for i in 0..8 {
        s += fib(i64(i))
    }
    return i32(s)
}
`
	srcPath := filepath.Join(dir, "arm_demo.pill")
	if err := os.WriteFile(srcPath, []byte(src), 0644); err != nil {
		t.Fatal(err)
	}

	// 1. ARM64 Linux ELF64
	elfPath := filepath.Join(dir, "arm_demo_linux.elf")
	if out, err := exec.Command(pillc, "build", "--target=arm64-linux", srcPath, "-o", elfPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=arm64-linux failed: %v\n%s", err, string(out))
	}
	elfData, err := os.ReadFile(elfPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(elfData) < 0x1020 || !bytes.Equal(elfData[:4], []byte{0x7f, 'E', 'L', 'F'}) {
		t.Fatalf("invalid ELF64 header")
	}
	eMachine := binary.LittleEndian.Uint16(elfData[18:20])
	if eMachine != 0xB7 {
		t.Fatalf("expected EM_AARCH64 (0xB7), got 0x%X", eMachine)
	}

	// Verify with readelf in WSL if available
	if _, err := exec.LookPath("wsl"); err == nil {
		if wslElfBytes, err := exec.Command("wsl", "wslpath", "-a", strings.ReplaceAll(elfPath, "\\", "/")).Output(); err == nil {
			wslElf := strings.TrimSpace(string(wslElfBytes))
			cmd := exec.Command("wsl", "bash", "-s")
			cmd.Stdin = strings.NewReader("readelf -h '" + wslElf + "'\n")
			out, err := cmd.CombinedOutput()
			if err != nil || !strings.Contains(string(out), "AArch64") {
				t.Fatalf("readelf did not report AArch64:\n%s", string(out))
			}
		}
	}

	// 2. macOS ARM64 Mach-O 64-bit + ad-hoc SHA-256 LC_CODE_SIGNATURE
	machoPath := filepath.Join(dir, "arm_demo_macos")
	if out, err := exec.Command(pillc, "build", "--target=arm64-macos", srcPath, "-o", machoPath).CombinedOutput(); err != nil {
		t.Fatalf("build --target=arm64-macos failed: %v\n%s", err, string(out))
	}
	mData, err := os.ReadFile(machoPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(mData) < 0x4000 {
		t.Fatalf("Mach-O too small: %d bytes", len(mData))
	}
	magic := binary.LittleEndian.Uint32(mData[0:4])
	cputype := binary.LittleEndian.Uint32(mData[4:8])
	filetype := binary.LittleEndian.Uint32(mData[12:16])
	ncmds := binary.LittleEndian.Uint32(mData[16:20])
	if magic != 0xFEEDFACF || cputype != 0x0100000C || filetype != 2 || ncmds != 6 {
		t.Fatalf("unexpected Mach-O header: magic=0x%X cpu=0x%X type=%d ncmds=%d", magic, cputype, filetype, ncmds)
	}

	// Locate LC_CODE_SIGNATURE (0x1D) and verify SHA-256 page hashes against Go's crypto/sha256!
	off := 32
	var sigOff, sigSz uint32
	for i := uint32(0); i < ncmds; i++ {
		cmdID := binary.LittleEndian.Uint32(mData[off : off+4])
		cmdSz := binary.LittleEndian.Uint32(mData[off+4 : off+8])
		if cmdID == 0x1D {
			sigOff = binary.LittleEndian.Uint32(mData[off+8 : off+12])
			sigSz = binary.LittleEndian.Uint32(mData[off+12 : off+16])
		}
		off += int(cmdSz)
	}
	if sigOff == 0 || sigSz == 0 || int(sigOff+sigSz) > len(mData) {
		t.Fatalf("invalid LC_CODE_SIGNATURE off=%d sz=%d len=%d", sigOff, sigSz, len(mData))
	}
	sb := mData[sigOff : sigOff+sigSz]
	if binary.BigEndian.Uint32(sb[0:4]) != 0xFADE0CC0 {
		t.Fatalf("bad SuperBlob magic: 0x%X", binary.BigEndian.Uint32(sb[0:4]))
	}
	cd := sb[20:]
	if binary.BigEndian.Uint32(cd[0:4]) != 0xFADE0C02 {
		t.Fatalf("bad CodeDirectory magic: 0x%X", binary.BigEndian.Uint32(cd[0:4]))
	}
	hashOff := binary.BigEndian.Uint32(cd[16:20])
	nPages := binary.BigEndian.Uint32(cd[28:32])
	codeLimit := binary.BigEndian.Uint32(cd[32:36])
	if codeLimit != sigOff {
		t.Fatalf("codeLimit %d != sigOff %d", codeLimit, sigOff)
	}
	for p := uint32(0); p < nPages; p++ {
		start := int(p) * 4096
		end := start + 4096
		if end > int(codeLimit) {
			end = int(codeLimit)
		}
		want := sha256.Sum256(mData[start:end])
		got := cd[hashOff+p*32 : hashOff+(p+1)*32]
		if !bytes.Equal(got, want[:]) {
			t.Fatalf("SHA-256 mismatch on Mach-O page %d: want %x, got %x", p, want, got)
		}
	}
}
