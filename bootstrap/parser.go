package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type Parser struct {
	toks           []Token
	pos            int
	allowStructLit bool
}

func NewParser(toks []Token) *Parser {
	return &Parser{toks: toks, allowStructLit: true}
}

func (p *Parser) peek() Token {
	if p.pos >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[p.pos]
}
func (p *Parser) peekAt(off int) Token {
	i := p.pos + off
	if i >= len(p.toks) {
		return p.toks[len(p.toks)-1]
	}
	return p.toks[i]
}
func (p *Parser) advance() Token {
	t := p.peek()
	if p.pos < len(p.toks)-1 {
		p.pos++
	}
	return t
}
func (p *Parser) check(k TokenKind) bool { return p.peek().Kind == k }
func (p *Parser) match(k TokenKind) bool {
	if p.check(k) {
		p.advance()
		return true
	}
	return false
}
func (p *Parser) expect(k TokenKind, what string) (Token, error) {
	t := p.peek()
	if t.Kind != k {
		return t, fmt.Errorf("%s: expected %s, got %q", t.Span, what, t.Lexeme)
	}
	p.advance()
	return t, nil
}

func LoadProgram(entryPath string) (*Program, error) {
	return LoadProgramTarget(entryPath, false)
}

func LoadProgramTarget(entryPath string, targetLinux bool) (*Program, error) {
	prog := &Program{}
	visited := make(map[string]bool)
	entryAbs, err := filepath.Abs(entryPath)
	if err != nil {
		return nil, err
	}
	entryDir := filepath.Dir(entryAbs)
	var loadFile func(path string) error
	loadFile = func(path string) error {
		abs, err := filepath.Abs(path)
		if err != nil {
			return err
		}
		if visited[abs] {
			return nil
		}
		visited[abs] = true
		data, err := os.ReadFile(abs)
		if err != nil {
			return err
		}
		toks, err := NewLexer(path, string(data)).Tokenize()
		if err != nil {
			return err
		}
		fileProg, err := NewParser(toks).ParseProgram()
		if err != nil {
			return err
		}
		dir := filepath.Dir(abs)
		for _, imp := range fileProg.Imports {
			mod := imp
			if targetLinux && mod == "support.core" {
				mod = "support.core_linux"
			}
			rel := strings.ReplaceAll(mod, ".", string(filepath.Separator)) + ".pill"
			impPath := filepath.Join(dir, rel)
			if _, statErr := os.Stat(impPath); statErr != nil {
				alt := filepath.Join(entryDir, rel)
				if _, altErr := os.Stat(alt); altErr == nil {
					impPath = alt
				}
			}
			if err := loadFile(impPath); err != nil {
				return fmt.Errorf("import %s: %w", imp, err)
			}
		}
		prog.Structs = append(prog.Structs, fileProg.Structs...)
		prog.Enums = append(prog.Enums, fileProg.Enums...)
		prog.Funcs = append(prog.Funcs, fileProg.Funcs...)
		return nil
	}
	if err := loadFile(entryPath); err != nil {
		return nil, err
	}
	return prog, nil
}

