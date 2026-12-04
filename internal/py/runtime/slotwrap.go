package runtime

import (
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/py/model"
)

// Slot wrappers (docs/56 §7.60): int.__add__, list.__len__, object.__repr__. A slot wrapper runs its
// type's own slot on self, as CPython's wrap_* functions do: on the builtin value an instance of a
// subclass carries, never through the instance's class, so int.__repr__(x) is int's repr whatever
// x's class overrides, and a binary slot gives NotImplemented for an operand its type does not take.

var binarySlots = map[string]bytecode.Op{"add": bytecode.OpPyAdd, "sub": bytecode.OpPySub, "mul": bytecode.OpPyMul,
	"truediv": bytecode.OpPyTrueDiv, "floordiv": bytecode.OpPyFloorDiv, "mod": bytecode.OpPyMod, "pow": bytecode.OpPyPow,
	"and": bytecode.OpPyAnd, "or": bytecode.OpPyOr, "xor": bytecode.OpPyXor, "lshift": bytecode.OpPyLShift,
	"rshift": bytecode.OpPyRShift, "matmul": bytecode.OpPyMatMul}

var inPlaceSlots = map[string]bytecode.Op{"add": bytecode.OpPyInPlaceAdd, "mul": bytecode.OpPyInPlaceMul,
	"sub": bytecode.OpPyInPlaceSub, "or": bytecode.OpPyInPlaceOr, "and": bytecode.OpPyInPlaceAnd, "xor": bytecode.OpPyInPlaceXor}

var unarySlots = map[string]bool{"__len__": true, "__iter__": true, "__repr__": true, "__str__": true, "__hash__": true,
	"__bool__": true, "__neg__": true, "__pos__": true, "__abs__": true, "__invert__": true, "__index__": true, "__int__": true,
	"__float__": true, "__next__": true}

var otherSlots = map[string]bool{"__contains__": true, "__getitem__": true, "__setitem__": true, "__delitem__": true,
	"__call__": true, "__getattribute__": true, "__setattr__": true, "__delattr__": true, "__divmod__": true, "__rdivmod__": true}

// slotName splits a binary dunder: __radd__ is ("add", reflected), __iadd__ ("add", in place).
func slotName(name string) (op string, reflected, inPlace bool) {
	if !strings.HasPrefix(name, "__") || !strings.HasSuffix(name, "__") || len(name) < 5 {
		return "", false, false
	}
	op = name[2 : len(name)-2]
	if _, ok := binarySlots[op]; ok {
		return op, false, false
	}
	if len(op) > 1 {
		if _, ok := binarySlots[op[1:]]; ok && op[0] == 'r' {
			return op[1:], true, false
		}
		if _, ok := inPlaceSlots[op[1:]]; ok && op[0] == 'i' {
			return op[1:], false, true
		}
	}
	return "", false, false
}

// slotSupported reports whether slotCall runs type t's dunder name.
func slotSupported(t int, name string) bool {
	if _, ok := cmpSlotOps[name]; ok {
		return true
	}
	if op, _, _ := slotName(name); op != "" {
		return true
	}
	return unarySlots[name] || otherSlots[name]
}

// numericRank orders the number types a binary slot of each accepts: int takes int and bool, float
// those and float, complex all three. 0 is not a number.
func numericRank(v Value) int {
	switch {
	case isIntLike(v):
		return 1
	case v.Kind == model.KFloat:
		return 2
	case v.Kind == model.KComplex:
		return 3
	}
	return 0
}

var numericTypeRank = map[int]int{tyInt: 1, tyBool: 1, tyFloat: 2, tyComplex: 3}

// setLike are the types whose binary slots take only another set.
func setLike(v Value) bool { return v.Kind == model.KSet || v.Kind == model.KFrozenSet }

