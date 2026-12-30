package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
)

const (
	peImageBase    uint64 = 0x140000000
	peSectionAlign uint32 = 0x1000
	peFileAlign    uint32 = 0x200
	peHeaderSize   uint32 = 0x200
	peTextRVA      uint32 = 0x1000
)

func alignUpU32(n, a uint32) uint32 {
	if a <= 1 {
		return n
	}
	return (n + a - 1) &^ (a - 1)
}

// ImportTable describes imports from kernel32.dll
var winKernel32Imports = []string{
	"ExitProcess",
	"GetStdHandle",
	"WriteFile",
	"ReadFile",
	"CreateFileA",
	"CloseHandle",
	"GetFileSizeEx",
	"GetProcessHeap",
	"HeapAlloc",
	"HeapFree",
	"GetCommandLineA",
	"CreateProcessA",
	"WaitForSingleObject",
	"GetExitCodeProcess",
	"DeleteFileA",
}

func importSlot(name string) (int, bool) {
	for i, n := range winKernel32Imports {
		if n == name {
			return i, true
		}
	}
	return -1, false
}

// BuildIData constructs the .idata section bytes for kernel32.dll.
// Returns the raw section bytes, the IAT RVA (relative to image base), IDT size, and IAT size.
func buildIData(idataRVA uint32, imports []string) (raw []byte, iatRVA, idtSize, iatSize uint32) {
	n := len(imports)
	// Layout inside .idata:
	// [0]                    : IDT (2 * 20 = 40 bytes: kernel32 entry + null entry)
	// [40]                   : ILT ((n+1) * 8 bytes)
	// [40 + (n+1)*8]         : IAT ((n+1) * 8 bytes)
	// [hintNamesOff]         : Hint/Name entries (2-byte hint=0 + name + \0, aligned to 2)
	// [dllNameOff]           : "kernel32.dll\0"
	idtSize = 40
	iltOff := idtSize
	tableBytes := uint32((n + 1) * 8)
	iatOff := iltOff + tableBytes
	hintNamesOff := iatOff + tableBytes

	var hintBuf bytes.Buffer
	hintRVAs := make([]uint64, n)
	for i, name := range imports {
		if hintBuf.Len()%2 != 0 {
			hintBuf.WriteByte(0)
		}
		hintRVAs[i] = uint64(idataRVA + hintNamesOff + uint32(hintBuf.Len()))
		hintBuf.Write([]byte{0, 0}) // hint = 0
		hintBuf.WriteString(name)
		hintBuf.WriteByte(0)
	}
	if hintBuf.Len()%2 != 0 {
		hintBuf.WriteByte(0)
	}
	dllNameOff := hintNamesOff + uint32(hintBuf.Len())
	dllName := []byte("kernel32.dll\x00")

	total := dllNameOff + uint32(len(dllName))
	buf := make([]byte, total)

	// IDT entry 0 (kernel32.dll)
	binary.LittleEndian.PutUint32(buf[0:4], idataRVA+iltOff)       // OriginalFirstThunk (ILT)
	binary.LittleEndian.PutUint32(buf[12:16], idataRVA+dllNameOff) // Name RVA
	binary.LittleEndian.PutUint32(buf[16:20], idataRVA+iatOff)     // FirstThunk (IAT)

	// ILT and IAT entries
	for i := 0; i < n; i++ {
		binary.LittleEndian.PutUint64(buf[iltOff+uint32(i*8):], hintRVAs[i])
		binary.LittleEndian.PutUint64(buf[iatOff+uint32(i*8):], hintRVAs[i])
	}

	copy(buf[hintNamesOff:], hintBuf.Bytes())
	copy(buf[dllNameOff:], dllName)

	return buf, idataRVA + iatOff, idtSize, tableBytes
}