func (p *Parser) ParseProgram() (*Program, error) {
	prog := &Program{}
	for !p.check(TokEOF) {
		if p.match(TokSemi) {
			continue
		}
		if p.match(TokImport) {
			var parts []string
			id, err := p.expect(TokIdent, "module name")
			if err != nil {
				return nil, err
			}
			parts = append(parts, id.Lexeme)
			for p.match(TokDot) {
				id, err = p.expect(TokIdent, "module segment")
				if err != nil {
					return nil, err
				}
				parts = append(parts, id.Lexeme)
			}
			if p.match(TokAs) {
				if _, err := p.expect(TokIdent, "import alias"); err != nil {
					return nil, err
				}
			} else if p.match(TokLBrace) {
				for !p.check(TokRBrace) && !p.check(TokEOF) {
					p.advance()
				}
				if _, err := p.expect(TokRBrace, "'}'"); err != nil {
					return nil, err
				}
			}
			p.match(TokSemi)
			prog.Imports = append(prog.Imports, strings.Join(parts, "."))
			continue
		}
		isPub := p.match(TokPub)
		switch p.peek().Kind {
		case TokExtern:
			fn, err := p.parseFn(isPub, true)
			if err != nil {
				return nil, err
			}
			prog.Funcs = append(prog.Funcs, fn)
		case TokFn:
			fn, err := p.parseFn(isPub, false)
			if err != nil {
				return nil, err
			}
			prog.Funcs = append(prog.Funcs, fn)
		case TokStruct:
			sd, err := p.parseStruct(isPub)
			if err != nil {
				return nil, err
			}
			prog.Structs = append(prog.Structs, sd)
		case TokEnum:
			ed, err := p.parseEnum(isPub)
			if err != nil {
				return nil, err
			}
			prog.Enums = append(prog.Enums, ed)
		default:
			t := p.peek()
			return nil, fmt.Errorf("%s: unexpected top-level token %q", t.Span, t.Lexeme)
		}
	}
	return prog, nil
}

func (p *Parser) parseFn(isPub, isExtern bool) (*FnDecl, error) {
	sp := p.peek().Span
	if isExtern {
		p.advance() // extern
		// Optional "C" ABI string
		if p.check(TokString) {
			p.advance()
		}
	}
	if _, err := p.expect(TokFn, "'fn'"); err != nil {
		return nil, err
	}
	nameTok, err := p.expect(TokIdent, "function name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLParen, "'('"); err != nil {
		return nil, err
	}
	var params []Param
	if !p.check(TokRParen) {
		for {
			pname, err := p.expect(TokIdent, "parameter name")
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(TokColon, "':'"); err != nil {
				return nil, err
			}
			mode := ModeLet
			switch p.peek().Kind {
			case TokLet:
				p.advance()
				mode = ModeLet
			case TokInout:
				p.advance()
				mode = ModeInout
			case TokSink:
				p.advance()
				mode = ModeSink
			}
			ty, err := p.parseType()
			if err != nil {
				return nil, err
			}
			params = append(params, Param{Name: pname.Lexeme, Mode: mode, Type: ty, Span: pname.Span})
			if !p.match(TokComma) || p.check(TokRParen) {
				break
			}
		}
	}
	if _, err := p.expect(TokRParen, "')'"); err != nil {
		return nil, err
	}
	var ret *TypeRef
	if p.match(TokArrow) {
		ret, err = p.parseType()
		if err != nil {
			return nil, err
		}
	}
	if isExtern {
		p.match(TokSemi)
		return &FnDecl{Name: nameTok.Lexeme, Pub: isPub, Extern: true, Params: params, RetType: ret, Span: sp}, nil
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &FnDecl{Name: nameTok.Lexeme, Pub: isPub, Params: params, RetType: ret, Body: body, Span: sp}, nil
}

func (p *Parser) parseStruct(isPub bool) (*StructDecl, error) {
	sp := p.advance().Span // struct
	nameTok, err := p.expect(TokIdent, "struct name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLBrace, "'{'"); err != nil {
		return nil, err
	}
	var fields []FieldDecl
	for !p.check(TokRBrace) && !p.check(TokEOF) {
		if !p.match(TokPriv) {
			p.match(TokPub)
		}
		fname, err := p.expect(TokIdent, "field name")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokColon, "':'"); err != nil {
			return nil, err
		}
		ty, err := p.parseType()
		if err != nil {
			return nil, err
		}
		fields = append(fields, FieldDecl{Name: fname.Lexeme, Type: ty, Span: fname.Span})
		if !p.match(TokComma) && !p.match(TokSemi) {
			break
		}
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return &StructDecl{Name: nameTok.Lexeme, Pub: isPub, Fields: fields, Span: sp}, nil
}

func (p *Parser) parseEnum(isPub bool) (*EnumDecl, error) {
	sp := p.advance().Span // enum
	nameTok, err := p.expect(TokIdent, "enum name")
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLBrace, "'{'"); err != nil {
		return nil, err
	}
	var variants []VariantDecl
	for !p.check(TokRBrace) && !p.check(TokEOF) {
		vname, err := p.expect(TokIdent, "variant name")
		if err != nil {
			return nil, err
		}
		var fields []*TypeRef
		if p.match(TokLParen) {
			if !p.check(TokRParen) {
				for {
					// Support optional field labels in enum variants: `InvalidByte(pos: usize, byte: u8)`
					if p.check(TokIdent) && p.peekAt(1).Kind == TokColon {
						p.advance()
						p.advance()
					}
					ty, err := p.parseType()
					if err != nil {
						return nil, err
					}
					fields = append(fields, ty)
					if !p.match(TokComma) || p.check(TokRParen) {
						break
					}
				}
			}
			if _, err := p.expect(TokRParen, "')'"); err != nil {
				return nil, err
			}
		}
		variants = append(variants, VariantDecl{Name: vname.Lexeme, Fields: fields, Span: vname.Span})
		if !p.match(TokComma) && !p.match(TokSemi) {
			break
		}
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return &EnumDecl{Name: nameTok.Lexeme, Pub: isPub, Variants: variants, Span: sp}, nil
}

func (p *Parser) parseType() (*TypeRef, error) {
	t := p.peek()
	switch t.Kind {
	case TokIdent:
		p.advance()
		return &TypeRef{Kind: TypeRefNamed, Name: t.Lexeme, Span: t.Span}, nil
	case TokLBracket:
		p.advance()
		elem, err := p.parseType()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokRBracket, "']'"); err != nil {
			return nil, err
		}
		return &TypeRef{Kind: TypeRefSlice, Elem: elem, Span: t.Span}, nil
	case TokStar:
		p.advance()
		mut := p.match(TokMut)
		elem, err := p.parseType()
		if err != nil {
			return nil, err
		}
		return &TypeRef{Kind: TypeRefPtr, Elem: elem, Mutable: mut, Span: t.Span}, nil
	default:
		return nil, fmt.Errorf("%s: expected type, got %q", t.Span, t.Lexeme)
	}
}