// slotOperand is other as type t's binary slot takes it, false when the slot answers NotImplemented.
func (r *Runtime) slotOperand(t int, op string, other Value) (Value, bool) {
	o := r.unwrap(other)
	if rank, ok := numericTypeRank[t]; ok {
		if n := numericRank(o); n == 0 || n > rank {
			return Value{}, false
		}
		return o, true
	}
	switch t {
	case tySet, tyFrozenset:
		return o, setLike(o)
	case tyDict:
		return o, o.Kind == model.KDict
	}
	if isInstance(o) && op != "mod" {
		return Value{}, false
	}
	return o, true
}

func (r *Runtime) slotSelfCheck(t int, name string, args []Value) (Value, []Value, error) {
	if len(args) == 0 {
		return Value{}, nil, raise("TypeError", "descriptor '%s' of '%s' object needs an argument", name, slotTypeName(t))
	}
	self := args[0]
	if t >= 0 && !r.instanceOfType(self, t) {
		return Value{}, nil, raise("TypeError", "descriptor '%s' requires a '%s' object but received a '%s'", name, slotTypeName(t), r.typeName(self))
	}
	return self, args[1:], nil
}

func slotTypeName(t int) string {
	if t < 0 {
		return "object"
	}
	return types[t].name
}

// instanceOfType reports whether v is an instance of the builtin type t.
func (r *Runtime) instanceOfType(v Value, t int) bool {
	if t == tyObject {
		return true
	}
	if isInstance(v) || v.Kind == model.KExc {
		var buf [8]Value
		for _, c := range r.linearizationBuf(buf[:], r.classOf(v)) {
			if c == typeValue(t) {
				return true
			}
		}
		return false
	}
	return isSubtype(r.typeOf(v), t)
}

