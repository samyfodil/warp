package parser

import (
	"github.com/samyfodil/warp/internal/parser/unistring"
)

type _scope struct {
	outer        *_scope
	allowIn      bool
	allowLet     bool
	inIteration  bool
	inSwitch     bool
	inFuncParams bool
	inFunction   bool
	inAsync      bool
	allowAwait   bool
	allowYield   bool

	labels []unistring.String
}

// openScope/closeScope are stack-disciplined: scopes are reachable only via self.scope and its outer chain,
// so a popped scope is reused. self.freeScopes is a free list threaded through `outer`.
func (self *_parser) openScope() {
	s := self.freeScopes
	if s != nil {
		self.freeScopes = s.outer
		// Reset every field explicitly rather than `*s = _scope{}` — reusing s.labels[:0] keeps its
		// backing array instead of dropping it for a future append to regrow from nothing.
		s.outer = self.scope
		s.allowIn = true
		s.allowLet = false
		s.inIteration = false
		s.inSwitch = false
		s.inFuncParams = false
		s.inFunction = false
		s.inAsync = false
		s.allowAwait = false
		s.allowYield = false
		s.labels = s.labels[:0]
	} else {
		s = &_scope{outer: self.scope, allowIn: true}
	}
	self.scope = s
}

func (self *_parser) closeScope() {
	done := self.scope
	self.scope = done.outer
	done.outer = self.freeScopes
	self.freeScopes = done
}

func (self *_scope) hasLabel(name unistring.String) bool {
	for _, label := range self.labels {
		if label == name {
			return true
		}
	}
	if self.outer != nil && !self.inFunction {
		// Crossing a function boundary to look for a label is verboten
		return self.outer.hasLabel(name)
	}
	return false
}