func (p *Parser) parseBlock() (*BlockExpr, error) {
	sp := p.peek().Span
	if _, err := p.expect(TokLBrace, "'{'"); err != nil {
		return nil, err
	}
	blk := &BlockExpr{baseExpr: baseExpr{Span: sp}}
	for !p.check(TokRBrace) && !p.check(TokEOF) {
		if p.match(TokSemi) {
			continue
		}
		st, err := p.parseStmt()
		if err != nil {
			return nil, err
		}
		hasSemi := p.match(TokSemi)
		// If last item before '}' is an expression without trailing ';', it is the block's tail value.
		if es, ok := st.(*ExprStmt); ok && !hasSemi && p.check(TokRBrace) {
			blk.Tail = es.Expr
		} else {
			blk.Stmts = append(blk.Stmts, st)
		}
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return blk, nil
}

func (p *Parser) parseStmt() (Stmt, error) {
	t := p.peek()
	switch t.Kind {
	case TokLet, TokVar:
		mut := t.Kind == TokVar
		p.advance()
		name, err := p.expect(TokIdent, "variable name")
		if err != nil {
			return nil, err
		}
		var ty *TypeRef
		if p.match(TokColon) {
			ty, err = p.parseType()
			if err != nil {
				return nil, err
			}
		}
		if _, err := p.expect(TokEq, "'='"); err != nil {
			return nil, err
		}
		initExpr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &VarStmt{Name: name.Lexeme, Mutable: mut, Type: ty, Init: initExpr, Span: t.Span}, nil
	case TokReturn:
		p.advance()
		if p.check(TokRBrace) || p.check(TokSemi) || p.check(TokEOF) {
			return &ReturnStmt{Span: t.Span}, nil
		}
		// Check if the next token starts a new statement on another line? Keep simple: parse expr if not closing.
		if p.peek().Span.Line > t.Span.Line && isStmtStarter(p.peek().Kind) {
			return &ReturnStmt{Span: t.Span}, nil
		}
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &ReturnStmt{Value: val, Span: t.Span}, nil
	case TokBreak:
		p.advance()
		return &BreakStmt{Span: t.Span}, nil
	case TokContinue:
		p.advance()
		return &ContinueStmt{Span: t.Span}, nil
	case TokWhile:
		p.advance()
		prev := p.allowStructLit
		p.allowStructLit = false
		cond, err := p.parseExpr()
		p.allowStructLit = prev
		if err != nil {
			return nil, err
		}
		body, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		return &WhileStmt{Cond: cond, Body: body, Span: t.Span}, nil
	case TokFor:
		p.advance()
		vname, err := p.expect(TokIdent, "loop variable")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokIn, "'in'"); err != nil {
			return nil, err
		}
		prev := p.allowStructLit
		p.allowStructLit = false
		iter, err := p.parseExpr()
		p.allowStructLit = prev
		if err != nil {
			return nil, err
		}
		body, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		return &ForStmt{VarName: vname.Lexeme, Iter: iter, Body: body, Span: t.Span}, nil
	}

	expr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	switch p.peek().Kind {
	case TokEq, TokPlusEq, TokMinusEq, TokStarEq, TokSlashEq:
		op := p.advance().Kind
		rhs, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		return &AssignStmt{Target: expr, Op: op, Value: rhs, Span: expr.exprSpan()}, nil
	}
	return &ExprStmt{Expr: expr, Span: expr.exprSpan()}, nil
}

