package tier2

import (
	"math"
	"slices"
)

// floatArith does on float64 the int32 adds, subtracts and multiplies fed by tagged Numbers, where
// that saves more int32 checks than it adds: a tagged Number's payload is a float64, whose int32
// check is a round trip through the integers, where float arithmetic needs only the kind test
// (OpCheckF64), cannot overflow, and is written back without a conversion. An operation whose result
// something needs as an int32 and cannot deoptimize for (a bitwise op, an int32 phi) stays int32;
// a checked int32 op that reads a widened result checks it (OpF64CheckI32). Uses must be counted.
func floatArith(f *Func) {
	users := map[*Value][]*Value{}
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			for _, a := range v.Args {
				users[a] = append(users[a], v)
			}
		}
	}
	var ops []*Value
	group := map[*Value]*Value{} // union-find over the candidates and the checks they read
	var find func(*Value) *Value
	find = func(v *Value) *Value {
		if p := group[v]; p != v {
			group[v] = find(p)
		}
		return group[v]
	}
	for _, b := range f.Blocks {
		for _, v := range b.Values {
			if wideOp(v) && !slices.ContainsFunc(users[v], func(u *Value) bool { return !takesWide(u) }) {
				ops = append(ops, v)
				group[v] = v
			}
		}
	}
	for _, v := range ops {
		for _, a := range v.Args {
			if a.Op != OpCheckI32 && !wideOp(a) {
				continue
			}
			if group[a] == nil {
				if a.Op != OpCheckI32 {
					continue
				}
				group[a] = a
			}
			group[find(a)] = find(v)
		}
	}
	// gain is, by group, the int32 checks widening it saves less those it adds.
	gain := map[*Value]int{}
	member := map[*Value]bool{}
	for _, v := range ops {
		member[v] = true
	}
	var checks []*Value
	for _, b := range f.Blocks {
		for _, c := range b.Values {
			if c.Op != OpCheckI32 || group[c] == nil {
				continue
			}
			g := find(c)
			if !slices.ContainsFunc(users[c], func(u *Value) bool {
				return !(member[u] && find(u) == g || isCompareI32(u.Op) || u.Op == OpBoxI32 || u.Op == OpI32ToF64)
			}) {
				checks = append(checks, c)
				gain[g]++
			}
		}
	}
	for _, v := range ops {
		for _, u := range users[v] {
			if !member[u] && u.Op.IsGuard() {
				gain[find(v)]--
			}
		}
	}
	widened := map[*Value]bool{}
	for _, c := range checks {
		if gain[find(c)] > 0 {
			c.Op, c.Rep = OpCheckF64, RepFloat64
			widened[c] = true
		}
	}
	for _, v := range ops {
		if gain[find(v)] > 0 {
			v.Op += OpAddF64 - OpAddI32
			v.Rep, v.State = RepFloat64, nil
			widened[v] = true
		}
	}
	if len(widened) == 0 {
		return
	}
	for _, b := range f.Blocks {
		for i := 0; i < len(b.Values); i++ {
			v := b.Values[i]
			isWide := v.Op >= OpAddF64 && v.Op <= OpMulF64 && widened[v]
			cmp := isCompareI32(v.Op) && slices.ContainsFunc(v.Args, func(a *Value) bool { return widened[a] })
			for k, a := range v.Args {
				var w *Value
				switch {
				case (isWide || cmp) && a.Op == OpConst && a.Rep == RepInt32:
					w = f.newValue(b, OpConst, RepFloat64, int(v.PC), nil)
					w.Aux = int64(math.Float64bits(float64(int32(a.Aux))))
				case (isWide || cmp) && a.Rep == RepInt32:
					w = f.newValue(b, OpI32ToF64, RepFloat64, int(v.PC), []*Value{a})
				case isWide || cmp || !widened[a]:
					continue
				case v.Op == OpBoxI32:
					v.Op = OpBoxF64
					continue
				case v.Op == OpI32ToF64:
					replace(v, a)
					continue
				default:
					w = f.newValue(b, OpF64CheckI32, RepInt32, int(v.PC), []*Value{a})
					w.State = v.State
				}
				w.Call, w.In = v.Call, v.In
				v.SetArg(k, w)
				b.Values = slices.Insert(b.Values, i, w)
				i++
			}
			if cmp {
				v.Op += OpLtF64 - OpLtI32
			}
		}
	}
}

func wideOp(v *Value) bool { return v.Op == OpAddI32 || v.Op == OpSubI32 || v.Op == OpMulI32 }

// takesWide reports whether u can read a float64 where it read an int32 add, subtract or multiply:
// it widens too, boxes or compares the number, or is a checked int32 op, which can check it.
func takesWide(u *Value) bool {
	return u.Op == OpBoxI32 || u.Op == OpI32ToF64 || isCompareI32(u.Op) || wideOp(u) || u.Op == OpModI32 || u.Op == OpNegI32
}

func isCompareI32(op Op) bool { return op >= OpLtI32 && op <= OpNeI32 }
