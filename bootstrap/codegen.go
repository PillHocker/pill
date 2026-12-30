package main

import (
	"encoding/binary"
	"fmt"
)

type Codegen struct {
	checker     *Checker
	code        *CodeBuf
	rdata       []byte
	fnLabels    map[string]int
	curFn       *FnSig
	stackCur    int
	maxStack    int
	maxOutArgs  int
	sretOff     int // stack offset holding hidden sret pointer (if curFn.Ret.IsAggregate())
	epilogue    int
	breakLbls   []int
	contLbls    []int
	targetLinux bool
	chkstkLbl   int
}

var argRegs = [4]int{RCX, RDX, R8, R9}
var sysvArgRegs = [6]int{RDI, RSI, RDX, RCX, R8, R9}

func (g *Codegen) maxArgRegs() int {
	if g.targetLinux {
		return 6
	}
	return 4
}

func (g *Codegen) argReg(i int) int {
	if g.targetLinux {
		return sysvArgRegs[i]
	}
	return argRegs[i]
}

func CompileToELF(prog *Program, checker *Checker, outPath string) error {
	g := &Codegen{
		checker:     checker,
		code:        &CodeBuf{},
		fnLabels:    make(map[string]int),
		targetLinux: true,
	}

	mainSig, ok := checker.funcs["main"]
	if !ok {
		return fmt.Errorf("missing 'main' function")
	}
	var externs []*FnDecl
	for _, fn := range prog.Funcs {
		if fn.Extern {
			if !isLinuxSyscallExtern(fn.Name) {
				return fmt.Errorf("%s: unknown Linux extern syscall %q", fn.Span, fn.Name)
			}
			if _, exists := g.fnLabels[fn.Name]; !exists {
				g.fnLabels[fn.Name] = g.code.NewLabel()
				externs = append(externs, fn)
			}
			continue
		}
		g.fnLabels[fn.Name] = g.code.NewLabel()
	}

	// _start entry point at offset 0 of .text (SysV AMD64 Linux)
	g.code.emit(0x48, 0x31, 0xED) // xor rbp, rbp
	g.code.CallLabel(g.fnLabels["main"])
	if mainSig.Ret.Kind == TyVoid {
		g.code.MovRI64(RDI, 0)
	} else {
		g.code.MovRR(RDI, RAX)
	}
	g.code.MovRI64(RAX, 231) // sys_exit_group
	g.code.emit(0x0F, 0x05)  // syscall
	g.code.emit(0xF4)        // hlt

	g.chkstkLbl = g.emitChkstk()

	for _, fn := range externs {
		g.code.BindLabel(g.fnLabels[fn.Name])
		emitLinuxSyscallStub(g.code, fn.Name)
	}

	for _, fn := range prog.Funcs {
		if fn.Extern {
			continue
		}
		if err := g.emitFn(fn); err != nil {
			return err
		}
	}

	return WriteELF64(outPath, g.code, g.rdata)
}

func CompileToPE(prog *Program, checker *Checker, outPath string) error {
	g := &Codegen{
		checker:  checker,
		code:     &CodeBuf{},
		fnLabels: make(map[string]int),
	}

	mainSig, ok := checker.funcs["main"]
	if !ok {
		return fmt.Errorf("missing 'main' function")
	}
	for _, fn := range prog.Funcs {
		if fn.Extern {
			if _, ok := importSlot(fn.Name); !ok {
				return fmt.Errorf("%s: unknown extern kernel32 import %q", fn.Span, fn.Name)
			}
			continue
		}
		g.fnLabels[fn.Name] = g.code.NewLabel()
	}

	// _start entry point at offset 0 of .text
	exitSlot, _ := importSlot("ExitProcess")
	g.code.SubRspImm(40) // align rsp to 16 + 32-byte shadow space
	g.code.CallLabel(g.fnLabels["main"])
	if mainSig.Ret.Kind == TyVoid {
		g.code.MovRI64(RCX, 0)
	} else {
		g.code.MovRR(RCX, RAX)
	}
	g.code.CallIAT(exitSlot)
	g.code.emit(0xCC) // unreachable trap

	g.chkstkLbl = g.emitChkstk()

	for _, fn := range prog.Funcs {
		if fn.Extern {
			continue
		}
		if err := g.emitFn(fn); err != nil {
			return err
		}
	}

	return WritePE32Plus(outPath, g.code, g.rdata)
}

func (g *Codegen) emitChkstk() int {
	chkLbl := g.code.NewLabel()
	probeLoop := g.code.NewLabel()
	probeDone := g.code.NewLabel()
	g.code.BindLabel(chkLbl)
	g.code.Pop(R11)
	g.code.MovRR(R10, RSP)
	g.code.SubRR(R10, RAX)
	g.code.BindLabel(probeLoop)
	g.code.SubRspImm(4096)
	g.code.CmpRR(RSP, R10)
	g.code.Jcc(CC_BE, probeDone)
	g.code.Load(RAX, RSP, 0, 8, false)
	g.code.Jmp(probeLoop)
	g.code.BindLabel(probeDone)
	g.code.MovRR(RSP, R10)
	g.code.Load(RAX, RSP, 0, 8, false)
	g.code.emit(rex(0, 0, 0, 1), 0xFF, modrm(3, 4, R11)) // jmp r11
	return chkLbl
}