func isStmtStarter(k TokenKind) bool {
	switch k {
	case TokLet, TokVar, TokReturn, TokBreak, TokContinue, TokWhile, TokFor, TokUnsafe:
		return true
	}
	return false
}

func (p *Parser) parseExpr() (Expr, error) {
	return p.parseRange()
}

func (p *Parser) parseRange() (Expr, error) {
	left, err := p.parseBinary(1)
	if err != nil {
		return nil, err
	}
	if p.match(TokDotDot) {
		right, err := p.parseBinary(1)
		if err != nil {
			return nil, err
		}
		return &RangeExpr{baseExpr: baseExpr{Span: left.exprSpan()}, Start: left, End: right}, nil
	}
	return left, nil
}

func binaryPrec(k TokenKind) int {
	switch k {
	case TokOr:
		return 1
	case TokAnd:
		return 2
	case TokPipe:
		return 3
	case TokCaret:
		return 4
	case TokAmp:
		return 5
	case TokEqEq, TokNotEq:
		return 6
	case TokLt, TokLtEq, TokGt, TokGtEq:
		return 7
	case TokShl, TokShr:
		return 8
	case TokPlus, TokMinus:
		return 9
	case TokStar, TokSlash, TokPercent:
		return 10
	}
	return 0
}

func (p *Parser) parseBinary(minPrec int) (Expr, error) {
	left, err := p.parseCast()
	if err != nil {
		return nil, err
	}
	for {
		op := p.peek().Kind
		prec := binaryPrec(op)
		if prec == 0 || prec < minPrec {
			break
		}
		// Prevent newline-separated unary `-` / `*` / `&` on next line from turning into binary op
		if (op == TokMinus || op == TokStar || op == TokAmp) && p.peek().Span.Line > left.exprSpan().Line {
			// Still allow if clearly on same expression continuation — for Pill-0 keep normal precedence
			// unless followed by `=` etc.; leave standard behavior so multiline exprs work.
		}
		p.advance()
		right, err := p.parseBinary(prec + 1)
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{baseExpr: baseExpr{Span: left.exprSpan()}, Op: op, Left: left, Right: right}
	}
	return left, nil
}

func (p *Parser) parseCast() (Expr, error) {
	e, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.match(TokAs) {
		ty, err := p.parseType()
		if err != nil {
			return nil, err
		}
		e = &CastExpr{baseExpr: baseExpr{Span: e.exprSpan()}, Operand: e, Target: ty}
	}
	return e, nil
}

