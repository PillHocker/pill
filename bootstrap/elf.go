package main

import (
	"encoding/binary"
	"os"
)

const (
	elfBaseVAddr uint64 = 0
	elfPageSize  uint32 = 0x1000
	elfTextOff   uint32 = 0x1000
)

func isLinuxSyscallExtern(name string) bool {
	switch name {
	case "exit", "ExitProcess", "exit_group",
		"read", "write", "open", "close", "lseek",
		"mmap", "mprotect", "munmap", "brk", "getpid",
		"fork", "execve", "wait4", "chmod", "unlink", "syscall":
		return true
	}
	return false
}

func emitLinuxSyscallStub(cb *CodeBuf, name string) bool {
	switch name {
	case "exit", "ExitProcess", "exit_group":
		cb.MovRI64(RAX, 231)
		cb.emit(0x0F, 0x05)
		cb.emit(0xF4)
		return true
	case "read":
		cb.MovRI64(RAX, 0)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "write":
		cb.MovRI64(RAX, 1)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "open":
		cb.MovRI64(RAX, 2)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "close":
		cb.MovRI64(RAX, 3)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "lseek":
		cb.MovRI64(RAX, 8)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "mmap":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 9)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "mprotect":
		cb.MovRI64(RAX, 10)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "munmap":
		cb.MovRI64(RAX, 11)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "brk":
		cb.MovRI64(RAX, 12)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "getpid":
		cb.MovRI64(RAX, 39)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "fork":
		cb.MovRI64(RAX, 57)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "execve":
		cb.MovRI64(RAX, 59)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "wait4":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 61)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "chmod":
		cb.MovRI64(RAX, 90)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "unlink":
		cb.MovRI64(RAX, 87)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "syscall":
		cb.MovRR(RAX, RDI)
		cb.MovRR(RDI, RSI)
		cb.MovRR(RSI, RDX)
		cb.MovRR(RDX, RCX)
		cb.MovRR(R10, R8)
		cb.MovRR(R8, R9)
		cb.Load(R9, RSP, 8, 8, false)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	}
	return false
}