func (g *Codegen) addRData(data []byte) int {
	// Align to 8 bytes
	for len(g.rdata)%8 != 0 {
		g.rdata = append(g.rdata, 0)
	}
	off := len(g.rdata)
	g.rdata = append(g.rdata, data...)
	g.rdata = append(g.rdata, 0) // NUL-terminate so strings work with C/Win32 APIs
	return off
}

func (g *Codegen) allocLocal(size int) int {
	if size < 8 {
		size = 8
	}
	size = alignUp(size, 8)
	g.stackCur += size
	if g.stackCur > g.maxStack {
		g.maxStack = g.stackCur
	}
	return g.stackCur
}

// copyMem copies n bytes from [src] to [dst] using R10 as scratch.
func (g *Codegen) copyMem(dst, src, n int) {
	off := 0
	for n-off >= 8 {
		g.code.Load(R10, src, off, 8, false)
		g.code.Store(dst, off, R10, 8)
		off += 8
	}
	for n-off >= 4 {
		g.code.Load(R10, src, off, 4, false)
		g.code.Store(dst, off, R10, 4)
		off += 4
	}
	for n-off >= 2 {
		g.code.Load(R10, src, off, 2, false)
		g.code.Store(dst, off, R10, 2)
		off += 2
	}
	if n-off >= 1 {
		g.code.Load(R10, src, off, 1, false)
		g.code.Store(dst, off, R10, 1)
	}
}

func (g *Codegen) zeroMem(dst, n int) {
	g.code.MovRI64(R10, 0)
	off := 0
	for n-off >= 8 {
		g.code.Store(dst, off, R10, 8)
		off += 8
	}
	for off < n {
		g.code.Store(dst, off, R10, 1)
		off++
	}
}

func (g *Codegen) emitFn(fn *FnDecl) error {
	sig := fn.Resolved
	g.curFn = sig
	g.stackCur = 0
	g.maxStack = 0
	g.maxOutArgs = 4 // minimum 32-byte shadow space
	g.epilogue = g.code.NewLabel()
	g.breakLbls = nil
	g.contLbls = nil

	g.code.BindLabel(g.fnLabels[fn.Name])
	g.code.Push(RBP)
	g.code.MovRR(RBP, RSP)
	// Emit 10-byte placeholder: sub rsp, imm32 + 3 NOPs (or mov eax, imm32; call chkstk if frame >= 4096)
	prologOff := len(g.code.Bytes)
	g.code.emit(rex(1, 0, 0, 0), 0x81, modrm(3, 5, RSP))
	g.code.emit32(0)
	g.code.emit(0x90, 0x90, 0x90)

	// Allocate stack slots for all locals declared in this function
	for _, lv := range sig.Locals {
		if lv.IsIndirect {
			lv.Offset = g.allocLocal(8)
		} else {
			lv.Offset = g.allocLocal(lv.Type.Size)
		}
	}

	argIdx := 0
	if sig.Ret.IsAggregate() {
		g.sretOff = g.allocLocal(8)
		g.code.Store(RBP, -g.sretOff, g.argReg(0), 8)
		argIdx = 1
	} else {
		g.sretOff = 0
	}

	// Spill incoming parameters to their stack slots
	nRegArgs := g.maxArgRegs()
	for i, p := range sig.Params {
		lv := sig.Locals[i]
		slot := argIdx + i
		if slot < nRegArgs {
			g.code.MovRR(RAX, g.argReg(slot))
		} else if g.targetLinux {
			// SysV AMD64 incoming stack arg lives at [rbp + 0x10 + (slot-6)*8]
			g.code.Load(RAX, RBP, 0x10+(slot-6)*8, 8, false)
		} else {
			// Win64 incoming stack arg lives at [rbp + 0x30 + (slot-4)*8]
			g.code.Load(RAX, RBP, 0x30+(slot-4)*8, 8, false)
		}
		if lv.IsIndirect {
			g.code.Store(RBP, -lv.Offset, RAX, 8)
		} else {
			sz := p.Type.Size
			if sz < 1 {
				sz = 8
			}
			g.code.Store(RBP, -lv.Offset, RAX, sz)
		}
	}

	// Emit body
	if sig.Ret.IsAggregate() && fn.Body.Tail != nil {
		tmp := g.allocLocal(sig.Ret.Size)
		if err := g.emitBlock(fn.Body, tmp); err != nil {
			return err
		}
		g.code.Load(RAX, RBP, -g.sretOff, 8, false)
		g.code.LeaMem(RCX, RBP, -tmp)
		g.copyMem(RAX, RCX, sig.Ret.Size)
	} else {
		if err := g.emitBlock(fn.Body, 0); err != nil {
			return err
		}
	}

	g.code.BindLabel(g.epilogue)
	g.code.MovRR(RSP, RBP)
	g.code.Pop(RBP)
	g.code.Ret()

	// Patch frame size: locals (16-aligned) + outgoing arg/shadow area (16-aligned)
	localArea := alignUp(g.maxStack, 16)
	outArea := alignUp(g.maxOutArgs*8, 16)
	if outArea < 32 {
		outArea = 32
	}
	frameSize := localArea + outArea
	if frameSize >= 4096 {
		g.code.Bytes[prologOff] = 0xB8 // mov eax, imm32
		binary.LittleEndian.PutUint32(g.code.Bytes[prologOff+1:], uint32(frameSize))
		g.code.Bytes[prologOff+5] = 0xE8 // call rel32 (chkstk)
		rel := g.code.Labels[g.chkstkLbl] - (prologOff + 10)
		binary.LittleEndian.PutUint32(g.code.Bytes[prologOff+6:], uint32(int32(rel)))
	} else {
		binary.LittleEndian.PutUint32(g.code.Bytes[prologOff+3:], uint32(frameSize))
	}
	return nil
}

