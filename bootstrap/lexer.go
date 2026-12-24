package main

import (
	"fmt"
	"strconv"
	"strings"
)

type Lexer struct {
	file string
	src  string
	pos  int
	line int
	col  int
}

func NewLexer(file, src string) *Lexer {
	return &Lexer{file: file, src: src, line: 1, col: 1}
}

func (l *Lexer) eof() bool { return l.pos >= len(l.src) }
func (l *Lexer) peek() byte {
	if l.eof() {
		return 0
	}
	return l.src[l.pos]
}
func (l *Lexer) peekNext() byte {
	if l.pos+1 >= len(l.src) {
		return 0
	}
	return l.src[l.pos+1]
}
func (l *Lexer) advance() byte {
	ch := l.src[l.pos]
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}
func (l *Lexer) span() Span { return Span{File: l.file, Line: l.line, Col: l.col} }

func (l *Lexer) skipWhitespaceAndComments() {
	for !l.eof() {
		ch := l.peek()
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			l.advance()
			continue
		}
		if ch == '/' && l.peekNext() == '/' {
			for !l.eof() && l.peek() != '\n' {
				l.advance()
			}
			continue
		}
		if ch == '/' && l.peekNext() == '*' {
			l.advance()
			l.advance()
			depth := 1
			for !l.eof() && depth > 0 {
				if l.peek() == '/' && l.peekNext() == '*' {
					l.advance()
					l.advance()
					depth++
				} else if l.peek() == '*' && l.peekNext() == '/' {
					l.advance()
					l.advance()
					depth--
				} else {
					l.advance()
				}
			}
			continue
		}
		break
	}
}

func (l *Lexer) readEscape() (byte, error) {
	if l.eof() {
		return 0, fmt.Errorf("%s: unterminated escape sequence", l.span())
	}
	ch := l.advance()
	switch ch {
	case 'n':
		return '\n', nil
	case 'r':
		return '\r', nil
	case 't':
		return '\t', nil
	case '0':
		return 0, nil
	case '\\':
		return '\\', nil
	case '\'':
		return '\'', nil
	case '"':
		return '"', nil
	case 'x':
		if l.pos+2 > len(l.src) {
			return 0, fmt.Errorf("%s: short hex escape", l.span())
		}
		hi, lo := l.advance(), l.advance()
		v, err := strconv.ParseUint(string([]byte{hi, lo}), 16, 8)
		if err != nil {
			return 0, fmt.Errorf("%s: invalid hex escape", l.span())
		}
		return byte(v), nil
	default:
		return 0, fmt.Errorf("%s: unknown escape \\%c", l.span(), ch)
	}
}

