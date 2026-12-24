package main

type Program struct {
	Imports []string
	Structs []*StructDecl
	Enums   []*EnumDecl
	Funcs   []*FnDecl
}

type TypeRefKind int

const (
	TypeRefNamed TypeRefKind = iota
	TypeRefSlice
	TypeRefPtr
)

type TypeRef struct {
	Kind    TypeRefKind
	Name    string
	Elem    *TypeRef
	Mutable bool
	Span    Span
}

type ParamMode int

const (
	ModeLet ParamMode = iota
	ModeInout
	ModeSink
)

type Param struct {
	Name string
	Mode ParamMode
	Type *TypeRef
	Span Span
}

type FnDecl struct {
	Name     string
	Pub      bool
	Extern   bool
	Params   []Param
	RetType  *TypeRef // nil means void
	Body     *BlockExpr
	Span     Span
	Resolved *FnSig // filled by checker
}

type FieldDecl struct {
	Name string
	Type *TypeRef
	Span Span
}

type StructDecl struct {
	Name   string
	Pub    bool
	Fields []FieldDecl
	Span   Span
}

type VariantDecl struct {
	Name   string
	Fields []*TypeRef
	Span   Span
}

type EnumDecl struct {
	Name     string
	Pub      bool
	Variants []VariantDecl
	Span     Span
}

// Statements
type Stmt interface{ stmtNode() }

type VarStmt struct {
	Name    string
	Mutable bool
	Type    *TypeRef // optional
	Init    Expr
	Span    Span
	Local   *LocalVar // filled by checker
}

type AssignStmt struct {
	Target Expr
	Op     TokenKind // TokEq, TokPlusEq, TokMinusEq, TokStarEq, TokSlashEq
	Value  Expr
	Span   Span
}

type ReturnStmt struct {
	Value Expr // optional
	Span  Span
}

type WhileStmt struct {
	Cond Expr
	Body *BlockExpr
	Span Span
}

type ForStmt struct {
	VarName string
	Iter    Expr // RangeExpr or slice
	Body    *BlockExpr
	Span    Span
	Var     *LocalVar // filled by checker
	// For slice iteration
	IsRange   bool
	ElemType  *Type
	SliceTemp int // filled by codegen
}

type BreakStmt struct{ Span Span }
type ContinueStmt struct{ Span Span }
type ExprStmt struct {
	Expr Expr
	Span Span
}

func (*VarStmt) stmtNode()      {}
func (*AssignStmt) stmtNode()   {}
func (*ReturnStmt) stmtNode()   {}
func (*WhileStmt) stmtNode()    {}
func (*ForStmt) stmtNode()      {}
func (*BreakStmt) stmtNode()    {}
func (*ContinueStmt) stmtNode() {}
func (*ExprStmt) stmtNode()     {}

// Expressions
type Expr interface {
	exprNode()
	exprSpan() Span
	exprType() *Type
	setType(*Type)
}

type baseExpr struct {
	Span Span
	Ty   *Type
}

func (b *baseExpr) exprNode()       {}
func (b *baseExpr) exprSpan() Span  { return b.Span }
func (b *baseExpr) exprType() *Type { return b.Ty }
func (b *baseExpr) setType(t *Type) { b.Ty = t }

type IntLitExpr struct {
	baseExpr
	Val    uint64
	IsByte bool
}
type BoolLitExpr struct {
	baseExpr
	Val bool
}
type StringLitExpr struct {
	baseExpr
	Bytes []byte
}
type IdentExpr struct {
	baseExpr
	Name  string
	Local *LocalVar // non-nil if local/param
}
type UnaryExpr struct {
	baseExpr
	Op      TokenKind // TokMinus, TokNot, TokStar, TokAmp, TokInout, TokSink
	Operand Expr
}
type BinaryExpr struct {
	baseExpr
	Op    TokenKind
	Left  Expr
	Right Expr
}
type CastExpr struct {
	baseExpr
	Operand Expr
	Target  *TypeRef
}
type CallArg struct {
	Mode ParamMode
	Expr Expr
}
type CallExpr struct {
	baseExpr
	Callee      Expr
	Args        []CallArg
	Fn          *FnSig    // filled if direct function call
	EnumVariant *EnumInfo // filled if enum variant constructor
	VariantIdx  int
	Builtin     string // filled if intrinsic ("make_slice", "cast")
}
type FieldExpr struct {
	baseExpr
	Obj       Expr
	Field     string
	FieldIdx  int
	IsEnumRef bool
	EnumInfo  *EnumInfo
	VariantIx int
}
type IndexExpr struct {
	baseExpr
	Obj   Expr
	Index Expr
}
type SliceExpr struct {
	baseExpr
	Obj   Expr
	Start Expr
	End   Expr
}
type RangeExpr struct {
	baseExpr
	Start Expr
	End   Expr
}
type StructLitField struct {
	Name string
	Expr Expr
}
type StructLitExpr struct {
	baseExpr
	Name   string
	Fields []StructLitField
}
type BlockExpr struct {
	baseExpr
	Stmts []Stmt
	Tail  Expr // optional expression value
}
type IfExpr struct {
	baseExpr
	Cond Expr
	Then *BlockExpr
	Else Expr // *BlockExpr or *IfExpr or nil
}
type MatchArm struct {
	PatternKind PatternKind
	EnumName    string
	VariantName string
	VariantIdx  int
	Bindings    []string
	BindLocals  []*LocalVar
	LitVal      uint64
	LitBool     bool
	Body        Expr
	Span        Span
}
type PatternKind int

const (
	PatWild PatternKind = iota
	PatInt
	PatBool
	PatVariant
)

type MatchExpr struct {
	baseExpr
	Scrutinee Expr
	Arms      []MatchArm
}
