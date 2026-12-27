package main

import "fmt"

type Span struct {
	File string
	Line int
	Col  int
}

func (s Span) String() string {
	if s.File != "" {
		return fmt.Sprintf("%s:%d:%d", s.File, s.Line, s.Col)
	}
	return fmt.Sprintf("%d:%d", s.Line, s.Col)
}

type TokenKind int

const (
	TokEOF TokenKind = iota
	TokIdent
	TokInt
	TokByte
	TokString

	// Keywords
	TokFn
	TokExtern
	TokStruct
	TokEnum
	TokLet
	TokVar
	TokInout
	TokSink
	TokIf
	TokElse
	TokWhile
	TokFor
	TokIn
	TokMatch
	TokReturn
	TokBreak
	TokContinue
	TokImport
	TokPub
	TokTrue
	TokFalse
	TokAs
	TokAnd
	TokOr
	TokNot
	TokMut
	TokUnsafe
	TokPriv

	// Delimiters
	TokLParen
	TokRParen
	TokLBrace
	TokRBrace
	TokLBracket
	TokRBracket
	TokComma
	TokColon
	TokSemi
	TokDot
	TokDotDot
	TokArrow
	TokFatArrow

	// Operators
	TokEq
	TokEqEq
	TokNotEq
	TokLt
	TokLtEq
	TokGt
	TokGtEq
	TokPlus
	TokMinus
	TokStar
	TokSlash
	TokPercent
	TokAmp
	TokPipe
	TokCaret
	TokShl
	TokShr
	TokPlusEq
	TokMinusEq
	TokStarEq
	TokSlashEq
)

var keywords = map[string]TokenKind{
	"fn":       TokFn,
	"extern":   TokExtern,
	"struct":   TokStruct,
	"enum":     TokEnum,
	"let":      TokLet,
	"var":      TokVar,
	"inout":    TokInout,
	"sink":     TokSink,
	"if":       TokIf,
	"else":     TokElse,
	"while":    TokWhile,
	"for":      TokFor,
	"in":       TokIn,
	"match":    TokMatch,
	"return":   TokReturn,
	"break":    TokBreak,
	"continue": TokContinue,
	"import":   TokImport,
	"pub":      TokPub,
	"true":     TokTrue,
	"false":    TokFalse,
	"as":       TokAs,
	"and":      TokAnd,
	"or":       TokOr,
	"not":      TokNot,
	"mut":      TokMut,
	"unsafe":   TokUnsafe,
	"priv":     TokPriv,
}

type Token struct {
	Kind   TokenKind
	Lexeme string
	IntVal uint64
	Bytes  []byte
	Span   Span
}

func (t Token) String() string {
	return fmt.Sprintf("%s@%s", t.Lexeme, t.Span)
}