// WriteELF64 emits a standalone static Linux x86-64 ELF64 executable (zero libc, zero linker).
func WriteELF64(outPath string, code *CodeBuf, rdata []byte) error {
	if len(rdata) == 0 {
		rdata = []byte{0}
	}
	textSize := uint32(len(code.Bytes))
	textAligned := alignUpU32(textSize, elfPageSize)
	rdataOff := elfTextOff + textAligned
	rdataSize := uint32(len(rdata))

	code.Patch(elfTextOff, rdataOff, 0)

	totalSize := int(rdataOff + rdataSize)
	buf := make([]byte, totalSize)

	// ELF64 Header (64 bytes)
	buf[0] = 0x7F
	buf[1] = 'E'
	buf[2] = 'L'
	buf[3] = 'F'
	buf[4] = 2                                                               // ELFCLASS64
	buf[5] = 1                                                               // ELFDATA2LSB
	buf[6] = 1                                                               // EV_CURRENT
	buf[7] = 0                                                               // ELFOSABI_NONE
	binary.LittleEndian.PutUint16(buf[16:], 3)                               // ET_DYN (static PIE)
	binary.LittleEndian.PutUint16(buf[18:], 62)                              // EM_X86_64
	binary.LittleEndian.PutUint32(buf[20:], 1)                               // EV_CURRENT
	binary.LittleEndian.PutUint64(buf[24:], elfBaseVAddr+uint64(elfTextOff)) // e_entry
	binary.LittleEndian.PutUint64(buf[32:], 64)                              // e_phoff
	binary.LittleEndian.PutUint64(buf[40:], 0)                               // e_shoff
	binary.LittleEndian.PutUint32(buf[48:], 0)                               // e_flags
	binary.LittleEndian.PutUint16(buf[52:], 64)                              // e_ehsize
	binary.LittleEndian.PutUint16(buf[54:], 56)                              // e_phentsize
	binary.LittleEndian.PutUint16(buf[56:], 4)                               // e_phnum
	binary.LittleEndian.PutUint16(buf[58:], 64)                              // e_shentsize
	binary.LittleEndian.PutUint16(buf[60:], 0)                               // e_shnum
	binary.LittleEndian.PutUint16(buf[62:], 0)                               // e_shstrndx

	// PHDR 0: PT_LOAD R for ELF/program headers (non-executable)
	ph0 := buf[64 : 64+56]
	binary.LittleEndian.PutUint32(ph0[0:], 1) // PT_LOAD
	binary.LittleEndian.PutUint32(ph0[4:], 4) // PF_R
	binary.LittleEndian.PutUint64(ph0[8:], 0)
	binary.LittleEndian.PutUint64(ph0[16:], elfBaseVAddr)
	binary.LittleEndian.PutUint64(ph0[24:], elfBaseVAddr)
	binary.LittleEndian.PutUint64(ph0[32:], uint64(elfTextOff))
	binary.LittleEndian.PutUint64(ph0[40:], uint64(elfTextOff))
	binary.LittleEndian.PutUint64(ph0[48:], uint64(elfPageSize))

	// PHDR 1: PT_LOAD R|X for .text
	ph1 := buf[120 : 120+56]
	binary.LittleEndian.PutUint32(ph1[0:], 1) // PT_LOAD
	binary.LittleEndian.PutUint32(ph1[4:], 5) // PF_R | PF_X
	binary.LittleEndian.PutUint64(ph1[8:], uint64(elfTextOff))
	binary.LittleEndian.PutUint64(ph1[16:], elfBaseVAddr+uint64(elfTextOff))
	binary.LittleEndian.PutUint64(ph1[24:], elfBaseVAddr+uint64(elfTextOff))
	binary.LittleEndian.PutUint64(ph1[32:], uint64(textSize))
	binary.LittleEndian.PutUint64(ph1[40:], uint64(textSize))
	binary.LittleEndian.PutUint64(ph1[48:], uint64(elfPageSize))

	// PHDR 2: PT_LOAD R for .rdata
	ph2 := buf[176 : 176+56]
	binary.LittleEndian.PutUint32(ph2[0:], 1) // PT_LOAD
	binary.LittleEndian.PutUint32(ph2[4:], 4) // PF_R
	binary.LittleEndian.PutUint64(ph2[8:], uint64(rdataOff))
	binary.LittleEndian.PutUint64(ph2[16:], elfBaseVAddr+uint64(rdataOff))
	binary.LittleEndian.PutUint64(ph2[24:], elfBaseVAddr+uint64(rdataOff))
	binary.LittleEndian.PutUint64(ph2[32:], uint64(rdataSize))
	binary.LittleEndian.PutUint64(ph2[40:], uint64(rdataSize))
	binary.LittleEndian.PutUint64(ph2[48:], uint64(elfPageSize))

	// PHDR 3: PT_GNU_STACK R|W (disables READ_IMPLIES_EXEC; stack and mmap heap stay NX)
	ph3 := buf[232 : 232+56]
	binary.LittleEndian.PutUint32(ph3[0:], 0x6474E551) // PT_GNU_STACK
	binary.LittleEndian.PutUint32(ph3[4:], 6)          // PF_R | PF_W
	binary.LittleEndian.PutUint64(ph3[8:], 0)
	binary.LittleEndian.PutUint64(ph3[16:], 0)
	binary.LittleEndian.PutUint64(ph3[24:], 0)
	binary.LittleEndian.PutUint64(ph3[32:], 0)
	binary.LittleEndian.PutUint64(ph3[40:], 0)
	binary.LittleEndian.PutUint64(ph3[48:], 16)

	copy(buf[elfTextOff:], code.Bytes)
	copy(buf[rdataOff:], rdata)

	return os.WriteFile(outPath, buf, 0755)
}
