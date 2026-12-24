package main

import "encoding/binary"

// Register encoding constants (low 3 bits = idx&7, bit 3 = REX extension)
const (
	RAX = 0
	RCX = 1
	RDX = 2
	RBX = 3
	RSP = 4
	RBP = 5
	RSI = 6
	RDI = 7
	R8  = 8
	R9  = 9
	R10 = 10
	R11 = 11
	R12 = 12
	R13 = 13
	R14 = 14
	R15 = 15
)

// x86-64 condition codes
const (
	CC_E  = 0x4
	CC_NE = 0x5
	CC_B  = 0x2 // unsigned <
	CC_AE = 0x3 // unsigned >=
	CC_BE = 0x6 // unsigned <=
	CC_A  = 0x7 // unsigned >
	CC_L  = 0xC // signed <
	CC_GE = 0xD // signed >=
	CC_LE = 0xE // signed <=
	CC_G  = 0xF // signed >
)

type RelocKind int

const (
	RelocLabel RelocKind = iota // relative to next insn in .text
	RelocRData                  // RIP-relative to .rdata + Target
	RelocIAT                    // RIP-relative to .idata IAT slot Target
)

type Reloc struct {
	PatchOff int
	NextOff  int
	Kind     RelocKind
	Label    int
	Target   int
}

type CodeBuf struct {
	Bytes  []byte
	Labels []int
	Relocs []Reloc
}

func (c *CodeBuf) NewLabel() int {
	id := len(c.Labels)
	c.Labels = append(c.Labels, -1)
	return id
}

func (c *CodeBuf) BindLabel(id int) {
	c.Labels[id] = len(c.Bytes)
}

func (c *CodeBuf) emit(bs ...byte) { c.Bytes = append(c.Bytes, bs...) }
func (c *CodeBuf) emit32(v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	c.Bytes = append(c.Bytes, b[:]...)
}
func (c *CodeBuf) emit64(v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	c.Bytes = append(c.Bytes, b[:]...)
}

func rex(w, r, x, b int) byte {
	return byte(0x40 | (w << 3) | (r << 2) | (x << 1) | b)
}
func modrm(mod, reg, rm int) byte {
	return byte((mod << 6) | ((reg & 7) << 3) | (rm & 7))
}
func sib(scale, index, base int) byte {
	return byte((scale << 6) | ((index & 7) << 3) | (base & 7))
}

func (c *CodeBuf) emitREX(w, reg, base int) {
	b := rex(w, (reg>>3)&1, 0, (base>>3)&1)
	if b != 0x40 {
		c.emit(b)
	}
}

// Memory operand encoding for [base + disp32]
func (c *CodeBuf) emitMemDisp(reg, base, disp int) {
	if disp == 0 && (base&7) != 5 {
		c.emit(modrm(0, reg, base))
		if (base & 7) == 4 {
			c.emit(sib(0, 4, 4))
		}
		return
	}
	if disp >= -128 && disp <= 127 {
		c.emit(modrm(1, reg, base))
		if (base & 7) == 4 {
			c.emit(sib(0, 4, 4))
		}
		c.emit(byte(int8(disp)))
		return
	}
	c.emit(modrm(2, reg, base))
	if (base & 7) == 4 {
		c.emit(sib(0, 4, 4))
	}
	c.emit32(uint32(int32(disp)))
}

// Prologue / Epilogue / Stack
func (c *CodeBuf) Push(r int) {
	if r >= 8 {
		c.emit(rex(0, 0, 0, 1))
	}
	c.emit(byte(0x50 + (r & 7)))
}
func (c *CodeBuf) Pop(r int) {
	if r >= 8 {
		c.emit(rex(0, 0, 0, 1))
	}
	c.emit(byte(0x58 + (r & 7)))
}
func (c *CodeBuf) Ret() { c.emit(0xC3) }
func (c *CodeBuf) SubRspImm(imm int) {
	if imm == 0 {
		return
	}
	c.emit(rex(1, 0, 0, 0), 0x81, modrm(3, 5, RSP))
	c.emit32(uint32(int32(imm)))
}
func (c *CodeBuf) AddRspImm(imm int) {
	if imm == 0 {
		return
	}
	c.emit(rex(1, 0, 0, 0), 0x81, modrm(3, 0, RSP))
	c.emit32(uint32(int32(imm)))
}

