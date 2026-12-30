package main

import "fmt"

type TypeKind int

const (
	TyVoid TypeKind = iota
	TyBool
	TyInt
	TyPtr
	TySlice
	TyStruct
	TyEnum
)

type Type struct {
	Kind    TypeKind
	Name    string
	Size    int
	Align   int
	Signed  bool // for TyInt
	Elem    *Type
	Mutable bool
	Struct  *StructInfo
	Enum    *EnumInfo
}

func (t *Type) String() string {
	if t == nil {
		return "void"
	}
	switch t.Kind {
	case TySlice:
		return "[" + t.Elem.String() + "]"
	case TyPtr:
		if t.Mutable {
			return "*mut " + t.Elem.String()
		}
		return "*" + t.Elem.String()
	default:
		return t.Name
	}
}

func (t *Type) IsScalar() bool {
	return t.Kind == TyVoid || t.Kind == TyBool || t.Kind == TyInt || t.Kind == TyPtr
}

func (t *Type) IsAggregate() bool {
	return t.Kind == TySlice || t.Kind == TyStruct || t.Kind == TyEnum
}

func (t *Type) SameAs(o *Type) bool {
	if t == o {
		return true
	}
	if t == nil || o == nil || t.Kind != o.Kind {
		return false
	}
	switch t.Kind {
	case TyInt:
		return t.Size == o.Size && t.Signed == o.Signed
	case TyBool, TyVoid:
		return true
	case TyPtr:
		return t.Elem.SameAs(o.Elem)
	case TySlice:
		return t.Elem.SameAs(o.Elem)
	case TyStruct:
		return t.Struct == o.Struct
	case TyEnum:
		return t.Enum == o.Enum
	}
	return false
}

type FieldInfo struct {
	Name   string
	Type   *Type
	Offset int
}

type StructInfo struct {
	Name   string
	Fields []FieldInfo
	Size   int
	Align  int
	Type   *Type
}

type VariantInfo struct {
	Name    string
	Tag     int
	Fields  []*Type
	Offsets []int
}

type EnumInfo struct {
	Name     string
	Variants []VariantInfo
	Size     int
	Align    int
	Type     *Type
}

type FnParamSig struct {
	Name string
	Mode ParamMode
	Type *Type
}

type FnSig struct {
	Name   string
	Extern bool
	Params []FnParamSig
	Ret    *Type
	Decl   *FnDecl
	Locals []*LocalVar
}

type LocalVar struct {
	Name       string
	Type       *Type
	Mutable    bool
	IsParam    bool
	IsIndirect bool // inout param or aggregate param passed by hidden pointer
	Offset     int  // negative offset from RBP (positive magnitude, used as [rbp - Offset])
}

var (
	tyVoid  = &Type{Kind: TyVoid, Name: "void", Size: 0, Align: 1}
	tyBool  = &Type{Kind: TyBool, Name: "bool", Size: 1, Align: 1}
	tyI8    = &Type{Kind: TyInt, Name: "i8", Size: 1, Align: 1, Signed: true}
	tyI16   = &Type{Kind: TyInt, Name: "i16", Size: 2, Align: 2, Signed: true}
	tyI32   = &Type{Kind: TyInt, Name: "i32", Size: 4, Align: 4, Signed: true}
	tyI64   = &Type{Kind: TyInt, Name: "i64", Size: 8, Align: 8, Signed: true}
	tyU8    = &Type{Kind: TyInt, Name: "u8", Size: 1, Align: 1, Signed: false}
	tyU16   = &Type{Kind: TyInt, Name: "u16", Size: 2, Align: 2, Signed: false}
	tyU32   = &Type{Kind: TyInt, Name: "u32", Size: 4, Align: 4, Signed: false}
	tyU64   = &Type{Kind: TyInt, Name: "u64", Size: 8, Align: 8, Signed: false}
	tyUsize = &Type{Kind: TyInt, Name: "usize", Size: 8, Align: 8, Signed: false}
	tyIsize = &Type{Kind: TyInt, Name: "isize", Size: 8, Align: 8, Signed: true}
)

