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
		"fork", "execve", "wait4", "chmod", "unlink",
		"stat", "poll", "sched_yield", "nanosleep",
		"sendto", "recvfrom", "getsockname", "thread_exit",
		"fcntl", "getcwd", "rename", "mkdir", "rmdir",
		"futex", "getdents64", "clock_gettime",
		"epoll_wait", "epoll_ctl", "epoll_create1", "getrandom",
		"gettid", "pill_linux_clone", "pill_linux_heap_state",
		"io_uring_setup", "io_uring_enter", "io_uring_register",
		"syscall":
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
	case "stat":
		cb.MovRI64(RAX, 4)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "poll":
		cb.MovRI64(RAX, 7)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "sched_yield":
		cb.MovRI64(RAX, 24)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "nanosleep":
		cb.MovRI64(RAX, 35)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "sendto":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 44)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "recvfrom":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 45)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "getsockname":
		cb.MovRI64(RAX, 51)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "thread_exit":
		cb.MovRI64(RAX, 60)
		cb.emit(0x0F, 0x05)
		cb.emit(0xF4)
		return true
	case "fcntl":
		cb.MovRI64(RAX, 72)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "getcwd":
		cb.MovRI64(RAX, 79)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "rename":
		cb.MovRI64(RAX, 82)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "mkdir":
		cb.MovRI64(RAX, 83)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "rmdir":
		cb.MovRI64(RAX, 84)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "futex":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 202)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "getdents64":
		cb.MovRI64(RAX, 217)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "clock_gettime":
		cb.MovRI64(RAX, 228)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "epoll_wait":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 232)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "epoll_ctl":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 233)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "epoll_create1":
		cb.MovRI64(RAX, 291)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "getrandom":
		cb.MovRI64(RAX, 318)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "gettid":
		cb.MovRI64(RAX, 186)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "pread64":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 17)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "pwrite64":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 18)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "flock":
		cb.MovRI64(RAX, 73)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "fsync":
		cb.MovRI64(RAX, 74)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "fdatasync":
		cb.MovRI64(RAX, 75)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "ftruncate":
		cb.MovRI64(RAX, 77)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "fallocate":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 285)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "io_uring_setup":
		cb.MovRI64(RAX, 425)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "io_uring_enter":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 426)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "io_uring_register":
		cb.MovRR(R10, RCX)
		cb.MovRI64(RAX, 427)
		cb.emit(0x0F, 0x05)
		cb.Ret()
		return true
	case "pill_linux_clone":
		cb.emit(0x48, 0x83, 0xEE, 0x10) // sub rsi, 16
		cb.emit(0x4C, 0x89, 0x06)       // mov [rsi], r8
		cb.emit(0x4C, 0x89, 0x4E, 0x08) // mov [rsi + 8], r9
		cb.MovRR(R10, RCX)              // kernel arg3 (ctid) is R10
		cb.emit(0x45, 0x31, 0xC0)       // xor r8d, r8d (tls = 0)
		cb.MovRI64(RAX, 56)             // SYS_clone
		cb.emit(0x0F, 0x05)             // syscall
		cb.emit(0x48, 0x85, 0xC0)       // test rax, rax
		cb.emit(0x75, 0x11)             // jnz +17 (.parent)
		cb.emit(0x31, 0xED)             // xor ebp, ebp
		cb.emit(0x58)                   // pop rax
		cb.emit(0x5F)                   // pop rdi
		cb.emit(0xFF, 0xD0)             // call rax
		cb.emit(0x48, 0x89, 0xC7)       // mov rdi, rax
		cb.emit(0xB8, 0x3C, 0x00, 0x00, 0x00)
		cb.emit(0x0F, 0x05) // syscall (SYS_exit single thread)
		cb.emit(0xF4)       // hlt
		cb.Ret()
		return true
	case "pill_linux_heap_state":
		cb.emit(0x48, 0x8D, 0x05)
		patch := len(cb.Bytes)
		cb.emit32(0)
		cb.Relocs = append(cb.Relocs, Reloc{PatchOff: patch, NextOff: len(cb.Bytes), Kind: RelocIAT, Target: 0})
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
	bssVAddr := alignUpU32(rdataOff+rdataSize, elfPageSize)
	const bssSize uint64 = 0x1000

	code.Patch(elfTextOff, rdataOff, bssVAddr)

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
	binary.LittleEndian.PutUint16(buf[56:], 5)                               // e_phnum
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

	// PHDR 3: zero-file-size RW .bss PT_LOAD (4 KB slab allocator state, NX)
	ph3 := buf[232 : 232+56]
	binary.LittleEndian.PutUint32(ph3[0:], 1) // PT_LOAD
	binary.LittleEndian.PutUint32(ph3[4:], 6) // PF_R | PF_W
	binary.LittleEndian.PutUint64(ph3[8:], 0)
	binary.LittleEndian.PutUint64(ph3[16:], elfBaseVAddr+uint64(bssVAddr))
	binary.LittleEndian.PutUint64(ph3[24:], elfBaseVAddr+uint64(bssVAddr))
	binary.LittleEndian.PutUint64(ph3[32:], 0)
	binary.LittleEndian.PutUint64(ph3[40:], bssSize)
	binary.LittleEndian.PutUint64(ph3[48:], uint64(elfPageSize))

	// PHDR 4: PT_GNU_STACK R|W (disables READ_IMPLIES_EXEC; stack and mmap heap stay NX)
	ph4 := buf[288 : 288+56]
	binary.LittleEndian.PutUint32(ph4[0:], 0x6474E551) // PT_GNU_STACK
	binary.LittleEndian.PutUint32(ph4[4:], 6)          // PF_R | PF_W
	binary.LittleEndian.PutUint64(ph4[8:], 0)
	binary.LittleEndian.PutUint64(ph4[16:], 0)
	binary.LittleEndian.PutUint64(ph4[24:], 0)
	binary.LittleEndian.PutUint64(ph4[32:], 0)
	binary.LittleEndian.PutUint64(ph4[40:], 0)
	binary.LittleEndian.PutUint64(ph4[48:], 16)

	copy(buf[elfTextOff:], code.Bytes)
	copy(buf[rdataOff:], rdata)

	return os.WriteFile(outPath, buf, 0755)
}