// Moves
func (c *CodeBuf) MovRR(dst, src int) {
	if dst == src {
		return
	}
	c.emit(rex(1, (src>>3)&1, 0, (dst>>3)&1), 0x89, modrm(3, src, dst))
}
func (c *CodeBuf) MovRI64(dst int, imm uint64) {
	if imm == 0 {
		c.emitREX(0, dst, dst)
		c.emit(0x31, modrm(3, dst, dst))
		return
	}
	if imm <= 0xFFFFFFFF {
		c.emitREX(0, 0, dst)
		c.emit(byte(0xB8 + (dst & 7)))
		c.emit32(uint32(imm))
		return
	}
	c.emit(rex(1, 0, 0, (dst>>3)&1), byte(0xB8+(dst&7)))
	c.emit64(imm)
}

// LEA dst, [base + disp]
func (c *CodeBuf) LeaMem(dst, base, disp int) {
	c.emit(rex(1, (dst>>3)&1, 0, (base>>3)&1), 0x8D)
	c.emitMemDisp(dst, base, disp)
}

// LEA dst, [rip + rdataOff]
func (c *CodeBuf) LeaRData(dst, rdataOff int) {
	c.emit(rex(1, (dst>>3)&1, 0, 0), 0x8D, modrm(0, dst, 5))
	patch := len(c.Bytes)
	c.emit32(0)
	c.Relocs = append(c.Relocs, Reloc{PatchOff: patch, NextOff: len(c.Bytes), Kind: RelocRData, Target: rdataOff})
}

// Load sized value from [base + disp] into dst (64-bit reg), sign/zero-extended
func (c *CodeBuf) Load(dst, base, disp, size int, signed bool) {
	switch size {
	case 1:
		c.emit(rex(1, (dst>>3)&1, 0, (base>>3)&1), 0x0F)
		if signed {
			c.emit(0xBE)
		} else {
			c.emit(0xB6)
		}
		c.emitMemDisp(dst, base, disp)
	case 2:
		c.emit(rex(1, (dst>>3)&1, 0, (base>>3)&1), 0x0F)
		if signed {
			c.emit(0xBF)
		} else {
			c.emit(0xB7)
		}
		c.emitMemDisp(dst, base, disp)
	case 4:
		if signed {
			c.emit(rex(1, (dst>>3)&1, 0, (base>>3)&1), 0x63)
		} else {
			c.emitREX(0, dst, base)
			c.emit(0x8B)
		}
		c.emitMemDisp(dst, base, disp)
	case 8:
		c.emit(rex(1, (dst>>3)&1, 0, (base>>3)&1), 0x8B)
		c.emitMemDisp(dst, base, disp)
	}
}

// Store sized value from src to [base + disp]
func (c *CodeBuf) Store(base, disp, src, size int) {
	switch size {
	case 1:
		if src >= 4 || base >= 8 {
			c.emit(rex(0, (src>>3)&1, 0, (base>>3)&1))
		}
		c.emit(0x88)
		c.emitMemDisp(src, base, disp)
	case 2:
		c.emit(0x66)
		c.emitREX(0, src, base)
		c.emit(0x89)
		c.emitMemDisp(src, base, disp)
	case 4:
		c.emitREX(0, src, base)
		c.emit(0x89)
		c.emitMemDisp(src, base, disp)
	case 8:
		c.emit(rex(1, (src>>3)&1, 0, (base>>3)&1), 0x89)
		c.emitMemDisp(src, base, disp)
	}
}

// Store arg reg to [rsp + disp] for outgoing stack args
func (c *CodeBuf) StoreRsp(disp, src int) {
	c.Store(RSP, disp, src, 8)
}