var primTypes = map[string]*Type{
	"void":  tyVoid,
	"bool":  tyBool,
	"i8":    tyI8,
	"i16":   tyI16,
	"i32":   tyI32,
	"i64":   tyI64,
	"u8":    tyU8,
	"u16":   tyU16,
	"u32":   tyU32,
	"u64":   tyU64,
	"usize": tyUsize,
	"isize": tyIsize,
}

func alignUp(n, a int) int {
	if a <= 1 {
		return n
	}
	return (n + a - 1) &^ (a - 1)
}

func ptrType(elem *Type, mut bool) *Type {
	return &Type{Kind: TyPtr, Size: 8, Align: 8, Elem: elem, Mutable: mut}
}

func sliceType(elem *Type) *Type {
	return &Type{Kind: TySlice, Size: 16, Align: 8, Elem: elem}
}

type Checker struct {
	prog     *Program
	structs  map[string]*StructInfo
	enums    map[string]*EnumInfo
	funcs    map[string]*FnSig
	variants map[string]struct {
		E   *EnumInfo
		Idx int
	} // unqualified lookup
	scopes    []map[string]*LocalVar
	curFn     *FnSig
	loopDepth int
}

func CheckProgram(prog *Program) (*Checker, error) {
	c := &Checker{
		prog:    prog,
		structs: make(map[string]*StructInfo),
		enums:   make(map[string]*EnumInfo),
		funcs:   make(map[string]*FnSig),
		variants: make(map[string]struct {
			E   *EnumInfo
			Idx int
		}),
	}

	// Register nominal types first
	for _, sd := range prog.Structs {
		if _, dup := c.structs[sd.Name]; dup {
			return nil, fmt.Errorf("%s: duplicate struct %q", sd.Span, sd.Name)
		}
		info := &StructInfo{Name: sd.Name}
		info.Type = &Type{Kind: TyStruct, Name: sd.Name, Struct: info}
		c.structs[sd.Name] = info
	}
	for _, ed := range prog.Enums {
		if _, dup := c.enums[ed.Name]; dup {
			return nil, fmt.Errorf("%s: duplicate enum %q", ed.Span, ed.Name)
		}
		info := &EnumInfo{Name: ed.Name}
		info.Type = &Type{Kind: TyEnum, Name: ed.Name, Enum: info}
		c.enums[ed.Name] = info
	}

	// Resolve struct layouts (simple fixpoint in case of order dependency)
	for _, sd := range prog.Structs {
		if err := c.layoutStruct(sd); err != nil {
			return nil, err
		}
	}
	for _, ed := range prog.Enums {
		if err := c.layoutEnum(ed); err != nil {
			return nil, err
		}
	}

	// Register function signatures
	for _, fn := range prog.Funcs {
		if _, dup := c.funcs[fn.Name]; dup {
			return nil, fmt.Errorf("%s: duplicate function %q", fn.Span, fn.Name)
		}
		sig := &FnSig{Name: fn.Name, Extern: fn.Extern, Decl: fn}
		for _, p := range fn.Params {
			ty, err := c.resolveType(p.Type)
			if err != nil {
				return nil, err
			}
			sig.Params = append(sig.Params, FnParamSig{Name: p.Name, Mode: p.Mode, Type: ty})
		}
		if fn.RetType != nil {
			ty, err := c.resolveType(fn.RetType)
			if err != nil {
				return nil, err
			}
			sig.Ret = ty
		} else {
			sig.Ret = tyVoid
		}
		c.funcs[fn.Name] = sig
		fn.Resolved = sig
	}

	// Check function bodies
	for _, fn := range prog.Funcs {
		if fn.Extern {
			continue
		}
		if err := c.checkFn(fn); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *Checker) resolveType(tr *TypeRef) (*Type, error) {
	if tr == nil {
		return tyVoid, nil
	}
	switch tr.Kind {
	case TypeRefNamed:
		if pt, ok := primTypes[tr.Name]; ok {
			return pt, nil
		}
		if si, ok := c.structs[tr.Name]; ok {
			return si.Type, nil
		}
		if ei, ok := c.enums[tr.Name]; ok {
			return ei.Type, nil
		}
		return nil, fmt.Errorf("%s: unknown type %q", tr.Span, tr.Name)
	case TypeRefPtr:
		elem, err := c.resolveType(tr.Elem)
		if err != nil {
			return nil, err
		}
		return ptrType(elem, tr.Mutable), nil
	case TypeRefSlice:
		elem, err := c.resolveType(tr.Elem)
		if err != nil {
			return nil, err
		}
		return sliceType(elem), nil
	}
	return nil, fmt.Errorf("%s: invalid type ref", tr.Span)
}

func (c *Checker) layoutStruct(sd *StructDecl) error {
	info := c.structs[sd.Name]
	if info.Size > 0 {
		return nil
	}
	if len(sd.Fields) == 0 {
		info.Align = 1
		info.Type.Size = 0
		info.Type.Align = 1
		return nil
	}
	off := 0
	maxAlign := 1
	info.Fields = nil
	for _, f := range sd.Fields {
		ft, err := c.resolveType(f.Type)
		if err != nil {
			return err
		}
		if ft.Kind == TyStruct && ft.Size == 0 && len(ft.Struct.Fields) == 0 {
			for _, other := range c.prog.Structs {
				if other.Name == ft.Name && len(other.Fields) > 0 {
					if err := c.layoutStruct(other); err != nil {
						return err
					}
					break
				}
			}
		}
		off = alignUp(off, ft.Align)
		info.Fields = append(info.Fields, FieldInfo{Name: f.Name, Type: ft, Offset: off})
		off += ft.Size
		if ft.Align > maxAlign {
			maxAlign = ft.Align
		}
	}
	info.Size = alignUp(off, maxAlign)
	info.Align = maxAlign
	info.Type.Size = info.Size
	info.Type.Align = info.Align
	return nil
}

func (c *Checker) layoutEnum(ed *EnumDecl) error {
	info := c.enums[ed.Name]
	maxPayload := 0
	for i, v := range ed.Variants {
		vi := VariantInfo{Name: v.Name, Tag: i}
		off := 8 // tag is 8 bytes at offset 0
		for _, ftr := range v.Fields {
			ft, err := c.resolveType(ftr)
			if err != nil {
				return err
			}
			al := ft.Align
			if al < 1 {
				al = 1
			}
			off = alignUp(off, al)
			vi.Fields = append(vi.Fields, ft)
			vi.Offsets = append(vi.Offsets, off)
			off += ft.Size
		}
		payload := off - 8
		if payload > maxPayload {
			maxPayload = payload
		}
		info.Variants = append(info.Variants, vi)
		c.variants[v.Name] = struct {
			E   *EnumInfo
			Idx int
		}{E: info, Idx: i}
	}
	info.Size = alignUp(8+maxPayload, 8)
	info.Align = 8
	info.Type.Size = info.Size
	info.Type.Align = 8
	return nil
}

func (c *Checker) pushScope() { c.scopes = append(c.scopes, make(map[string]*LocalVar)) }
func (c *Checker) popScope()  { c.scopes = c.scopes[:len(c.scopes)-1] }
func (c *Checker) addLocal(name string, ty *Type, mut, isParam, isIndirect bool) *LocalVar {
	lv := &LocalVar{Name: name, Type: ty, Mutable: mut, IsParam: isParam, IsIndirect: isIndirect}
	c.scopes[len(c.scopes)-1][name] = lv
	c.curFn.Locals = append(c.curFn.Locals, lv)
	return lv
}
func (c *Checker) lookupLocal(name string) *LocalVar {
	for i := len(c.scopes) - 1; i >= 0; i-- {
		if lv, ok := c.scopes[i][name]; ok {
			return lv
		}
	}
	return nil
}

func (c *Checker) checkFn(fn *FnDecl) error {
	c.curFn = fn.Resolved
	c.scopes = nil
	c.pushScope()
	for _, p := range fn.Resolved.Params {
		indirect := p.Mode == ModeInout || p.Type.IsAggregate()
		c.addLocal(p.Name, p.Type, p.Mode == ModeInout || p.Mode == ModeSink, true, indirect)
	}
	bt, err := c.checkBlock(fn.Body, fn.Resolved.Ret)
	if err != nil {
		return err
	}
	_ = bt
	c.popScope()
	return nil
}

func (c *Checker) checkBlock(blk *BlockExpr, expected *Type) (*Type, error) {
	c.pushScope()
	defer c.popScope()
	for _, st := range blk.Stmts {
		if err := c.checkStmt(st); err != nil {
			return nil, err
		}
	}
	if blk.Tail != nil {
		t, err := c.checkExpr(blk.Tail, expected)
		if err != nil {
			return nil, err
		}
		blk.setType(t)
		return t, nil
	}
	blk.setType(tyVoid)
	return tyVoid, nil
}

func (c *Checker) checkStmt(st Stmt) error {
	switch s := st.(type) {
	case *VarStmt:
		var exp *Type
		if s.Type != nil {
			var err error
			exp, err = c.resolveType(s.Type)
			if err != nil {
				return err
			}
		}
		it, err := c.checkExpr(s.Init, exp)
		if err != nil {
			return err
		}
		ty := it
		if exp != nil {
			if !c.assignable(exp, s.Init) {
				return fmt.Errorf("%s: cannot assign %s to %s", s.Span, it, exp)
			}
			ty = exp
		}
		s.Local = c.addLocal(s.Name, ty, s.Mutable, false, false)
		return nil
	case *AssignStmt:
		tt, err := c.checkExpr(s.Target, nil)
		if err != nil {
			return err
		}
		vt, err := c.checkExpr(s.Value, tt)
		if err != nil {
			return err
		}
		if !c.assignable(tt, s.Value) {
			return fmt.Errorf("%s: cannot assign %s to %s", s.Span, vt, tt)
		}
		return nil
	case *ReturnStmt:
		if s.Value != nil {
			vt, err := c.checkExpr(s.Value, c.curFn.Ret)
			if err != nil {
				return err
			}
			if !c.assignable(c.curFn.Ret, s.Value) {
				return fmt.Errorf("%s: return type mismatch: got %s, expected %s", s.Span, vt, c.curFn.Ret)
			}
		}
		return nil
	case *WhileStmt:
		ct, err := c.checkExpr(s.Cond, tyBool)
		if err != nil {
			return err
		}
		if ct.Kind != TyBool {
			return fmt.Errorf("%s: while condition must be bool, got %s", s.Span, ct)
		}
		c.loopDepth++
		_, err = c.checkBlock(s.Body, tyVoid)
		c.loopDepth--
		return err
	case *ForStmt:
		if rng, ok := s.Iter.(*RangeExpr); ok {
			st, err := c.checkExpr(rng.Start, tyUsize)
			if err != nil {
				return err
			}
			if _, err := c.checkExpr(rng.End, st); err != nil {
				return err
			}
			s.IsRange = true
			s.ElemType = st
			c.pushScope()
			s.Var = c.addLocal(s.VarName, st, false, false, false)
			c.loopDepth++
			for _, bst := range s.Body.Stmts {
				if err := c.checkStmt(bst); err != nil {
					c.loopDepth--
					c.popScope()
					return err
				}
			}
			if s.Body.Tail != nil {
				if _, err := c.checkExpr(s.Body.Tail, tyVoid); err != nil {
					c.loopDepth--
					c.popScope()
					return err
				}
			}
			c.loopDepth--
			c.popScope()
			return nil
		}
		it, err := c.checkExpr(s.Iter, nil)
		if err != nil {
			return err
		}
		if it.Kind != TySlice {
			return fmt.Errorf("%s: for-in expects range or slice, got %s", s.Span, it)
		}
		s.IsRange = false
		s.ElemType = it.Elem
		c.pushScope()
		s.Var = c.addLocal(s.VarName, it.Elem, false, false, false)
		c.loopDepth++
		for _, bst := range s.Body.Stmts {
			if err := c.checkStmt(bst); err != nil {
				c.loopDepth--
				c.popScope()
				return err
			}
		}
		if s.Body.Tail != nil {
			if _, err := c.checkExpr(s.Body.Tail, tyVoid); err != nil {
				c.loopDepth--
				c.popScope()
				return err
			}
		}
		c.loopDepth--
		c.popScope()
		return nil
	case *BreakStmt, *ContinueStmt:
		if c.loopDepth == 0 {
			return fmt.Errorf("break/continue outside loop")
		}
		return nil
	case *ExprStmt:
		_, err := c.checkExpr(s.Expr, nil)
		return err
	}
	return fmt.Errorf("unknown stmt")
}

func (c *Checker) assignable(dst *Type, src Expr) bool {
	st := src.exprType()
	if dst.SameAs(st) {
		return true
	}
	// Allow integer literal coercion to any int type
	if _, ok := src.(*IntLitExpr); ok && dst.Kind == TyInt {
		src.setType(dst)
		return true
	}
	// Allow raw pointer mutability coercion (*mut T -> *T) and *void <-> *T
	if dst.Kind == TyPtr && st.Kind == TyPtr {
		if dst.Elem.Kind == TyVoid || st.Elem.Kind == TyVoid {
			return true
		}
		if dst.Elem.SameAs(st.Elem) {
			return true
		}
	}
	// Allow int <-> int if one is literal inside unary minus
	if un, ok := src.(*UnaryExpr); ok && un.Op == TokMinus && dst.Kind == TyInt {
		if _, ok := un.Operand.(*IntLitExpr); ok {
			un.Operand.setType(dst)
			un.setType(dst)
			return true
		}
	}
	return false
}

func (c *Checker) checkExpr(e Expr, expected *Type) (*Type, error) {
	switch x := e.(type) {
	case *IntLitExpr:
		ty := tyI64
		if x.IsByte {
			ty = tyU8
		} else if expected != nil && expected.Kind == TyInt {
			ty = expected
		}
		x.setType(ty)
		return ty, nil
	case *BoolLitExpr:
		x.setType(tyBool)
		return tyBool, nil
	case *StringLitExpr:
		ty := sliceType(tyU8)
		x.setType(ty)
		return ty, nil
	case *IdentExpr:
		if lv := c.lookupLocal(x.Name); lv != nil {
			x.Local = lv
			x.setType(lv.Type)
			return lv.Type, nil
		}
		// Unqualified unit enum variant (e.g. EmptyInput)
		if v, ok := c.variants[x.Name]; ok && len(v.E.Variants[v.Idx].Fields) == 0 {
			x.setType(v.E.Type)
			return v.E.Type, nil
		}
		return nil, fmt.Errorf("%s: undefined identifier %q", x.Span, x.Name)
	case *UnaryExpr:
		switch x.Op {
		case TokMinus:
			t, err := c.checkExpr(x.Operand, expected)
			if err != nil {
				return nil, err
			}
			x.setType(t)
			return t, nil
		case TokNot:
			t, err := c.checkExpr(x.Operand, tyBool)
			if err != nil {
				return nil, err
			}
			x.setType(t)
			return t, nil
		case TokStar:
			pt, err := c.checkExpr(x.Operand, nil)
			if err != nil {
				return nil, err
			}
			if pt.Kind != TyPtr {
				return nil, fmt.Errorf("%s: cannot dereference non-pointer %s", x.Span, pt)
			}
			x.setType(pt.Elem)
			return pt.Elem, nil
		case TokAmp:
			vt, err := c.checkExpr(x.Operand, nil)
			if err != nil {
				return nil, err
			}
			pt := ptrType(vt, true)
			x.setType(pt)
			return pt, nil
		case TokInout, TokSink:
			t, err := c.checkExpr(x.Operand, expected)
			if err != nil {
				return nil, err
			}
			x.setType(t)
			return t, nil
		}
	case *BinaryExpr:
		lt, err := c.checkExpr(x.Left, nil)
		if err != nil {
			return nil, err
		}
		var rexp *Type
		if lt.Kind == TyInt {
			rexp = lt
		} else if x.Op == TokAnd || x.Op == TokOr {
			rexp = tyBool
		}
		rt, err := c.checkExpr(x.Right, rexp)
		if err != nil {
			return nil, err
		}
		// Coerce integer literal on left to match right if right wasn't coerced
		if _, ok := x.Left.(*IntLitExpr); ok && rt.Kind == TyInt {
			x.Left.setType(rt)
			lt = rt
		}
		if _, ok := x.Right.(*IntLitExpr); ok && lt.Kind == TyInt {
			x.Right.setType(lt)
			rt = lt
		}
		switch x.Op {
		case TokEqEq, TokNotEq, TokLt, TokLtEq, TokGt, TokGtEq, TokAnd, TokOr:
			x.setType(tyBool)
			return tyBool, nil
		case TokPlus, TokMinus, TokStar, TokSlash, TokPercent, TokAmp, TokPipe, TokCaret, TokShl, TokShr:
			res := lt
			if rt.Kind == TyInt && lt.Kind == TyInt && rt.Size > lt.Size {
				res = rt
			}
			x.setType(res)
			return res, nil
		}
	case *CastExpr:
		if _, err := c.checkExpr(x.Operand, nil); err != nil {
			return nil, err
		}
		tt, err := c.resolveType(x.Target)
		if err != nil {
			return nil, err
		}
		x.setType(tt)
		return tt, nil
	case *CallExpr:
		// Check callee: ident (fn, prim cast, builtin, enum variant) or Enum.Variant
		if id, ok := x.Callee.(*IdentExpr); ok {
			// Primitive type cast syntax: u32(x), i64(x), bool(x)
			if pt, ok := primTypes[id.Name]; ok {
				if len(x.Args) != 1 {
					return nil, fmt.Errorf("%s: cast %s() expects 1 argument", x.Span, id.Name)
				}
				if _, err := c.checkExpr(x.Args[0].Expr, nil); err != nil {
					return nil, err
				}
				x.Builtin = "cast"
				x.setType(pt)
				return pt, nil
			}
			// Builtin: make_slice(ptr, len) -> [u8] / [T]
			if id.Name == "make_slice" {
				if len(x.Args) != 2 {
					return nil, fmt.Errorf("%s: make_slice(ptr, len) expects 2 arguments", x.Span)
				}
				pt, err := c.checkExpr(x.Args[0].Expr, nil)
				if err != nil {
					return nil, err
				}
				if pt.Kind != TyPtr {
					return nil, fmt.Errorf("%s: make_slice first arg must be pointer, got %s", x.Span, pt)
				}
				if _, err := c.checkExpr(x.Args[1].Expr, tyUsize); err != nil {
					return nil, err
				}
				st := sliceType(pt.Elem)
				x.Builtin = "make_slice"
				x.setType(st)
				return st, nil
			}
			if sig, ok := c.funcs[id.Name]; ok {
				if len(x.Args) != len(sig.Params) {
					return nil, fmt.Errorf("%s: %s expects %d args, got %d", x.Span, id.Name, len(sig.Params), len(x.Args))
				}
				for i, arg := range x.Args {
					if _, err := c.checkExpr(arg.Expr, sig.Params[i].Type); err != nil {
						return nil, err
					}
					if !c.assignable(sig.Params[i].Type, arg.Expr) {
						return nil, fmt.Errorf("%s: arg %d of %s: got %s, expected %s", x.Span, i, id.Name, arg.Expr.exprType(), sig.Params[i].Type)
					}
					x.Args[i].Mode = sig.Params[i].Mode
				}
				x.Fn = sig
				x.setType(sig.Ret)
				return sig.Ret, nil
			}
			if v, ok := c.variants[id.Name]; ok {
				vi := v.E.Variants[v.Idx]
				if len(x.Args) != len(vi.Fields) {
					return nil, fmt.Errorf("%s: variant %s expects %d args, got %d", x.Span, id.Name, len(vi.Fields), len(x.Args))
				}
				for i, arg := range x.Args {
					if _, err := c.checkExpr(arg.Expr, vi.Fields[i]); err != nil {
						return nil, err
					}
					if !c.assignable(vi.Fields[i], arg.Expr) {
						return nil, fmt.Errorf("%s: variant arg %d mismatch", x.Span, i)
					}
				}
				x.EnumVariant = v.E
				x.VariantIdx = v.Idx
				x.setType(v.E.Type)
				return v.E.Type, nil
			}
			return nil, fmt.Errorf("%s: unknown function or variant %q", x.Span, id.Name)
		}
		if fe, ok := x.Callee.(*FieldExpr); ok {
			if objId, ok := fe.Obj.(*IdentExpr); ok {
				if ei, ok := c.enums[objId.Name]; ok {
					for i, vi := range ei.Variants {
						if vi.Name == fe.Field {
							if len(x.Args) != len(vi.Fields) {
								return nil, fmt.Errorf("%s: variant %s.%s expects %d args, got %d", x.Span, ei.Name, vi.Name, len(vi.Fields), len(x.Args))
							}
							for j, arg := range x.Args {
								if _, err := c.checkExpr(arg.Expr, vi.Fields[j]); err != nil {
									return nil, err
								}
								if !c.assignable(vi.Fields[j], arg.Expr) {
									return nil, fmt.Errorf("%s: variant arg %d mismatch", x.Span, j)
								}
							}
							x.EnumVariant = ei
							x.VariantIdx = i
							x.setType(ei.Type)
							return ei.Type, nil
						}
					}
					return nil, fmt.Errorf("%s: enum %s has no variant %q", x.Span, ei.Name, fe.Field)
				}
			}
		}
		return nil, fmt.Errorf("%s: unsupported call target", x.Span)
	case *FieldExpr:
		// Enum unit variant reference: Foo.Bar
		if objId, ok := x.Obj.(*IdentExpr); ok && c.lookupLocal(objId.Name) == nil {
			if ei, ok := c.enums[objId.Name]; ok {
				for i, vi := range ei.Variants {
					if vi.Name == x.Field && len(vi.Fields) == 0 {
						x.IsEnumRef = true
						x.EnumInfo = ei
						x.VariantIx = i
						x.setType(ei.Type)
						return ei.Type, nil
					}
				}
			}
		}
		ot, err := c.checkExpr(x.Obj, nil)
		if err != nil {
			return nil, err
		}
		// Auto-deref pointer to struct/slice
		if ot.Kind == TyPtr && (ot.Elem.Kind == TyStruct || ot.Elem.Kind == TySlice) {
			ot = ot.Elem
		}
		if ot.Kind == TySlice {
			switch x.Field {
			case "ptr":
				pt := ptrType(ot.Elem, true)
				x.FieldIdx = 0
				x.setType(pt)
				return pt, nil
			case "len":
				x.FieldIdx = 1
				x.setType(tyUsize)
				return tyUsize, nil
			default:
				return nil, fmt.Errorf("%s: slice has no field %q", x.Span, x.Field)
			}
		}
		if ot.Kind == TyStruct {
			for i, f := range ot.Struct.Fields {
				if f.Name == x.Field {
					x.FieldIdx = i
					x.setType(f.Type)
					return f.Type, nil
				}
			}
			return nil, fmt.Errorf("%s: struct %s has no field %q", x.Span, ot.Name, x.Field)
		}
		return nil, fmt.Errorf("%s: cannot access field %q on %s", x.Span, x.Field, ot)
	case *IndexExpr:
		ot, err := c.checkExpr(x.Obj, nil)
		if err != nil {
			return nil, err
		}
		if _, err := c.checkExpr(x.Index, tyUsize); err != nil {
			return nil, err
		}
		if ot.Kind != TySlice && ot.Kind != TyPtr {
			return nil, fmt.Errorf("%s: cannot index %s", x.Span, ot)
		}
		x.setType(ot.Elem)
		return ot.Elem, nil
	case *SliceExpr:
		ot, err := c.checkExpr(x.Obj, nil)
		if err != nil {
			return nil, err
		}
		if _, err := c.checkExpr(x.Start, tyUsize); err != nil {
			return nil, err
		}
		if _, err := c.checkExpr(x.End, tyUsize); err != nil {
			return nil, err
		}
		if ot.Kind != TySlice && ot.Kind != TyPtr {
			return nil, fmt.Errorf("%s: cannot slice %s", x.Span, ot)
		}
		st := sliceType(ot.Elem)
		x.setType(st)
		return st, nil
	case *StructLitExpr:
		si, ok := c.structs[x.Name]
		if !ok {
			return nil, fmt.Errorf("%s: unknown struct %q", x.Span, x.Name)
		}
		for _, fl := range x.Fields {
			var ft *Type
			for _, sf := range si.Fields {
				if sf.Name == fl.Name {
					ft = sf.Type
					break
				}
			}
			if ft == nil {
				return nil, fmt.Errorf("%s: struct %s has no field %q", x.Span, si.Name, fl.Name)
			}
			if _, err := c.checkExpr(fl.Expr, ft); err != nil {
				return nil, err
			}
			if !c.assignable(ft, fl.Expr) {
				return nil, fmt.Errorf("%s: field %s.%s type mismatch", x.Span, si.Name, fl.Name)
			}
		}
		x.setType(si.Type)
		return si.Type, nil
	case *BlockExpr:
		return c.checkBlock(x, expected)
	case *IfExpr:
		ct, err := c.checkExpr(x.Cond, tyBool)
		if err != nil {
			return nil, err
		}
		if ct.Kind != TyBool {
			return nil, fmt.Errorf("%s: if condition must be bool, got %s", x.Span, ct)
		}
		tt, err := c.checkBlock(x.Then, expected)
		if err != nil {
			return nil, err
		}
		if x.Else != nil {
			et, err := c.checkExpr(x.Else, expected)
			if err != nil {
				return nil, err
			}
			if tt.Kind == TyVoid {
				x.setType(et)
				return et, nil
			}
		} else {
			x.setType(tyVoid)
			return tyVoid, nil
		}
		x.setType(tt)
		return tt, nil
	case *MatchExpr:
		st, err := c.checkExpr(x.Scrutinee, nil)
		if err != nil {
			return nil, err
		}
		resTy := expected
		for i := range x.Arms {
			arm := &x.Arms[i]
			c.pushScope()
			if arm.PatternKind == PatVariant {
				if st.Kind != TyEnum {
					c.popScope()
					return nil, fmt.Errorf("%s: variant pattern on non-enum %s", arm.Span, st)
				}
				found := -1
				for vi, v := range st.Enum.Variants {
					if v.Name == arm.VariantName {
						found = vi
						break
					}
				}
				if found < 0 {
					c.popScope()
					return nil, fmt.Errorf("%s: enum %s has no variant %q", arm.Span, st.Name, arm.VariantName)
				}
				arm.VariantIdx = found
				vi := st.Enum.Variants[found]
				if len(arm.Bindings) != len(vi.Fields) {
					c.popScope()
					return nil, fmt.Errorf("%s: variant %s expects %d bindings, got %d", arm.Span, vi.Name, len(vi.Fields), len(arm.Bindings))
				}
				for bi, bname := range arm.Bindings {
					lv := c.addLocal(bname, vi.Fields[bi], false, false, false)
					arm.BindLocals = append(arm.BindLocals, lv)
				}
			}
			bt, err := c.checkExpr(arm.Body, expected)
			c.popScope()
			if err != nil {
				return nil, err
			}
			if resTy == nil {
				resTy = bt
			}
		}
		if resTy == nil {
			resTy = tyVoid
		}
		x.setType(resTy)
		return resTy, nil
	}
	return nil, fmt.Errorf("unsupported expression")
}
