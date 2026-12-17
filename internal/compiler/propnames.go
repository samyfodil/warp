package compiler

import (
	"cmp"
	"slices"

	"github.com/samyfodil/warp/internal/ast"
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// propNameOperands is how many of a wide program's static property names get an operand, the most
// used first. The rest of an operand's reach is left to the constants only an operand can name:
// binding and private names, template segments, regular expressions and messages.
const propNameOperands = maxOperand - 16384

// internPropNames gives operands to a wide program's most used static property names, as many as
// nameOperands allows. Accesses to the others load the name into a register and go through the
// instruction a computed key uses (keyedName).
func (c *compiler) internPropNames(p *ast.Program) {
	pc := propNameCounter{counts: map[string]int{}}
	p.WalkChildren(&pc)
	names := make([]string, 0, len(pc.counts))
	for name := range pc.counts {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		if d := cmp.Compare(pc.counts[b], pc.counts[a]); d != 0 {
			return d
		}
		return cmp.Compare(a, b)
	})
	for _, name := range names[:min(len(names), c.nameOperands)] {
		c.propNameConst(name)
	}
}

// keyedName reports whether an access to static property key name loads the name into a register:
// in a wide program, one internPropNames gave no operand.
func (c *compiler) keyedName(name string) bool {
	if !c.wide {
		return false
	}
	_, ok := c.consts[value.StringConst(c.stringIndex(name))]
	return !ok
}

// namedKey loads name into a new temporary, the key of an access keyedName sends through a register.
func (fc *funcCompiler) namedKey(name string) uint16 {
	rk := fc.pushTemp()
	fc.loadName(rk, name)
	return rk
}

// getNamed emits R[dst] = R[obj].name.
func (fc *funcCompiler) getNamed(dst, obj uint16, name string) {
	if !fc.c.keyedName(name) {
		fc.e.Emit(bytecode.OpGetProp, dst, obj, fc.c.propNameConst(name))
		return
	}
	rk := fc.namedKey(name)
	fc.e.Emit(bytecode.OpGetIndex, dst, obj, rk)
	fc.popTo(rk)
}

// setNamed emits R[obj].name = R[val].
func (fc *funcCompiler) setNamed(obj uint16, name string, val uint16) {
	if !fc.c.keyedName(name) {
		fc.e.Emit(bytecode.OpSetProp, obj, fc.c.propNameConst(name), val)
		return
	}
	rk := fc.namedKey(name)
	fc.e.Emit(bytecode.OpSetIndex, obj, rk, val)
	fc.popTo(rk)
}

// defineNamed emits the data property definition R[obj].name = R[val] {w,e,c}.
func (fc *funcCompiler) defineNamed(obj uint16, name string, val uint16) {
	if !fc.c.keyedName(name) {
		fc.e.Emit(bytecode.OpDefineProp, obj, fc.c.propNameConst(name), val)
		return
	}
	rk := fc.namedKey(name)
	fc.e.Emit(bytecode.OpDefineIndex, obj, rk, val)
	fc.popTo(rk)
}

// deleteNamed emits R[dst] = delete R[obj].name.
func (fc *funcCompiler) deleteNamed(dst, obj uint16, name string) {
	if !fc.c.keyedName(name) {
		fc.e.Emit(bytecode.OpDeleteProp, dst, obj, fc.c.propNameConst(name))
		return
	}
	rk := fc.namedKey(name)
	fc.e.Emit(bytecode.OpDeleteIndex, dst, obj, rk)
	fc.popTo(rk)
}

// superGetNamed emits R[dst] = super.name.
func (fc *funcCompiler) superGetNamed(dst uint16, name string) {
	if !fc.c.keyedName(name) {
		fc.e.Emit(bytecode.OpSuperGet, dst, fc.c.propNameConst(name), 0)
		return
	}
	rk := fc.namedKey(name)
	fc.e.Emit(bytecode.OpSuperGet, dst, rk, 1)
	fc.popTo(rk)
}

// superSetNamed emits super.name = R[val].
func (fc *funcCompiler) superSetNamed(name string, val uint16) {
	if !fc.c.keyedName(name) {
		fc.e.Emit(bytecode.OpSuperSet, fc.c.propNameConst(name), val, 0)
		return
	}
	rk := fc.namedKey(name)
	fc.e.Emit(bytecode.OpSuperSet, rk, val, 1)
	fc.popTo(rk)
}

// propNameCounter counts the static property keys a program's accesses, literals, classes and
// patterns spell.
type propNameCounter struct{ counts map[string]int }

func (pc *propNameCounter) VisitNode(child any) {
	switch x := child.(type) {
	case *ast.MemberExpr:
		pc.count(x.Key, x.Computed)
	case *ast.MemberAssignExpr:
		pc.count(x.Key, x.Computed)
	case *ast.CompoundMemberAssign:
		pc.count(x.Key, x.Computed)
	case *ast.ObjectLit:
		for _, p := range x.Props {
			pc.count(p.Key, p.Computed || p.Spread || p.ProtoSetter)
		}
	case *ast.ObjectPat:
		for _, p := range x.Props {
			pc.count(p.Key, p.Computed)
		}
	case *ast.ClassExpr:
		for _, m := range x.Methods {
			pc.count(m.Name, m.Computed || m.Private)
		}
	case *ast.SuperMemberExpr:
		pc.count(x.Key, x.Computed)
	case *ast.SuperMemberAssign:
		pc.count(x.Key, x.Computed)
	case *ast.SuperMemberPat:
		pc.count(x.Key, x.Computed)
	}
	if n, ok := child.(interface{ WalkChildren(ast.Visitor) }); ok {
		n.WalkChildren(pc)
	}
}

func (pc *propNameCounter) VisitString(string) {}

func (pc *propNameCounter) count(key string, computed bool) {
	if !computed {
		pc.counts[key]++
	}
}