// ALU (64-bit)
func (c *CodeBuf) AddRR(dst, src int) {
	c.emit(rex(1, (src>>3)&1, 0, (dst>>3)&1), 0x01, modrm(3, src, dst))
}
func (c *CodeBuf) SubRR(dst, src int) {
	c.emit(rex(1, (src>>3)&1, 0, (dst>>3)&1), 0x29, modrm(3, src, dst))
}
func (c *CodeBuf) AndRR(dst, src int) {
	c.emit(rex(1, (src>>3)&1, 0, (dst>>3)&1), 0x21, modrm(3, src, dst))
}
func (c *CodeBuf) OrRR(dst, src int) {
	c.emit(rex(1, (src>>3)&1, 0, (dst>>3)&1), 0x09, modrm(3, src, dst))
}
func (c *CodeBuf) XorRR(dst, src int) {
	c.emit(rex(1, (src>>3)&1, 0, (dst>>3)&1), 0x31, modrm(3, src, dst))
}
func (c *CodeBuf) ImulRR(dst, src int) {
	c.emit(rex(1, (dst>>3)&1, 0, (src>>3)&1), 0x0F, 0xAF, modrm(3, dst, src))
}
func (c *CodeBuf) CmpRR(a, b int) {
	c.emit(rex(1, (b>>3)&1, 0, (a>>3)&1), 0x39, modrm(3, b, a))
}
func (c *CodeBuf) TestRR(a, b int) {
	c.emit(rex(1, (b>>3)&1, 0, (a>>3)&1), 0x85, modrm(3, b, a))
}
func (c *CodeBuf) NegR(r int) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0xF7, modrm(3, 3, r))
}
func (c *CodeBuf) XorRI(r int, imm int32) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0x81, modrm(3, 6, r))
	c.emit32(uint32(imm))
}
func (c *CodeBuf) AddRI(r int, imm int32) {
	if imm == 0 {
		return
	}
	c.emit(rex(1, 0, 0, (r>>3)&1), 0x81, modrm(3, 0, r))
	c.emit32(uint32(imm))
}
func (c *CodeBuf) ImulRRI(dst, src int, imm int32) {
	c.emit(rex(1, (dst>>3)&1, 0, (src>>3)&1), 0x69, modrm(3, dst, src))
	c.emit32(uint32(imm))
}
func (c *CodeBuf) Cqo() { c.emit(0x48, 0x99) }
func (c *CodeBuf) IdivR(r int) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0xF7, modrm(3, 7, r))
}
func (c *CodeBuf) DivR(r int) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0xF7, modrm(3, 6, r))
}
func (c *CodeBuf) ShlRCl(r int) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0xD3, modrm(3, 4, r))
}
func (c *CodeBuf) SarRCl(r int) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0xD3, modrm(3, 7, r))
}
func (c *CodeBuf) ShrRCl(r int) {
	c.emit(rex(1, 0, 0, (r>>3)&1), 0xD3, modrm(3, 5, r))
}

// SetCC into rax (0 or 1)
func (c *CodeBuf) SetccRax(cc byte) {
	c.emit(0x0F, 0x90+cc, 0xC0) // setcc al
	c.emit(0x0F, 0xB6, 0xC0)    // movzx eax, al
}

// Cast/truncate/sign-extend RAX to target int size
func (c *CodeBuf) CastRax(size int, signed bool) {
	switch size {
	case 1:
		if signed {
			c.emit(0x48, 0x0F, 0xBE, 0xC0) // movsx rax, al
		} else {
			c.emit(0x0F, 0xB6, 0xC0) // movzx eax, al
		}
	case 2:
		if signed {
			c.emit(0x48, 0x0F, 0xBF, 0xC0) // movsx rax, ax
		} else {
			c.emit(0x0F, 0xB7, 0xC0) // movzx eax, ax
		}
	case 4:
		if signed {
			c.emit(0x48, 0x63, 0xC0) // movsxd rax, eax
		} else {
			c.emit(0x89, 0xC0) // mov eax, eax (zero-extends to rax)
		}
	}
}

// Control flow
func (c *CodeBuf) Jmp(label int) {
	c.emit(0xE9)
	patch := len(c.Bytes)
	c.emit32(0)
	c.Relocs = append(c.Relocs, Reloc{PatchOff: patch, NextOff: len(c.Bytes), Kind: RelocLabel, Label: label})
}
func (c *CodeBuf) Jcc(cc byte, label int) {
	c.emit(0x0F, 0x80+cc)
	patch := len(c.Bytes)
	c.emit32(0)
	c.Relocs = append(c.Relocs, Reloc{PatchOff: patch, NextOff: len(c.Bytes), Kind: RelocLabel, Label: label})
}
func (c *CodeBuf) CallLabel(label int) {
	c.emit(0xE8)
	patch := len(c.Bytes)
	c.emit32(0)
	c.Relocs = append(c.Relocs, Reloc{PatchOff: patch, NextOff: len(c.Bytes), Kind: RelocLabel, Label: label})
}
func (c *CodeBuf) CallIAT(slot int) {
	c.emit(0xFF, 0x15)
	patch := len(c.Bytes)
	c.emit32(0)
	c.Relocs = append(c.Relocs, Reloc{PatchOff: patch, NextOff: len(c.Bytes), Kind: RelocIAT, Target: slot})
}

func (c *CodeBuf) Patch(textRVA, rdataRVA, iatRVA uint32) {
	for _, r := range c.Relocs {
		var disp int32
		switch r.Kind {
		case RelocLabel:
			disp = int32(c.Labels[r.Label] - r.NextOff)
		case RelocRData:
			disp = int32((rdataRVA + uint32(r.Target)) - (textRVA + uint32(r.NextOff)))
		case RelocIAT:
			disp = int32((iatRVA + uint32(r.Target*8)) - (textRVA + uint32(r.NextOff)))
		}
		binary.LittleEndian.PutUint32(c.Bytes[r.PatchOff:], uint32(disp))
	}
}
