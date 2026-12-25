package parser

import (
	"fmt"

	"github.com/samyfodil/warp/internal/parser/file"
	"github.com/samyfodil/warp/internal/parser/token"
)

// Span is where a construct is in its source: byte offsets, End past its last character.
type Span struct{ Start, End int }

// ParseExpressionAt parses the Expression that starts at byte offset start of src as a script's,
// reading no further than the expression and the token after it, as an ESTree parser's
// parseExpressionAt does (acorn's). It returns where the expression ends, and where each call in it
// is (an ESTree CallExpression: a callee and its arguments, not a new or a tagged template), each
// after the calls in its callee and its arguments.
func ParseExpressionAt(src string, start int) (end int, calls []Span, err error) {
	defer func() {
		if r := recover(); r != nil {
			end, calls, err = 0, nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	if start < 0 || start > len(src) {
		return 0, nil, fmt.Errorf("parser: offset %d out of range", start)
	}
	p := _newParser("", src[start:], 1)
	p.calls = &calls
	p.openScope()
	defer p.closeScope()
	p.next()
	p.parseExpression()
	if err := p.errors.Err(); err != nil {
		return 0, nil, err
	}
	for i := range calls {
		calls[i].Start += start
		calls[i].End += start
	}
	return start + int(p.prevEnd) - p.base, calls, nil
}

// TokenStarts is where the tokens of src start, up to and not past limit, as an ESTree tokenizer
// (acorn's) reads a script with no parse: a slash after a name, a literal, a closing bracket or a
// postfix ++ or -- is a division, anywhere else a regular expression's start, and a template's text
// is no token. It reads no further than the first token past limit; a token it cannot read before
// that is an error.
func TokenStarts(src string, limit int) (starts []int, err error) {
	defer func() {
		if r := recover(); r != nil {
			starts, err = nil, fmt.Errorf("parser: recovered panic: %v", r)
		}
	}()
	p := _newParser("", src, 1)
	p.openScope()
	defer p.closeScope()
	var subs []bool // the open braces, each true for a template's substitution
	// template reads a template's text from its backtick or a substitution's closing brace, and
	// reports whether the template ended there (a value) or a substitution opened.
	template := func() bool {
		_, _, finished, _, msg := p.parseTemplateCharacters()
		if msg != "" {
			p.error(p.offset, "%s", msg)
		}
		if !finished {
			subs = append(subs, true)
		}
		p.next()
		return finished
	}
	divides := false // the token before is a value: a slash divides it
	p.next()
	for p.token != token.EOF && p.errors.Err() == nil {
		start := int(p.idx) - p.base
		if start > limit {
			break
		}
		starts = append(starts, start)
		switch p.token {
		case token.ILLEGAL:
			p.errorUnexpectedToken(p.token)
			continue
		case token.SLASH, token.QUOTIENT_ASSIGN:
			if !divides {
				p.parseRegExpLiteral()
				divides = true
				continue
			}
		case token.BACKTICK:
			divides = template()
			continue
		case token.LEFT_BRACE:
			subs = append(subs, false)
		case token.RIGHT_BRACE:
			if n := len(subs); n > 0 {
				sub := subs[n-1]
				subs = subs[:n-1]
				if sub {
					divides = template()
					continue
				}
			}
		}
		divides = valueToken(p.token)
		p.next()
	}
	return starts, p.errors.Err()
}

// valueToken reports whether tkn ends a value, after which acorn's tokenizer reads a slash as a
// division: a name, a literal, a closing bracket, a postfix ++ or --.
func valueToken(tkn token.Token) bool {
	switch tkn {
	case token.IDENTIFIER, token.PRIVATE_IDENTIFIER, token.BOOLEAN, token.NULL, token.THIS, token.SUPER, token.OF,
		token.NUMBER, token.STRING, token.RIGHT_PARENTHESIS, token.RIGHT_BRACKET, token.RIGHT_BRACE,
		token.INCREMENT, token.DECREMENT:
		return true
	}
	return token.IsUnreservedWord(tkn)
}

// noteCall notes, in a ParseExpressionAt, the call just parsed, whose callee began at start.
func (self *_parser) noteCall(start file.Idx) {
	if self.calls != nil {
		*self.calls = append(*self.calls, Span{int(start) - self.base, int(self.prevEnd) - self.base})
	}
}
