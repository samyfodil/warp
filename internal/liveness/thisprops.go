package liveness

import (
	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/value"
)

// ThisProps is how many distinct names function fi's body stores into `this` (an OpSetProp or
// OpDefineProp into a register an OpLoadThis wrote), past value.PlainExactMax counted as one more:
// the properties a constructor's instances are sized for (value.PlainCap). It is 0 when `this`
// escapes the body (a method called on it, an argument, a value stored), since what it reaches may
// give the instance properties the count misses. One pass over the body.
func ThisProps(art *bytecode.Artifact, fi int) int {
	n, complete := thisStores(art, fi)
	if !complete {
		return 0
	}
	return n
}

// ThisStores is ThisProps' count of the stores alone, `this` escaping or not: a floor of the
// properties an instance gains.
func ThisStores(art *bytecode.Artifact, fi int) int {
	n, _ := thisStores(art, fi)
	return n
}

func thisStores(art *bytecode.Artifact, fi int) (int, bool) {
	fn := art.Funcs[fi]
	body := art.Code[fn.Entry : fn.Entry+fn.Length]
	var this, names []uint16
	complete := true
	read := func(r uint16) {
		if hasReg(this, r) {
			complete = false
		}
	}
	write := func(r uint16) {
		for i, x := range this {
			if x == r {
				this = append(this[:i], this[i+1:]...)
				return
			}
		}
	}
	for pc := 0; pc < len(body); pc += bytecode.InstrSize {
		op, a, b, c := bytecode.DecodeAt(body, pc)
		switch {
		case op == bytecode.OpLoadThis:
			if !hasReg(this, a) {
				this = append(this, a)
			}
		case (op == bytecode.OpSetProp || op == bytecode.OpDefineProp) && hasReg(this, a):
			read(c)
			if !hasReg(names, b) {
				if names = append(names, b); len(names) > value.PlainExactMax {
					return len(names), complete
				}
			}
		case op == bytecode.OpGetProp && hasReg(this, b):
			write(a)
		case op == bytecode.OpReturn:
		default:
			if !fnInstrEffects(art, fn, pc/bytecode.InstrSize, op, a, b, c, read, write) {
				return len(names), false
			}
		}
	}
	return len(names), complete
}

func hasReg(set []uint16, r uint16) bool {
	for _, x := range set {
		if x == r {
			return true
		}
	}
	return false
}