func (l *Lexer) Tokenize() ([]Token, error) {
	var toks []Token
	for {
		l.skipWhitespaceAndComments()
		sp := l.span()
		if l.eof() {
			toks = append(toks, Token{Kind: TokEOF, Span: sp})
			return toks, nil
		}

		ch := l.peek()

		// Byte literal: b'a'
		if ch == 'b' && l.peekNext() == '\'' {
			l.advance() // 'b'
			l.advance() // '\''
			var b byte
			if l.peek() == '\\' {
				l.advance()
				var err error
				b, err = l.readEscape()
				if err != nil {
					return nil, err
				}
			} else {
				if l.eof() {
					return nil, fmt.Errorf("%s: unterminated byte literal", sp)
				}
				b = l.advance()
			}
			if l.peek() != '\'' {
				return nil, fmt.Errorf("%s: expected closing quote in byte literal", sp)
			}
			l.advance()
			toks = append(toks, Token{Kind: TokByte, IntVal: uint64(b), Lexeme: string([]byte{b}), Span: sp})
			continue
		}

		// Identifier / keyword
		if isIdentStart(ch) {
			start := l.pos
			for !l.eof() && isIdentPart(l.peek()) {
				l.advance()
			}
			lex := l.src[start:l.pos]
			kind, ok := keywords[lex]
			if !ok {
				kind = TokIdent
			}
			toks = append(toks, Token{Kind: kind, Lexeme: lex, Span: sp})
			continue
		}

		// Integer literal
		if ch >= '0' && ch <= '9' {
			start := l.pos
			base := 10
			if ch == '0' && (l.peekNext() == 'x' || l.peekNext() == 'X') {
				l.advance()
				l.advance()
				base = 16
			} else if ch == '0' && (l.peekNext() == 'b' || l.peekNext() == 'B') {
				l.advance()
				l.advance()
				base = 2
			}
			digStart := l.pos
			for !l.eof() && (isDigitForBase(l.peek(), base) || l.peek() == '_') {
				l.advance()
			}
			raw := strings.ReplaceAll(l.src[digStart:l.pos], "_", "")
			val, err := strconv.ParseUint(raw, base, 64)
			if err != nil {
				return nil, fmt.Errorf("%s: invalid integer literal %q: %v", sp, l.src[start:l.pos], err)
			}
			toks = append(toks, Token{Kind: TokInt, IntVal: val, Lexeme: l.src[start:l.pos], Span: sp})
			continue
		}

		// String literal
		if ch == '"' {
			l.advance()
			var buf []byte
			for !l.eof() && l.peek() != '"' {
				if l.peek() == '\\' {
					l.advance()
					b, err := l.readEscape()
					if err != nil {
						return nil, err
					}
					buf = append(buf, b)
				} else {
					buf = append(buf, l.advance())
				}
			}
			if l.eof() {
				return nil, fmt.Errorf("%s: unterminated string literal", sp)
			}
			l.advance()
			toks = append(toks, Token{Kind: TokString, Bytes: buf, Lexeme: string(buf), Span: sp})
			continue
		}

		// Punctuation & operators
		l.advance()
		two := string([]byte{ch, l.peek()})
		switch two {
		case "..":
			l.advance()
			toks = append(toks, Token{Kind: TokDotDot, Lexeme: "..", Span: sp})
			continue
		case "->":
			l.advance()
			toks = append(toks, Token{Kind: TokArrow, Lexeme: "->", Span: sp})
			continue
		case "=>":
			l.advance()
			toks = append(toks, Token{Kind: TokFatArrow, Lexeme: "=>", Span: sp})
			continue
		case "==":
			l.advance()
			toks = append(toks, Token{Kind: TokEqEq, Lexeme: "==", Span: sp})
			continue
		case "!=":
			l.advance()
			toks = append(toks, Token{Kind: TokNotEq, Lexeme: "!=", Span: sp})
			continue
		case "<=":
			l.advance()
			toks = append(toks, Token{Kind: TokLtEq, Lexeme: "<=", Span: sp})
			continue
		case ">=":
			l.advance()
			toks = append(toks, Token{Kind: TokGtEq, Lexeme: ">=", Span: sp})
			continue
		case "<<":
			l.advance()
			toks = append(toks, Token{Kind: TokShl, Lexeme: "<<", Span: sp})
			continue
		case ">>":
			l.advance()
			toks = append(toks, Token{Kind: TokShr, Lexeme: ">>", Span: sp})
			continue
		case "+=":
			l.advance()
			toks = append(toks, Token{Kind: TokPlusEq, Lexeme: "+=", Span: sp})
			continue
		case "-=":
			l.advance()
			toks = append(toks, Token{Kind: TokMinusEq, Lexeme: "-=", Span: sp})
			continue
		case "*=":
			l.advance()
			toks = append(toks, Token{Kind: TokStarEq, Lexeme: "*=", Span: sp})
			continue
		case "/=":
			l.advance()
			toks = append(toks, Token{Kind: TokSlashEq, Lexeme: "/=", Span: sp})
			continue
		}

		var kind TokenKind
		switch ch {
		case '(':
			kind = TokLParen
		case ')':
			kind = TokRParen
		case '{':
			kind = TokLBrace
		case '}':
			kind = TokRBrace
		case '[':
			kind = TokLBracket
		case ']':
			kind = TokRBracket
		case ',':
			kind = TokComma
		case ':':
			kind = TokColon
		case ';':
			kind = TokSemi
		case '.':
			kind = TokDot
		case '=':
			kind = TokEq
		case '<':
			kind = TokLt
		case '>':
			kind = TokGt
		case '+':
			kind = TokPlus
		case '-':
			kind = TokMinus
		case '*':
			kind = TokStar
		case '/':
			kind = TokSlash
		case '%':
			kind = TokPercent
		case '&':
			kind = TokAmp
		case '|':
			kind = TokPipe
		case '^':
			kind = TokCaret
		default:
			return nil, fmt.Errorf("%s: unexpected character %q", sp, ch)
		}
		toks = append(toks, Token{Kind: kind, Lexeme: string(ch), Span: sp})
	}
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_'
}
func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}
func isDigitForBase(c byte, base int) bool {
	switch base {
	case 2:
		return c == '0' || c == '1'
	case 10:
		return c >= '0' && c <= '9'
	case 16:
		return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
	}
	return false
}