func (r *Runtime) slotCall(t int, name string, args []Value) (Value, error) {
	self, rest, err := r.slotSelfCheck(t, name, args)
	if err != nil {
		return Value{}, err
	}
	if t == tyObject {
		return r.objectSlot(name, self, rest)
	}
	self = r.unwrap(self)
	one := func() (Value, error) {
		if len(rest) != 1 {
			return Value{}, raise("TypeError", "expected 1 argument, got %d", len(rest))
		}
		return rest[0], nil
	}
	if op, reflected, inPlace := slotName(name); op != "" {
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		o, ok := r.slotOperand(t, op, x)
		// dict |= and list += take any operand their update and extend take (dict_ior,
		// list_inplace_concat).
		if inPlace && (t == tyDict && op == "or" || t == tyList && op == "add") {
			o, ok = x, true
		}
		if !ok {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		switch {
		case inPlace:
			v, err := r.inPlace(inPlaceSlots[op], self, o)
			if err == nil && v == self {
				return args[0], nil
			}
			return v, err
		case reflected:
			return r.binary(binarySlots[op], o, self)
		}
		return r.binary(binarySlots[op], self, o)
	}
	if op, ok := cmpSlotOps[name]; ok {
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		o := r.unwrap(x)
		if isInstance(o) {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		if _, numeric := numericTypeRank[t]; numeric && numericRank(o) == 0 {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		if (t == tySet || t == tyFrozenset) && !setLike(o) {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		v, err := r.compare(op, self, o)
		return Bool(v), err
	}
	switch name {
	case "__divmod__", "__rdivmod__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		o, ok := r.slotOperand(t, "divmod", x)
		if !ok {
			return Value{Kind: model.KNotImplemented, Payload: 0}, nil
		}
		a, b := self, o
		if name == "__rdivmod__" {
			a, b = o, self
		}
		return r.call(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["divmod"])}, []Value{a, b})
	case "__len__":
		n, err := r.length(self)
		return Int(int64(n)), err
	case "__iter__":
		it, err := r.getIter(self)
		if err != nil || self == args[0] {
			return it, err
		}
		return r.ownedIter(it, args[0])
	case "__contains__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		ok, err := r.contains(x, self)
		return Bool(ok), err
	case "__getitem__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		return r.getItem(self, x)
	case "__setitem__":
		if len(rest) != 2 {
			return Value{}, raise("TypeError", "expected 2 arguments, got %d", len(rest))
		}
		return None, r.setItem(self, rest[0], rest[1])
	case "__delitem__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		return None, r.delItem(self, x)
	case "__repr__":
		s, err := r.toRepr(self)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	case "__str__":
		s, err := r.toStr(self)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(s)
	case "__hash__":
		h, err := r.hash(self)
		if err != nil {
			return Value{}, err
		}
		return r.hashValue(h)
	case "__bool__":
		t, err := r.truth(self)
		return Bool(t), err
	case "__neg__":
		return r.neg(self)
	case "__pos__":
		if self.Kind == model.KBool {
			return Int(int64(self.Payload)), nil
		}
		return self, nil
	case "__abs__":
		return r.call(Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins["abs"])}, []Value{self})
	case "__invert__":
		return r.invert(self)
	case "__index__", "__int__":
		return r.call(typeValue(tyInt), []Value{self})
	case "__float__":
		return r.call(typeValue(tyFloat), []Value{self})
	case "__next__":
		v, ok, err := r.next(self)
		if err == nil && !ok {
			err = raise("StopIteration", "")
		}
		return v, err
	case "__call__":
		return r.call(self, rest)
	case "__reversed__":
		it, err := r.reversedSeq(self)
		if err != nil || self == args[0] {
			return it, err
		}
		return r.ownedIter(it, args[0])
	case "__getattribute__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		n, err := r.attrName(x, "__getattribute__")
		if err != nil {
			return Value{}, err
		}
		return r.getAttrPlain(args[0], n)
	case "__setattr__":
		if len(rest) != 2 {
			return Value{}, raise("TypeError", "expected 2 arguments, got %d", len(rest))
		}
		n, err := r.attrName(rest[0], "__setattr__")
		if err != nil {
			return Value{}, err
		}
		return None, r.setAttrPlain(args[0], n, rest[1])
	case "__delattr__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		n, err := r.attrName(x, "__delattr__")
		if err != nil {
			return Value{}, err
		}
		return None, r.delAttrPlain(args[0], n)
	}
	return Value{}, raise("TypeError", "'%s' is not supported here", name)
}

// objectSlot runs object's own slots, which every class inherits unless it overrides them.
func (r *Runtime) objectSlot(name string, self Value, rest []Value) (Value, error) {
	one := func() (Value, error) {
		if len(rest) != 1 {
			return Value{}, raise("TypeError", "expected 1 argument, got %d", len(rest))
		}
		return rest[0], nil
	}
	switch name {
	case "__hash__":
		return r.hashValue(identityHash(self))
	case "__eq__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		if self == x {
			return Bool(true), nil
		}
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	case "__ne__":
		x, err := one()
		if err != nil {
			return Value{}, err
		}
		eq, err := r.getAttr(r.classOf(self), "__eq__")
		if err != nil {
			return Value{}, err
		}
		v, err := r.call(eq, []Value{self, x})
		if err != nil || v.Kind == model.KNotImplemented {
			return v, err
		}
		t, err := r.truth(v)
		return Bool(!t), err
	case "__lt__", "__le__", "__gt__", "__ge__":
		if _, err := one(); err != nil {
			return Value{}, err
		}
		return Value{Kind: model.KNotImplemented, Payload: 0}, nil
	}
	return r.slotCall(-1, name, append([]Value{self}, rest...))
}

// identityHash is object.__hash__, the hash r.hash gives a value without one of its own.
func identityHash(v Value) uint64 { return v.Kind<<32 ^ v.Payload }

// hashValue is a hash as hash() returns it: the signed 64-bit value.
func (r *Runtime) hashValue(h uint64) (Value, error) {
	return r.newBig(new(big.Int).SetInt64(int64(h)))
}