func (g *Codegen) emitBlock(blk *BlockExpr, destOff int) error {
	for _, st := range blk.Stmts {
		saved := g.stackCur
		if err := g.emitStmt(st); err != nil {
			return err
		}
		g.stackCur = saved
	}
	if blk.Tail != nil {
		return g.emitExpr(blk.Tail, destOff)
	}
	return nil
}

func (g *Codegen) emitStmt(st Stmt) error {
	switch s := st.(type) {
	case *VarStmt:
		if s.Local.Type.IsAggregate() {
			return g.emitExpr(s.Init, s.Local.Offset)
		}
		if err := g.emitExpr(s.Init, 0); err != nil {
			return err
		}
		g.code.Store(RBP, -s.Local.Offset, RAX, s.Local.Type.Size)
		return nil

	case *AssignStmt:
		ty := s.Target.exprType()
		if s.Op == TokEq {
			if ty.IsAggregate() {
				tmp := g.allocLocal(ty.Size)
				if err := g.emitExpr(s.Value, tmp); err != nil {
					return err
				}
				if err := g.emitAddr(s.Target); err != nil {
					return err
				}
				g.code.LeaMem(RCX, RBP, -tmp)
				g.copyMem(RAX, RCX, ty.Size)
				return nil
			}
			if err := g.emitExpr(s.Value, 0); err != nil {
				return err
			}
			valTmp := g.allocLocal(8)
			g.code.Store(RBP, -valTmp, RAX, 8)
			if err := g.emitAddr(s.Target); err != nil {
				return err
			}
			g.code.Load(RCX, RBP, -valTmp, 8, false)
			g.code.Store(RAX, 0, RCX, ty.Size)
			return nil
		}
		// Compound assignment (+=, -=, *=, /=)
		if err := g.emitAddr(s.Target); err != nil {
			return err
		}
		addrTmp := g.allocLocal(8)
		g.code.Store(RBP, -addrTmp, RAX, 8)
		if err := g.emitExpr(s.Value, 0); err != nil {
			return err
		}
		g.code.MovRR(RCX, RAX) // rhs
		g.code.Load(R8, RBP, -addrTmp, 8, false)
		g.code.Load(RAX, R8, 0, ty.Size, ty.Signed) // lhs
		switch s.Op {
		case TokPlusEq:
			g.code.AddRR(RAX, RCX)
		case TokMinusEq:
			g.code.SubRR(RAX, RCX)
		case TokStarEq:
			g.code.ImulRR(RAX, RCX)
		case TokSlashEq:
			if ty.Signed {
				g.code.Cqo()
				g.code.IdivR(RCX)
			} else {
				g.code.MovRI64(RDX, 0)
				g.code.DivR(RCX)
			}
		}
		g.code.Store(R8, 0, RAX, ty.Size)
		return nil

	case *ReturnStmt:
		if s.Value != nil {
			if g.curFn.Ret.IsAggregate() {
				tmp := g.allocLocal(g.curFn.Ret.Size)
				if err := g.emitExpr(s.Value, tmp); err != nil {
					return err
				}
				g.code.Load(RAX, RBP, -g.sretOff, 8, false)
				g.code.LeaMem(RCX, RBP, -tmp)
				g.copyMem(RAX, RCX, g.curFn.Ret.Size)
			} else {
				if err := g.emitExpr(s.Value, 0); err != nil {
					return err
				}
			}
		}
		g.code.Jmp(g.epilogue)
		return nil

	case *WhileStmt:
		lblTop := g.code.NewLabel()
		lblEnd := g.code.NewLabel()
		g.breakLbls = append(g.breakLbls, lblEnd)
		g.contLbls = append(g.contLbls, lblTop)
		g.code.BindLabel(lblTop)
		if err := g.emitExpr(s.Cond, 0); err != nil {
			return err
		}
		g.code.TestRR(RAX, RAX)
		g.code.Jcc(CC_E, lblEnd)
		if err := g.emitBlock(s.Body, 0); err != nil {
			return err
		}
		g.code.Jmp(lblTop)
		g.code.BindLabel(lblEnd)
		g.breakLbls = g.breakLbls[:len(g.breakLbls)-1]
		g.contLbls = g.contLbls[:len(g.contLbls)-1]
		return nil

	case *ForStmt:
		lblTop := g.code.NewLabel()
		lblStep := g.code.NewLabel()
		lblEnd := g.code.NewLabel()
		g.breakLbls = append(g.breakLbls, lblEnd)
		g.contLbls = append(g.contLbls, lblStep)
		if s.IsRange {
			rng := s.Iter.(*RangeExpr)
			endTmp := g.allocLocal(8)
			if err := g.emitExpr(rng.Start, 0); err != nil {
				return err
			}
			g.code.Store(RBP, -s.Var.Offset, RAX, s.ElemType.Size)
			if err := g.emitExpr(rng.End, 0); err != nil {
				return err
			}
			g.code.Store(RBP, -endTmp, RAX, 8)
			g.code.BindLabel(lblTop)
			g.code.Load(RAX, RBP, -s.Var.Offset, s.ElemType.Size, s.ElemType.Signed)
			g.code.Load(RCX, RBP, -endTmp, 8, s.ElemType.Signed)
			g.code.CmpRR(RAX, RCX)
			if s.ElemType.Signed {
				g.code.Jcc(CC_GE, lblEnd)
			} else {
				g.code.Jcc(CC_AE, lblEnd)
			}
			if err := g.emitBlock(s.Body, 0); err != nil {
				return err
			}
			g.code.BindLabel(lblStep)
			g.code.Load(RAX, RBP, -s.Var.Offset, s.ElemType.Size, s.ElemType.Signed)
			g.code.AddRI(RAX, 1)
			g.code.Store(RBP, -s.Var.Offset, RAX, s.ElemType.Size)
			g.code.Jmp(lblTop)
		} else {
			sliceTmp := g.allocLocal(16)
			idxTmp := g.allocLocal(8)
			if err := g.emitExpr(s.Iter, sliceTmp); err != nil {
				return err
			}
			g.code.MovRI64(RAX, 0)
			g.code.Store(RBP, -idxTmp, RAX, 8)
			g.code.BindLabel(lblTop)
			g.code.Load(RAX, RBP, -idxTmp, 8, false)
			g.code.Load(RCX, RBP, -(sliceTmp - 8), 8, false) // slice.len at offset +8
			g.code.CmpRR(RAX, RCX)
			g.code.Jcc(CC_AE, lblEnd)
			// element address = slice.ptr + idx * elemSize
			g.code.ImulRRI(RAX, RAX, int32(s.ElemType.Size))
			g.code.Load(RCX, RBP, -sliceTmp, 8, false)
			g.code.AddRR(RCX, RAX)
			if s.ElemType.IsAggregate() {
				g.code.LeaMem(RAX, RBP, -s.Var.Offset)
				g.copyMem(RAX, RCX, s.ElemType.Size)
			} else {
				g.code.Load(RAX, RCX, 0, s.ElemType.Size, s.ElemType.Signed)
				g.code.Store(RBP, -s.Var.Offset, RAX, s.ElemType.Size)
			}
			if err := g.emitBlock(s.Body, 0); err != nil {
				return err
			}
			g.code.BindLabel(lblStep)
			g.code.Load(RAX, RBP, -idxTmp, 8, false)
			g.code.AddRI(RAX, 1)
			g.code.Store(RBP, -idxTmp, RAX, 8)
			g.code.Jmp(lblTop)
		}
		g.code.BindLabel(lblEnd)
		g.breakLbls = g.breakLbls[:len(g.breakLbls)-1]
		g.contLbls = g.contLbls[:len(g.contLbls)-1]
		return nil

	case *BreakStmt:
		g.code.Jmp(g.breakLbls[len(g.breakLbls)-1])
		return nil
	case *ContinueStmt:
		g.code.Jmp(g.contLbls[len(g.contLbls)-1])
		return nil
	case *ExprStmt:
		dest := 0
		if s.Expr.exprType().IsAggregate() {
			dest = g.allocLocal(s.Expr.exprType().Size)
		}
		return g.emitExpr(s.Expr, dest)
	}
	return fmt.Errorf("codegen: unsupported stmt")
}