func WritePE32Plus(outPath string, code *CodeBuf, rdata []byte) error {
	if len(rdata) == 0 {
		rdata = []byte{0} // keep non-empty section
	}
	textVSize := uint32(len(code.Bytes))
	textRawSize := alignUpU32(textVSize, peFileAlign)
	rdataRVA := peTextRVA + alignUpU32(textVSize, peSectionAlign)
	rdataVSize := uint32(len(rdata))
	rdataRawSize := alignUpU32(rdataVSize, peFileAlign)
	idataRVA := rdataRVA + alignUpU32(rdataVSize, peSectionAlign)

	idata, iatRVA, idtSize, iatSize := buildIData(idataRVA, winKernel32Imports)
	idataVSize := uint32(len(idata))
	idataRawSize := alignUpU32(idataVSize, peFileAlign)

	// Patch all RIP-relative relocations in .text
	code.Patch(peTextRVA, rdataRVA, iatRVA)

	relocRVA := idataRVA + alignUpU32(idataVSize, peSectionAlign)
	relocVSize := uint32(12)
	relocRawSize := alignUpU32(relocVSize, peFileAlign)
	sizeOfImage := relocRVA + alignUpU32(relocVSize, peSectionAlign)

	textFileOff := peHeaderSize
	rdataFileOff := textFileOff + textRawSize
	idataFileOff := rdataFileOff + rdataRawSize
	relocFileOff := idataFileOff + idataRawSize

	var hdr [peHeaderSize]byte

	// DOS Header (e_lfanew at 0x3C = 0x40)
	hdr[0] = 'M'
	hdr[1] = 'Z'
	binary.LittleEndian.PutUint32(hdr[0x3C:], 0x40)

	// PE Signature
	off := 0x40
	copy(hdr[off:], []byte{'P', 'E', 0, 0})
	off += 4

	// COFF File Header (20 bytes)
	binary.LittleEndian.PutUint16(hdr[off+0:], 0x8664)  // Machine: AMD64
	binary.LittleEndian.PutUint16(hdr[off+2:], 4)       // NumberOfSections (.text, .rdata, .idata, .reloc)
	binary.LittleEndian.PutUint32(hdr[off+4:], 0)       // TimeDateStamp (deterministic)
	binary.LittleEndian.PutUint32(hdr[off+8:], 0)       // PointerToSymbolTable
	binary.LittleEndian.PutUint32(hdr[off+12:], 0)      // NumberOfSymbols
	binary.LittleEndian.PutUint16(hdr[off+16:], 240)    // SizeOfOptionalHeader
	binary.LittleEndian.PutUint16(hdr[off+18:], 0x0022) // EXECUTABLE_IMAGE | LARGE_ADDRESS_AWARE
	off += 20

	// Optional Header PE32+ (240 bytes)
	opt := hdr[off : off+240]
	binary.LittleEndian.PutUint16(opt[0:], 0x020B) // Magic: PE32+
	opt[2] = 14                                    // MajorLinkerVersion
	opt[3] = 0
	binary.LittleEndian.PutUint32(opt[4:], textRawSize)                            // SizeOfCode
	binary.LittleEndian.PutUint32(opt[8:], rdataRawSize+idataRawSize+relocRawSize) // SizeOfInitializedData
	binary.LittleEndian.PutUint32(opt[16:], peTextRVA)                             // AddressOfEntryPoint (_start at offset 0)
	binary.LittleEndian.PutUint32(opt[20:], peTextRVA)                             // BaseOfCode
	binary.LittleEndian.PutUint64(opt[24:], peImageBase)                           // ImageBase
	binary.LittleEndian.PutUint32(opt[32:], peSectionAlign)                        // SectionAlignment
	binary.LittleEndian.PutUint32(opt[36:], peFileAlign)                           // FileAlignment
	binary.LittleEndian.PutUint16(opt[40:], 6)                                     // MajorOSVersion
	binary.LittleEndian.PutUint16(opt[48:], 6)                                     // MajorSubsystemVersion
	binary.LittleEndian.PutUint32(opt[56:], sizeOfImage)                           // SizeOfImage
	binary.LittleEndian.PutUint32(opt[60:], peHeaderSize)                          // SizeOfHeaders
	binary.LittleEndian.PutUint16(opt[68:], 3)                                     // Subsystem: CUI (console)
	binary.LittleEndian.PutUint16(opt[70:], 0x8560)                                // DllCharacteristics: HIGH_ENTROPY_VA | DYNAMIC_BASE | NX_COMPAT | NO_SEH | TERMINAL_SERVER_AWARE
	binary.LittleEndian.PutUint64(opt[72:], 0x00800000)                            // SizeOfStackReserve (8 MB)
	binary.LittleEndian.PutUint64(opt[80:], 0x00010000)                            // SizeOfStackCommit (64 KB)
	binary.LittleEndian.PutUint64(opt[88:], 0x00100000)                            // SizeOfHeapReserve (1 MB)
	binary.LittleEndian.PutUint64(opt[96:], 0x00001000)                            // SizeOfHeapCommit (4 KB)
	binary.LittleEndian.PutUint32(opt[108:], 16)                                   // NumberOfRvaAndSizes

	// DataDirectory[1]: Import Table
	binary.LittleEndian.PutUint32(opt[112+1*8:], idataRVA)
	binary.LittleEndian.PutUint32(opt[112+1*8+4:], idtSize)
	// DataDirectory[5]: Base Relocation Table (required for OS ASLR)
	binary.LittleEndian.PutUint32(opt[112+5*8:], relocRVA)
	binary.LittleEndian.PutUint32(opt[112+5*8+4:], relocVSize)
	// DataDirectory[12]: IAT
	binary.LittleEndian.PutUint32(opt[112+12*8:], iatRVA)
	binary.LittleEndian.PutUint32(opt[112+12*8+4:], iatSize)
	off += 240

	writeSec := func(name string, vsize, rva, rawSize, rawPtr, chars uint32) {
		sec := hdr[off : off+40]
		copy(sec[0:8], []byte(name))
		binary.LittleEndian.PutUint32(sec[8:], vsize)
		binary.LittleEndian.PutUint32(sec[12:], rva)
		binary.LittleEndian.PutUint32(sec[16:], rawSize)
		binary.LittleEndian.PutUint32(sec[20:], rawPtr)
		binary.LittleEndian.PutUint32(sec[36:], chars)
		off += 40
	}

	writeSec(".text", textVSize, peTextRVA, textRawSize, textFileOff, 0x60000020)
	writeSec(".rdata", rdataVSize, rdataRVA, rdataRawSize, rdataFileOff, 0x40000040)
	writeSec(".idata", idataVSize, idataRVA, idataRawSize, idataFileOff, 0xC0000040)
	writeSec(".reloc", relocVSize, relocRVA, relocRawSize, relocFileOff, 0x42000040)

	// Assemble final image
	out := make([]byte, relocFileOff+relocRawSize)
	copy(out[0:], hdr[:])
	copy(out[textFileOff:], code.Bytes)
	copy(out[rdataFileOff:], rdata)
	copy(out[idataFileOff:], idata)
	binary.LittleEndian.PutUint32(out[relocFileOff+0:], peTextRVA)
	binary.LittleEndian.PutUint32(out[relocFileOff+4:], relocVSize)
	binary.LittleEndian.PutUint16(out[relocFileOff+8:], 0)
	binary.LittleEndian.PutUint16(out[relocFileOff+10:], 0)

	if err := os.WriteFile(outPath, out, 0755); err != nil {
		return fmt.Errorf("write %s: %w", outPath, err)
	}
	return nil
}
