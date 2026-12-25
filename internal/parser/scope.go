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
	// loopLabels[i] is whether labels[i] labels an iteration statement, which continue may name.
	loopLabels []bool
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
		s.loopLabels = s.loopLabels[:0]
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

// label is whether name labels a statement continue or break can reach, and whether that statement
// is an iteration statement.
func (self *_scope) label(name unistring.String) (found, loop bool) {
	for i, label := range self.labels {
		if label == name {
			return true, self.loopLabels[i]
		}
	}
	if self.outer != nil && !self.inFunction {
		return self.outer.label(name)
	}
	return false, false
}