// emitAddr leaves the memory address of lvalue expression e in RAX.
func (g *Codegen) emitAddr(e Expr) error {
	switch x := e.(type) {
	case *IdentExpr:
		if x.Local == nil {
			return fmt.Errorf("%s: cannot take address of %q", x.Span, x.Name)
		}
		if x.Local.IsIndirect {
			g.code.Load(RAX, RBP, -x.Local.Offset, 8, false)
		} else {
			g.code.LeaMem(RAX, RBP, -x.Local.Offset)
		}
		return nil
	case *UnaryExpr:
		if x.Op == TokStar {
			return g.emitExpr(x.Operand, 0)
		}
		if x.Op == TokInout || x.Op == TokSink {
			return g.emitAddr(x.Operand)
		}
	case *FieldExpr:
		ot := x.Obj.exprType()
		if ot.Kind == TyPtr {
			if err := g.emitExpr(x.Obj, 0); err != nil {
				return err
			}
			ot = ot.Elem
		} else {
			if err := g.emitAddr(x.Obj); err != nil {
				return err
			}
		}
		off := 0
		if ot.Kind == TySlice {
			off = x.FieldIdx * 8
		} else if ot.Kind == TyStruct {
			off = ot.Struct.Fields[x.FieldIdx].Offset
		}
		if off != 0 {
			g.code.AddRI(RAX, int32(off))
		}
		return nil
	case *IndexExpr:
		if err := g.emitExpr(x.Index, 0); err != nil {
			return err
		}
		idxTmp := g.allocLocal(8)
		g.code.Store(RBP, -idxTmp, RAX, 8)
		ot := x.Obj.exprType()
		if ot.Kind == TyPtr {
			if err := g.emitExpr(x.Obj, 0); err != nil {
				return err
			}
		} else {
			// slice: ptr is at offset 0 of slice lvalue/temp
			var sliceOff int
			if id, ok := x.Obj.(*IdentExpr); ok && id.Local != nil {
				if id.Local.IsIndirect {
					g.code.Load(RAX, RBP, -id.Local.Offset, 8, false)
					g.code.Load(RAX, RAX, 0, 8, false)
				} else {
					g.code.Load(RAX, RBP, -id.Local.Offset, 8, false)
				}
			} else {
				sliceOff = g.allocLocal(16)
				if err := g.emitExpr(x.Obj, sliceOff); err != nil {
					return err
				}
				g.code.Load(RAX, RBP, -sliceOff, 8, false)
			}
		}
		g.code.Load(RCX, RBP, -idxTmp, 8, false)
		g.code.ImulRRI(RCX, RCX, int32(ot.Elem.Size))
		g.code.AddRR(RAX, RCX)
		return nil
	}
	return fmt.Errorf("%s: expression is not addressable", e.exprSpan())
}