func (p *Parser) parseUnary() (Expr, error) {
	t := p.peek()
	switch t.Kind {
	case TokMinus, TokNot, TokStar, TokAmp, TokInout, TokSink:
		p.advance()
		op, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{baseExpr: baseExpr{Span: t.Span}, Op: t.Kind, Operand: op}, nil
	}
	return p.parsePostfix()
}

func (p *Parser) parsePostfix() (Expr, error) {
	e, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		switch p.peek().Kind {
		case TokLParen:
			// Avoid treating `foo\n(bar)`? Standard: call suffix attaches immediately.
			if p.peek().Span.Line > e.exprSpan().Line && p.peekAt(-1).Span.Line < p.peek().Span.Line {
				return e, nil
			}
			p.advance()
			var args []CallArg
			if !p.check(TokRParen) {
				for {
					mode := ModeLet
					if p.match(TokInout) {
						mode = ModeInout
					} else if p.match(TokSink) {
						mode = ModeSink
					}
					arg, err := p.parseExpr()
					if err != nil {
						return nil, err
					}
					args = append(args, CallArg{Mode: mode, Expr: arg})
					if !p.match(TokComma) || p.check(TokRParen) {
						break
					}
				}
			}
			if _, err := p.expect(TokRParen, "')'"); err != nil {
				return nil, err
			}
			e = &CallExpr{baseExpr: baseExpr{Span: e.exprSpan()}, Callee: e, Args: args}
		case TokLBracket:
			p.advance()
			idx, err := p.parseBinary(1)
			if err != nil {
				return nil, err
			}
			if p.match(TokDotDot) {
				end, err := p.parseBinary(1)
				if err != nil {
					return nil, err
				}
				if _, err := p.expect(TokRBracket, "']'"); err != nil {
					return nil, err
				}
				e = &SliceExpr{baseExpr: baseExpr{Span: e.exprSpan()}, Obj: e, Start: idx, End: end}
			} else {
				if _, err := p.expect(TokRBracket, "']'"); err != nil {
					return nil, err
				}
				e = &IndexExpr{baseExpr: baseExpr{Span: e.exprSpan()}, Obj: e, Index: idx}
			}
		case TokDot:
			p.advance()
			f, err := p.expect(TokIdent, "field name")
			if err != nil {
				return nil, err
			}
			e = &FieldExpr{baseExpr: baseExpr{Span: e.exprSpan()}, Obj: e, Field: f.Lexeme}
		default:
			return e, nil
		}
	}
}

func (p *Parser) parsePrimary() (Expr, error) {
	t := p.peek()
	switch t.Kind {
	case TokIf:
		return p.parseIf()
	case TokMatch:
		return p.parseMatch()
	case TokLBrace:
		return p.parseBlock()
	case TokUnsafe:
		p.advance()
		return p.parseBlock()
	case TokInt:
		p.advance()
		return &IntLitExpr{baseExpr: baseExpr{Span: t.Span}, Val: t.IntVal}, nil
	case TokByte:
		p.advance()
		return &IntLitExpr{baseExpr: baseExpr{Span: t.Span}, Val: t.IntVal, IsByte: true}, nil
	case TokString:
		p.advance()
		return &StringLitExpr{baseExpr: baseExpr{Span: t.Span}, Bytes: t.Bytes}, nil
	case TokTrue:
		p.advance()
		return &BoolLitExpr{baseExpr: baseExpr{Span: t.Span}, Val: true}, nil
	case TokFalse:
		p.advance()
		return &BoolLitExpr{baseExpr: baseExpr{Span: t.Span}, Val: false}, nil
	case TokLParen:
		p.advance()
		prev := p.allowStructLit
		p.allowStructLit = true
		e, err := p.parseExpr()
		p.allowStructLit = prev
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokRParen, "')'"); err != nil {
			return nil, err
		}
		return e, nil
	case TokIdent:
		p.advance()
		if p.allowStructLit && p.check(TokLBrace) {
			return p.parseStructLit(t)
		}
		return &IdentExpr{baseExpr: baseExpr{Span: t.Span}, Name: t.Lexeme}, nil
	default:
		return nil, fmt.Errorf("%s: unexpected token %q in expression", t.Span, t.Lexeme)
	}
}

