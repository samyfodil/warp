package runtime

import (
	"math/big"
	"time"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _random is CPython's Modules/_randommodule.c (docs/56 §7.53): the Random class whose instances
// carry a Mersenne Twister, which CPython's random.py subclasses and builds every distribution on.
// An instance's state is a tuple cell of 625 ints (the 624 words, then the index) in a private
// entry.

const pkMT = "\x00PyMT"

var randomMembers []member

// mtOf is self's generator, made and seeded from the clock and the host's entropy at its first use
// when no seed() came first.
func (r *Runtime) mtOf(self Value) (*mt19937, error) {
	if self.Kind == model.KObj {
		if cell, off, ok := r.privateEntry(mem.Ref(self.Payload), pkMT); ok {
			return &mt19937{&r.heap, uint32(r.heap.EntryRaw(cell, off).Payload)}, nil
		}
	}
	items := make([]Value, mtSlots)
	for i := range items {
		items[i] = Int(0)
	}
	t, err := r.newTuple(items)
	if err != nil {
		return nil, err
	}
	if self.Kind != model.KObj {
		return nil, raise("TypeError", "descriptor requires a '_random.Random' object but received '%s'", r.typeName(self))
	}
	k, err := r.internKey(pkMT)
	if err != nil {
		return nil, err
	}
	if err := r.heap.AppendProp(uint32(self.Payload), k, t, value.PropPrivate|value.PropWritable); err != nil {
		return nil, err
	}
	g := &mt19937{&r.heap, uint32(t.Payload)}
	g.seedBig(r.entropySeed())
	return g, nil
}

// entropySeed is random_seed_urandom's seed from the host's entropy, with the clock when there is
// none.
func (r *Runtime) entropySeed() *big.Int {
	b := make([]byte, 2496)
	e, ok := r.hostOS().Proc.(hostos.Entropy)
	if !ok || e.ReadEntropy(b) != nil {
		return big.NewInt(time.Now().UnixNano())
	}
	return new(big.Int).SetBytes(b)
}

// getrandbits is k bits, from 32-bit draws filled least significant first.
func (r *Runtime) getrandbits(g *mt19937, k int) (Value, error) {
	if k <= 32 {
		if k == 0 {
			return Int(0), nil
		}
		return Int(int64(g.uint32() >> (32 - k))), nil
	}
	x := new(big.Int)
	for i := 0; k > 0; i, k = i+1, k-32 {
		w := g.uint32()
		if k < 32 {
			w >>= 32 - k
		}
		x.Or(x, new(big.Int).Lsh(big.NewInt(int64(w)), uint(32*i)))
	}
	return r.newBig(x)
}

func lazyInit79() {
	add := func(name string, lo, hi int, fn func(r *Runtime, g *mt19937, args []Value) (Value, error)) {
		randomMembers = append(randomMembers, member{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			if err := arity(name, args[1:], lo, hi); err != nil {
				return Value{}, err
			}
			g, err := r.mtOf(args[0])
			if err != nil {
				return Value{}, err
			}
			return fn(r, g, args[1:])
		})})
	}
	seed := func(r *Runtime, g *mt19937, args []Value) (Value, error) {
		var n *big.Int
		switch {
		case len(args) == 0 || args[0].Kind == model.KNone:
			n = r.entropySeed()
		case isIntLike(args[0]):
			n = new(big.Int).Abs(r.intOf(args[0]))
		default:
			h, err := r.hash(args[0])
			if err != nil {
				return Value{}, err
			}
			n = new(big.Int).SetUint64(uint64(h))
		}
		g.seedBig(n)
		return None, nil
	}
	add("seed", 0, 1, seed)
	add("__init__", 0, 1, func(r *Runtime, g *mt19937, args []Value) (Value, error) {
		return seed(r, g, args)
	})
	add("random", 0, 0, func(r *Runtime, g *mt19937, args []Value) (Value, error) {
		return Float(g.random()), nil
	})
	add("getrandbits", 1, 1, func(r *Runtime, g *mt19937, args []Value) (Value, error) {
		k, err := r.clinicInt(args[0])
		if err != nil {
			return Value{}, err
		}
		if k < 0 {
			return Value{}, raise("ValueError", "number of bits must be non-negative")
		}
		if int64(k) > int64(r.opts.MemCap)*8 {
			return Value{}, raise("MemoryError", "")
		}
		return r.getrandbits(g, k)
	})
	add("getstate", 0, 0, func(r *Runtime, g *mt19937, args []Value) (Value, error) {
		items := make([]Value, mtSlots)
		for i := range items {
			items[i] = Int(int64(g.at(i)))
		}
		r.hold(items...)
		return r.newTuple(items)
	})
	add("setstate", 1, 1, func(r *Runtime, g *mt19937, args []Value) (Value, error) {
		st := args[0]
		if st.Kind != model.KTuple {
			return Value{}, raise("TypeError", "state vector must be a tuple")
		}
		items := r.tupleItems(st)
		if len(items) != mtSlots {
			return Value{}, raise("ValueError", "state vector is the wrong size")
		}
		words := make([]uint32, mtSlots)
		for i, v := range items {
			// PyLong_AsUnsignedLong, then the low 32 bits, as random_setstate keeps them.
			v = r.unwrap(v)
			if !isIntLike(v) {
				return Value{}, raise("TypeError", "an integer is required")
			}
			n := r.intOf(v)
			switch {
			case n.Sign() < 0:
				return Value{}, raise("OverflowError", "can't convert negative value to unsigned int")
			case n.BitLen() > 8*r.cLongSize():
				return Value{}, raise("OverflowError", "Python int too large to convert to C unsigned long")
			}
			words[i] = uint32(n.Uint64())
		}
		if words[624] > 624 {
			return Value{}, raise("ValueError", "invalid state")
		}
		for i, w := range words {
			g.put(i, w)
		}
		return None, nil
	})
	spec("_random").consts = func(r *Runtime) ([]moduleConst, error) {
		cls, err := r.goClass("_random", "Random", typeValue(tyObject), randomMembers)
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"Random", cls}}, nil
	}
}

func init() { lazyInits = append(lazyInits, lazyInit79) }