// emitExpr evaluates e. Scalars go in RAX; aggregates are written to [rbp - destOff].
func (g *Codegen) emitExpr(e Expr, destOff int) error {
	// Guard: if an aggregate expression is evaluated in a discarded/void context
	// (e.g., tail of a statement-position `if`/`match` block), never write to [rbp - 0]
	// which holds saved RBP and the return address.
	if destOff == 0 && e.exprType().IsAggregate() {
		destOff = g.allocLocal(e.exprType().Size)
	}
	switch x := e.(type) {
	case *IntLitExpr:
		g.code.MovRI64(RAX, x.Val)
		return nil
	case *BoolLitExpr:
		if x.Val {
			g.code.MovRI64(RAX, 1)
		} else {
			g.code.MovRI64(RAX, 0)
		}
		return nil
	case *StringLitExpr:
		off := g.addRData(x.Bytes)
		g.code.LeaRData(RAX, off)
		g.code.Store(RBP, -destOff, RAX, 8)
		g.code.MovRI64(RAX, uint64(len(x.Bytes)))
		g.code.Store(RBP, -(destOff - 8), RAX, 8)
		return nil
	case *IdentExpr:
		if x.Local == nil {
			// Unqualified unit enum variant
			g.code.LeaMem(RAX, RBP, -destOff)
			g.zeroMem(RAX, x.exprType().Size)
			v := g.checker.variants[x.Name]
			g.code.MovRI64(R10, uint64(v.Idx))
			g.code.Store(RAX, 0, R10, 8)
			return nil
		}
		if x.exprType().IsAggregate() {
			if x.Local.IsIndirect {
				g.code.Load(RCX, RBP, -x.Local.Offset, 8, false)
			} else {
				g.code.LeaMem(RCX, RBP, -x.Local.Offset)
			}
			g.code.LeaMem(RAX, RBP, -destOff)
			g.copyMem(RAX, RCX, x.exprType().Size)
			return nil
		}
		if x.Local.IsIndirect {
			g.code.Load(RCX, RBP, -x.Local.Offset, 8, false)
			g.code.Load(RAX, RCX, 0, x.exprType().Size, x.exprType().Signed)
		} else {
			g.code.Load(RAX, RBP, -x.Local.Offset, x.exprType().Size, x.exprType().Signed)
		}
		return nil
	case *UnaryExpr:
		switch x.Op {
		case TokMinus:
			if err := g.emitExpr(x.Operand, 0); err != nil {
				return err
			}
			g.code.NegR(RAX)
			return nil
		case TokNot:
			if err := g.emitExpr(x.Operand, 0); err != nil {
				return err
			}
			g.code.XorRI(RAX, 1)
			return nil
		case TokAmp:
			return g.emitAddr(x.Operand)
		case TokStar:
			if x.exprType().IsAggregate() {
				if err := g.emitExpr(x.Operand, 0); err != nil {
					return err
				}
				g.code.MovRR(RCX, RAX)
				g.code.LeaMem(RAX, RBP, -destOff)
				g.copyMem(RAX, RCX, x.exprType().Size)
				return nil
			}
			if err := g.emitExpr(x.Operand, 0); err != nil {
				return err
			}
			g.code.Load(RAX, RAX, 0, x.exprType().Size, x.exprType().Signed)
			return nil
		case TokInout, TokSink:
			return g.emitExpr(x.Operand, destOff)
		}
	case *BinaryExpr:
		if x.Op == TokAnd {
			lblFalse := g.code.NewLabel()
			lblEnd := g.code.NewLabel()
			if err := g.emitExpr(x.Left, 0); err != nil {
				return err
			}
			g.code.TestRR(RAX, RAX)
			g.code.Jcc(CC_E, lblFalse)
			if err := g.emitExpr(x.Right, 0); err != nil {
				return err
			}
			g.code.TestRR(RAX, RAX)
			g.code.SetccRax(CC_NE)
			g.code.Jmp(lblEnd)
			g.code.BindLabel(lblFalse)
			g.code.MovRI64(RAX, 0)
			g.code.BindLabel(lblEnd)
			return nil
		}
		if x.Op == TokOr {
			lblTrue := g.code.NewLabel()
			lblEnd := g.code.NewLabel()
			if err := g.emitExpr(x.Left, 0); err != nil {
				return err
			}
			g.code.TestRR(RAX, RAX)
			g.code.Jcc(CC_NE, lblTrue)
			if err := g.emitExpr(x.Right, 0); err != nil {
				return err
			}
			g.code.TestRR(RAX, RAX)
			g.code.SetccRax(CC_NE)
			g.code.Jmp(lblEnd)
			g.code.BindLabel(lblTrue)
			g.code.MovRI64(RAX, 1)
			g.code.BindLabel(lblEnd)
			return nil
		}
		if err := g.emitExpr(x.Left, 0); err != nil {
			return err
		}
		lhsTmp := g.allocLocal(8)
		g.code.Store(RBP, -lhsTmp, RAX, 8)
		if err := g.emitExpr(x.Right, 0); err != nil {
			return err
		}
		g.code.MovRR(RCX, RAX)                   // rhs
		g.code.Load(RAX, RBP, -lhsTmp, 8, false) // lhs
		lt := x.Left.exprType()
		signed := lt.Kind == TyInt && lt.Signed
		switch x.Op {
		case TokPlus:
			g.code.AddRR(RAX, RCX)
		case TokMinus:
			g.code.SubRR(RAX, RCX)
		case TokStar:
			g.code.ImulRR(RAX, RCX)
		case TokSlash:
			if signed {
				g.code.Cqo()
				g.code.IdivR(RCX)
			} else {
				g.code.MovRI64(RDX, 0)
				g.code.DivR(RCX)
			}
		case TokPercent:
			if signed {
				g.code.Cqo()
				g.code.IdivR(RCX)
			} else {
				g.code.MovRI64(RDX, 0)
				g.code.DivR(RCX)
			}
			g.code.MovRR(RAX, RDX)
		case TokAmp:
			g.code.AndRR(RAX, RCX)
		case TokPipe:
			g.code.OrRR(RAX, RCX)
		case TokCaret:
			g.code.XorRR(RAX, RCX)
		case TokShl:
			g.code.ShlRCl(RAX)
		case TokShr:
			if signed {
				g.code.SarRCl(RAX)
			} else {
				g.code.ShrRCl(RAX)
			}
		case TokEqEq:
			g.code.CmpRR(RAX, RCX)
			g.code.SetccRax(CC_E)
		case TokNotEq:
			g.code.CmpRR(RAX, RCX)
			g.code.SetccRax(CC_NE)
		case TokLt:
			g.code.CmpRR(RAX, RCX)
			if signed {
				g.code.SetccRax(CC_L)
			} else {
				g.code.SetccRax(CC_B)
			}
		case TokLtEq:
			g.code.CmpRR(RAX, RCX)
			if signed {
				g.code.SetccRax(CC_LE)
			} else {
				g.code.SetccRax(CC_BE)
			}
		case TokGt:
			g.code.CmpRR(RAX, RCX)
			if signed {
				g.code.SetccRax(CC_G)
			} else {
				g.code.SetccRax(CC_A)
			}
		case TokGtEq:
			g.code.CmpRR(RAX, RCX)
			if signed {
				g.code.SetccRax(CC_GE)
			} else {
				g.code.SetccRax(CC_AE)
			}
		}
		return nil
	case *CastExpr:
		if err := g.emitExpr(x.Operand, 0); err != nil {
			return err
		}
		if x.exprType().Kind == TyInt {
			g.code.CastRax(x.exprType().Size, x.exprType().Signed)
		} else if x.exprType().Kind == TyBool {
			g.code.TestRR(RAX, RAX)
			g.code.SetccRax(CC_NE)
		}
		return nil
	case *CallExpr:
		if x.Builtin == "cast" {
			if err := g.emitExpr(x.Args[0].Expr, 0); err != nil {
				return err
			}
			if x.exprType().Kind == TyInt {
				g.code.CastRax(x.exprType().Size, x.exprType().Signed)
			} else if x.exprType().Kind == TyBool {
				g.code.TestRR(RAX, RAX)
				g.code.SetccRax(CC_NE)
			}
			return nil
		}
		if x.Builtin == "make_slice" {
			if err := g.emitExpr(x.Args[0].Expr, 0); err != nil {
				return err
			}
			g.code.Store(RBP, -destOff, RAX, 8)
			if err := g.emitExpr(x.Args[1].Expr, 0); err != nil {
				return err
			}
			g.code.Store(RBP, -(destOff - 8), RAX, 8)
			return nil
		}
		if x.EnumVariant != nil {
			vi := x.EnumVariant.Variants[x.VariantIdx]
			g.code.LeaMem(RAX, RBP, -destOff)
			g.zeroMem(RAX, x.EnumVariant.Size)
			g.code.MovRI64(R10, uint64(vi.Tag))
			g.code.Store(RAX, 0, R10, 8)
			for i, arg := range x.Args {
				ft := vi.Fields[i]
				foff := vi.Offsets[i]
				if ft.IsAggregate() {
					tmp := g.allocLocal(ft.Size)
					if err := g.emitExpr(arg.Expr, tmp); err != nil {
						return err
					}
					g.code.LeaMem(RAX, RBP, -destOff+foff)
					g.code.LeaMem(RCX, RBP, -tmp)
					g.copyMem(RAX, RCX, ft.Size)
				} else {
					if err := g.emitExpr(arg.Expr, 0); err != nil {
						return err
					}
					g.code.Store(RBP, -destOff+foff, RAX, ft.Size)
				}
			}
			return nil
		}
		return g.emitCall(x, destOff)
	case *FieldExpr:
		if x.IsEnumRef {
			g.code.LeaMem(RAX, RBP, -destOff)
			g.zeroMem(RAX, x.EnumInfo.Size)
			g.code.MovRI64(R10, uint64(x.VariantIx))
			g.code.Store(RAX, 0, R10, 8)
			return nil
		}
		var baseOff int
		ot := x.Obj.exprType()
		fieldOff := 0
		if ot.Kind == TyPtr {
			ot = ot.Elem
			if ot.Kind == TySlice {
				fieldOff = x.FieldIdx * 8
			} else {
				fieldOff = ot.Struct.Fields[x.FieldIdx].Offset
			}
			if err := g.emitExpr(x.Obj, 0); err != nil {
				return err
			}
			g.code.MovRR(RCX, RAX)
		} else {
			if ot.Kind == TySlice {
				fieldOff = x.FieldIdx * 8
			} else {
				fieldOff = ot.Struct.Fields[x.FieldIdx].Offset
			}
			// If obj is addressable, take its address; else materialize into temp
			if _, isId := x.Obj.(*IdentExpr); isId || isAddressableExpr(x.Obj) {
				if err := g.emitAddr(x.Obj); err != nil {
					return err
				}
				g.code.MovRR(RCX, RAX)
			} else {
				baseOff = g.allocLocal(ot.Size)
				if err := g.emitExpr(x.Obj, baseOff); err != nil {
					return err
				}
				g.code.LeaMem(RCX, RBP, -baseOff)
			}
		}
		if fieldOff != 0 {
			g.code.AddRI(RCX, int32(fieldOff))
		}
		if x.exprType().IsAggregate() {
			g.code.LeaMem(RAX, RBP, -destOff)
			g.copyMem(RAX, RCX, x.exprType().Size)
			return nil
		}
		g.code.Load(RAX, RCX, 0, x.exprType().Size, x.exprType().Signed)
		return nil
	case *IndexExpr:
		if err := g.emitAddr(x); err != nil {
			return err
		}
		if x.exprType().IsAggregate() {
			g.code.MovRR(RCX, RAX)
			g.code.LeaMem(RAX, RBP, -destOff)
			g.copyMem(RAX, RCX, x.exprType().Size)
			return nil
		}
		g.code.Load(RAX, RAX, 0, x.exprType().Size, x.exprType().Signed)
		return nil
	case *SliceExpr:
		var ptrTmp int
		ot := x.Obj.exprType()
		if ot.Kind == TyPtr {
			if err := g.emitExpr(x.Obj, 0); err != nil {
				return err
			}
			ptrTmp = g.allocLocal(8)
			g.code.Store(RBP, -ptrTmp, RAX, 8)
		} else {
			slTmp := g.allocLocal(16)
			if err := g.emitExpr(x.Obj, slTmp); err != nil {
				return err
			}
			ptrTmp = slTmp
		}
		startTmp := g.allocLocal(8)
		if err := g.emitExpr(x.Start, 0); err != nil {
			return err
		}
		g.code.Store(RBP, -startTmp, RAX, 8)
		if err := g.emitExpr(x.End, 0); err != nil {
			return err
		}
		// len = end - start
		g.code.Load(RCX, RBP, -startTmp, 8, false)
		g.code.SubRR(RAX, RCX)
		g.code.Store(RBP, -(destOff - 8), RAX, 8)
		// ptr = base + start * elemSize
		g.code.ImulRRI(RCX, RCX, int32(ot.Elem.Size))
		g.code.Load(RAX, RBP, -ptrTmp, 8, false)
		g.code.AddRR(RAX, RCX)
		g.code.Store(RBP, -destOff, RAX, 8)
		return nil
	case *StructLitExpr:
		si := x.exprType().Struct
		g.code.LeaMem(RAX, RBP, -destOff)
		g.zeroMem(RAX, si.Size)
		for _, fl := range x.Fields {
			var f FieldInfo
			for _, sf := range si.Fields {
				if sf.Name == fl.Name {
					f = sf
					break
				}
			}
			if f.Type.IsAggregate() {
				tmp := g.allocLocal(f.Type.Size)
				if err := g.emitExpr(fl.Expr, tmp); err != nil {
					return err
				}
				g.code.LeaMem(RAX, RBP, -destOff+f.Offset)
				g.code.LeaMem(RCX, RBP, -tmp)
				g.copyMem(RAX, RCX, f.Type.Size)
			} else {
				if err := g.emitExpr(fl.Expr, 0); err != nil {
					return err
				}
				g.code.Store(RBP, -destOff+f.Offset, RAX, f.Type.Size)
			}
		}
		return nil
	case *BlockExpr:
		return g.emitBlock(x, destOff)
	case *IfExpr:
		lblElse := g.code.NewLabel()
		lblEnd := g.code.NewLabel()
		if err := g.emitExpr(x.Cond, 0); err != nil {
			return err
		}
		g.code.TestRR(RAX, RAX)
		g.code.Jcc(CC_E, lblElse)
		if err := g.emitBlock(x.Then, destOff); err != nil {
			return err
		}
		g.code.Jmp(lblEnd)
		g.code.BindLabel(lblElse)
		if x.Else != nil {
			if err := g.emitExpr(x.Else, destOff); err != nil {
				return err
			}
		}
		g.code.BindLabel(lblEnd)
		return nil
	case *MatchExpr:
		return g.emitMatch(x, destOff)
	}
	return fmt.Errorf("%s: codegen unsupported expr %T", e.exprSpan(), e)
}