func (p *Parser) parseStructLit(nameTok Token) (Expr, error) {
	p.advance() // '{'
	var fields []StructLitField
	for !p.check(TokRBrace) && !p.check(TokEOF) {
		fname, err := p.expect(TokIdent, "field name")
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(TokColon, "':'"); err != nil {
			return nil, err
		}
		val, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		fields = append(fields, StructLitField{Name: fname.Lexeme, Expr: val})
		if !p.match(TokComma) || p.check(TokRBrace) {
			break
		}
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return &StructLitExpr{baseExpr: baseExpr{Span: nameTok.Span}, Name: nameTok.Lexeme, Fields: fields}, nil
}

func (p *Parser) parseIf() (Expr, error) {
	sp := p.advance().Span // if
	prev := p.allowStructLit
	p.allowStructLit = false
	cond, err := p.parseExpr()
	p.allowStructLit = prev
	if err != nil {
		return nil, err
	}
	thenBlk, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	var elseExpr Expr
	if p.match(TokElse) {
		if p.check(TokIf) {
			elseExpr, err = p.parseIf()
		} else {
			elseExpr, err = p.parseBlock()
		}
		if err != nil {
			return nil, err
		}
	}
	return &IfExpr{baseExpr: baseExpr{Span: sp}, Cond: cond, Then: thenBlk, Else: elseExpr}, nil
}

func (p *Parser) parseMatch() (Expr, error) {
	sp := p.advance().Span // match
	prev := p.allowStructLit
	p.allowStructLit = false
	scrut, err := p.parseExpr()
	p.allowStructLit = prev
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(TokLBrace, "'{'"); err != nil {
		return nil, err
	}
	var arms []MatchArm
	for !p.check(TokRBrace) && !p.check(TokEOF) {
		arm := MatchArm{Span: p.peek().Span}
		switch p.peek().Kind {
		case TokInt, TokByte:
			arm.PatternKind = PatInt
			arm.LitVal = p.advance().IntVal
		case TokTrue:
			p.advance()
			arm.PatternKind = PatBool
			arm.LitBool = true
		case TokFalse:
			p.advance()
			arm.PatternKind = PatBool
			arm.LitBool = false
		case TokIdent:
			id := p.advance()
			if id.Lexeme == "_" {
				arm.PatternKind = PatWild
			} else {
				arm.PatternKind = PatVariant
				if p.match(TokDot) {
					arm.EnumName = id.Lexeme
					v, err := p.expect(TokIdent, "variant name")
					if err != nil {
						return nil, err
					}
					arm.VariantName = v.Lexeme
				} else {
					arm.VariantName = id.Lexeme
				}
				if p.match(TokLParen) {
					if !p.check(TokRParen) {
						for {
							b, err := p.expect(TokIdent, "binding name")
							if err != nil {
								return nil, err
							}
							arm.Bindings = append(arm.Bindings, b.Lexeme)
							if !p.match(TokComma) || p.check(TokRParen) {
								break
							}
						}
					}
					if _, err := p.expect(TokRParen, "')'"); err != nil {
						return nil, err
					}
				}
			}
		default:
			t := p.peek()
			return nil, fmt.Errorf("%s: invalid match pattern %q", t.Span, t.Lexeme)
		}
		if _, err := p.expect(TokFatArrow, "'=>'"); err != nil {
			return nil, err
		}
		var body Expr
		if p.check(TokLBrace) {
			body, err = p.parseBlock()
		} else {
			body, err = p.parseExpr()
		}
		if err != nil {
			return nil, err
		}
		arm.Body = body
		arms = append(arms, arm)
		p.match(TokComma)
	}
	if _, err := p.expect(TokRBrace, "'}'"); err != nil {
		return nil, err
	}
	return &MatchExpr{baseExpr: baseExpr{Span: sp}, Scrutinee: scrut, Arms: arms}, nil
}
