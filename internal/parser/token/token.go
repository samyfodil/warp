// Package token defines constants representing the lexical tokens of JavaScript (ECMA5).
package token

import (
	"strconv"
)

// Token is the set of lexical tokens in JavaScript (ECMA5).
type Token int

// String returns the string corresponding to the token.
// For operators, delimiters, and keywords the string is the actual
// token string (e.g., for the token PLUS, the String() is
// "+"). For all other tokens the string corresponds to the token
// name (e.g. for the token IDENTIFIER, the string is "IDENTIFIER").
func (tkn Token) String() string {
	if tkn == 0 {
		return "UNKNOWN"
	}
	if tkn < Token(len(token2string)) {
		return token2string[tkn]
	}
	return "token(" + strconv.Itoa(int(tkn)) + ")"
}

//lint:ignore U1000 This is not used for anything
func (tkn Token) precedence(in bool) int {

	switch tkn {
	case LOGICAL_OR:
		return 1

	case LOGICAL_AND:
		return 2

	case OR, OR_ASSIGN:
		return 3

	case EXCLUSIVE_OR:
		return 4

	case AND, AND_ASSIGN:
		return 5

	case EQUAL,
		NOT_EQUAL,
		STRICT_EQUAL,
		STRICT_NOT_EQUAL:
		return 6

	case LESS, GREATER, LESS_OR_EQUAL, GREATER_OR_EQUAL, INSTANCEOF:
		return 7

	case IN:
		if in {
			return 7
		}
		return 0

	case SHIFT_LEFT, SHIFT_RIGHT, UNSIGNED_SHIFT_RIGHT:
		fallthrough
	case SHIFT_LEFT_ASSIGN, SHIFT_RIGHT_ASSIGN, UNSIGNED_SHIFT_RIGHT_ASSIGN:
		return 8

	case PLUS, MINUS, ADD_ASSIGN, SUBTRACT_ASSIGN:
		return 9

	case MULTIPLY, SLASH, REMAINDER, MULTIPLY_ASSIGN, QUOTIENT_ASSIGN, REMAINDER_ASSIGN:
		return 11
	}
	return 0
}

type _keyword struct {
	token         Token
	futureKeyword bool
	strict        bool
}

// IsKeyword returns the keyword token if literal is a keyword, a KEYWORD token
// if the literal is a future keyword (const, let, class, super, ...), or 0 if the literal is not a keyword.
//
// If the literal is a keyword, IsKeyword returns a second value indicating if the literal
// is considered a future keyword in strict-mode only.
//
// 7.6.1.2 Future Reserved Words:
//
//	const
//	class
//	enum
//	export
//	extends
//	import
//	super
//
// 7.6.1.2 Future Reserved Words (strict):
//
//	implements
//	interface
//	let
//	package
//	private
//	protected
//	public
//	static
//
// IsKeyword is on the hot path of every identifier scanned; a string switch avoids map hashing.
// It must return exactly what a keywordTable[literal] lookup would (token_gen_test.go checks).
func IsKeyword(literal string) (Token, bool) {
	switch literal {
	case "if":
		return IF, false
	case "in":
		return IN, false
	case "do":
		return DO, false
	case "var":
		return VAR, false
	case "for":
		return FOR, false
	case "new":
		return NEW, false
	case "try":
		return TRY, false
	case "this":
		return THIS, false
	case "else":
		return ELSE, false
	case "case":
		return CASE, false
	case "void":
		return VOID, false
	case "with":
		return WITH, false
	case "async":
		return ASYNC, false
	case "while":
		return WHILE, false
	case "break":
		return BREAK, false
	case "catch":
		return CATCH, false
	case "throw":
		return THROW, false
	case "return":
		return RETURN, false
	case "typeof":
		return TYPEOF, false
	case "delete":
		return DELETE, false
	case "switch":
		return SWITCH, false
	case "default":
		return DEFAULT, false
	case "finally":
		return FINALLY, false
	case "function":
		return FUNCTION, false
	case "continue":
		return CONTINUE, false
	case "debugger":
		return DEBUGGER, false
	case "instanceof":
		return INSTANCEOF, false
	case "const":
		return CONST, false
	case "class":
		return CLASS, false
	case "enum":
		return KEYWORD, false // future keyword, not strict-only
	case "export":
		return EXPORT, false
	case "extends":
		return EXTENDS, false
	case "import":
		return IMPORT, false
	case "super":
		return SUPER, false
	case "let":
		// keywordTable's Strict:true here is DEAD in the original map lookup (only read when
		// futureKeyword is also true, which "let" isn't) — preserved bug-for-bug.
		return LET, false
	case "static":
		return STATIC, false // same as "let" above
	case "await":
		return AWAIT, false
	case "yield":
		return YIELD, false
	case "false":
		return BOOLEAN, false
	case "true":
		return BOOLEAN, false
	case "null":
		return NULL, false
	}
	return 0, false
}

func IsId(tkn Token) bool {
	return tkn >= IDENTIFIER
}

func IsUnreservedWord(tkn Token) bool {
	return tkn > ESCAPED_RESERVED_WORD
}