func isAddressableExpr(e Expr) bool {
	switch e.(type) {
	case *IdentExpr, *FieldExpr, *IndexExpr:
		return true
	case *UnaryExpr:
		return e.(*UnaryExpr).Op == TokStar
	}
	return false
}

func (g *Codegen) emitCall(x *CallExpr, destOff int) error {
	sig := x.Fn
	totalSlots := len(x.Args)
	hasSret := sig.Ret.IsAggregate()
	if hasSret {
		totalSlots++
	}
	if totalSlots > g.maxOutArgs {
		g.maxOutArgs = totalSlots
	}

	// Evaluate every argument into a temporary 8-byte slot first (prevents register clobbering across nested calls)
	argTmps := make([]int, len(x.Args))
	for i, arg := range x.Args {
		p := sig.Params[i]
		slot := g.allocLocal(8)
		argTmps[i] = slot
		if p.Mode == ModeInout {
			if err := g.emitAddr(arg.Expr); err != nil {
				return err
			}
			g.code.Store(RBP, -slot, RAX, 8)
		} else if p.Type.IsAggregate() {
			aggTmp := g.allocLocal(p.Type.Size)
			if err := g.emitExpr(arg.Expr, aggTmp); err != nil {
				return err
			}
			g.code.LeaMem(RAX, RBP, -aggTmp)
			g.code.Store(RBP, -slot, RAX, 8)
		} else {
			if err := g.emitExpr(arg.Expr, 0); err != nil {
				return err
			}
			g.code.Store(RBP, -slot, RAX, 8)
		}
	}

	// Place arguments into platform ABI registers/stack
	slotIdx := 0
	if hasSret {
		g.code.LeaMem(g.argReg(0), RBP, -destOff)
		slotIdx = 1
	}
	nRegArgs := g.maxArgRegs()
	for i, tmp := range argTmps {
		s := slotIdx + i
		if s < nRegArgs {
			g.code.Load(g.argReg(s), RBP, -tmp, 8, false)
		} else if g.targetLinux {
			g.code.Load(RAX, RBP, -tmp, 8, false)
			g.code.StoreRsp((s-6)*8, RAX)
		} else {
			g.code.Load(RAX, RBP, -tmp, 8, false)
			g.code.StoreRsp(0x20+(s-4)*8, RAX)
		}
	}

	if sig.Extern && !g.targetLinux {
		iatSlot, _ := importSlot(sig.Name)
		g.code.CallIAT(iatSlot)
	} else {
		g.code.CallLabel(g.fnLabels[sig.Name])
	}
	return nil
}

func (g *Codegen) emitMatch(x *MatchExpr, destOff int) error {
	st := x.Scrutinee.exprType()
	lblEnd := g.code.NewLabel()
	var scrutTmp int
	if st.IsAggregate() {
		scrutTmp = g.allocLocal(st.Size)
		if err := g.emitExpr(x.Scrutinee, scrutTmp); err != nil {
			return err
		}
	} else {
		scrutTmp = g.allocLocal(8)
		if err := g.emitExpr(x.Scrutinee, 0); err != nil {
			return err
		}
		g.code.Store(RBP, -scrutTmp, RAX, 8)
	}

	for _, arm := range x.Arms {
		lblNext := g.code.NewLabel()
		switch arm.PatternKind {
		case PatWild:
			// always matches
		case PatInt:
			g.code.Load(RAX, RBP, -scrutTmp, 8, false)
			g.code.MovRI64(RCX, arm.LitVal)
			g.code.CmpRR(RAX, RCX)
			g.code.Jcc(CC_NE, lblNext)
		case PatBool:
			g.code.Load(RAX, RBP, -scrutTmp, 8, false)
			var v uint64
			if arm.LitBool {
				v = 1
			}
			g.code.MovRI64(RCX, v)
			g.code.CmpRR(RAX, RCX)
			g.code.Jcc(CC_NE, lblNext)
		case PatVariant:
			g.code.Load(RAX, RBP, -scrutTmp, 8, false) // tag at offset 0
			g.code.MovRI64(RCX, uint64(arm.VariantIdx))
			g.code.CmpRR(RAX, RCX)
			g.code.Jcc(CC_NE, lblNext)
			// Bind payload fields
			vi := st.Enum.Variants[arm.VariantIdx]
			for bi, lv := range arm.BindLocals {
				foff := vi.Offsets[bi]
				if lv.Type.IsAggregate() {
					g.code.LeaMem(RAX, RBP, -lv.Offset)
					g.code.LeaMem(RCX, RBP, -scrutTmp+foff)
					g.copyMem(RAX, RCX, lv.Type.Size)
				} else {
					g.code.Load(RAX, RBP, -scrutTmp+foff, lv.Type.Size, lv.Type.Signed)
					g.code.Store(RBP, -lv.Offset, RAX, lv.Type.Size)
				}
			}
		}
		if err := g.emitExpr(arm.Body, destOff); err != nil {
			return err
		}
		g.code.Jmp(lblEnd)
		g.code.BindLabel(lblNext)
	}
	g.code.BindLabel(lblEnd)
	return nil
}
