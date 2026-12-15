package fs

import (
	"math"
	"math/big"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// Stats, BigIntStats and Dirent: node's lib/internal/fs/utils.js.

var statsFields = []string{"dev", "mode", "nlink", "uid", "gid", "rdev", "blksize", "ino", "size", "blocks"}

var timeFields = []struct{ date, ms, ns string }{
	{"atime", "atimeMs", "atimeNs"}, {"mtime", "mtimeMs", "mtimeNs"},
	{"ctime", "ctimeMs", "ctimeNs"}, {"birthtime", "birthtimeMs", "birthtimeNs"},
}

var direntTypes = []struct {
	name string
	typ  int
}{
	{"isDirectory", direntDir}, {"isFile", direntFile}, {"isBlockDevice", direntBlock},
	{"isCharacterDevice", direntChar}, {"isSymbolicLink", direntLink}, {"isFIFO", direntFIFO},
	{"isSocket", direntSocket},
}

var modeChecks = []struct {
	name string
	mode int
}{
	{"isDirectory", sIFDIR}, {"isFile", sIFREG}, {"isBlockDevice", sIFBLK}, {"isCharacterDevice", sIFCHR},
	{"isSymbolicLink", sIFLNK}, {"isFIFO", sIFIFO}, {"isSocket", sIFSOCK},
}

func (a *api) installStats() error {
	r := a.r
	base, err := a.statsCtor("StatsBase", 10, func(this js.Value, args []js.Value) error {
		return a.statsBase(this, args)
	})
	if err != nil {
		return err
	}
	baseProto, err := base.Get("prototype")
	if err != nil {
		return err
	}
	for _, c := range modeChecks {
		mode := c.mode
		f, err := r.NewScopedFunction("", func(call js.FunctionCall) (js.Value, error) {
			check, err := call.This.Get("_checkModeProperty")
			if err != nil {
				return js.Value{}, err
			}
			return check.Call(call.This, a.val(mode))
		})
		if err != nil {
			return err
		}
		if err := baseProto.Set(c.name, f); err != nil {
			return err
		}
	}
	stats, err := a.statsCtor("Stats", 14, func(this js.Value, args []js.Value) error {
		if err := a.statsBase(this, args); err != nil {
			return err
		}
		for i, t := range timeFields {
			if err := this.Set(t.ms, arg(args, 10+i)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	bigStats, err := a.statsCtor("BigIntStats", 14, func(this js.Value, args []js.Value) error {
		if err := a.statsBase(this, args); err != nil {
			return err
		}
		for i, t := range timeFields {
			ns := arg(args, 10+i)
			if !ns.IsBigInt() {
				return r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
			}
			ms, err := r.NewBigInt(new(big.Int).Quo(ns.ToBigInt(), big.NewInt(1e6)))
			if err != nil {
				return err
			}
			if err := this.Set(t.ms, ms); err != nil {
				return err
			}
		}
		for i, t := range timeFields {
			if err := this.Set(t.ns, arg(args, 10+i)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	for _, c := range []struct {
		ctor js.Value
		big  bool
	}{{stats, false}, {bigStats, true}} {
		proto, err := c.ctor.Get("prototype")
		if err != nil {
			return err
		}
		if err := proto.SetPrototype(baseProto); err != nil {
			return err
		}
		if err := c.ctor.SetPrototype(base); err != nil {
			return err
		}
		for _, t := range timeFields {
			if err := a.lazyDate(proto, t.date, t.ms); err != nil {
				return err
			}
		}
		isBig := c.big
		check, err := goutil.ScopedFunction(r, "", 1, func(call js.FunctionCall) (js.Value, error) {
			prop, err := call.Argument(0).ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			if isWindows && (prop == sIFIFO || prop == sIFBLK || prop == sIFSOCK) {
				return a.val(false), nil
			}
			mode, err := call.This.Get("mode")
			if err != nil {
				return js.Value{}, err
			}
			if isBig {
				if !mode.IsBigInt() {
					return js.Value{}, r.ThrowTypeError("Cannot mix BigInt and other types, use explicit conversions")
				}
				m := new(big.Int).And(mode.ToBigInt(), big.NewInt(sIFMT))
				return a.val(m.Cmp(big.NewInt(int64(prop))) == 0), nil
			}
			m, err := mode.ToNumber()
			if err != nil {
				return js.Value{}, err
			}
			return a.val(float64(int32(toInt32(m)&sIFMT)) == prop), nil
		})
		if err != nil {
			return err
		}
		if err := proto.Set("_checkModeProperty", check); err != nil {
			return err
		}
	}
	a.statsProto, err = stats.Get("prototype")
	if err != nil {
		return err
	}
	a.bigStatsProto, err = bigStats.Get("prototype")
	if err != nil {
		return err
	}
	a.statsProto, a.bigStatsProto, a.stats = a.statsProto.Keep(), a.bigStatsProto.Keep(), stats.Keep()
	return nil
}

func arg(args []js.Value, i int) js.Value {
	if i < len(args) {
		return args[i]
	}
	return js.Value{}
}

func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 1<<32))))
}

// statsCtor is a function constructor as `function Name(...)` makes one; init fills This.
func (a *api) statsCtor(name string, length int, init func(this js.Value, args []js.Value) error) (js.Value, error) {
	r := a.r
	ctor, err := r.NewScopedConstructor(name, func(call js.FunctionCall) (js.Value, error) {
		if !call.This.IsObject() {
			return js.Value{}, r.ThrowTypeError("Cannot set properties of %s (setting 'dev')", call.This.String())
		}
		return js.Value{}, init(call.This, call.Arguments)
	})
	if err != nil {
		return js.Value{}, err
	}
	return ctor, ctor.DefineDataProperty("length", a.val(length), false, false, true)
}

func (a *api) statsBase(this js.Value, args []js.Value) error {
	for i, f := range statsFields {
		if err := this.Set(f, arg(args, i)); err != nil {
			return err
		}
	}
	return nil
}

// lazyDate is the accessor for a Stats date: its getter makes the Date from the ms field and
// assigns it (the setter then makes it an own data property).
func (a *api) lazyDate(proto js.Value, name, msName string) error {
	r := a.r
	get, err := r.NewScopedMethod("get", 0, func(call js.FunctionCall) (js.Value, error) {
		ms, err := call.This.Get(msName)
		if err != nil {
			return js.Value{}, err
		}
		d, err := a.dateFromMs(ms)
		if err != nil {
			return js.Value{}, err
		}
		if err := call.This.Set(name, d); err != nil {
			return js.Value{}, err
		}
		return d, nil
	})
	if err != nil {
		return err
	}
	set, err := r.NewScopedMethod("set", 1, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, call.This.DefineDataProperty(name, call.Argument(0), true, false, false)
	})
	if err != nil {
		return err
	}
	return proto.DefineAccessorProperty(name, get, set, true, true)
}

// dateFromMs is new Date(Math.round(Number(ms))).
func (a *api) dateFromMs(ms js.Value) (js.Value, error) {
	var f float64
	if ms.IsBigInt() {
		f, _ = new(big.Float).SetInt(ms.ToBigInt()).Float64()
	} else {
		var err error
		if f, err = ms.ToNumber(); err != nil {
			return js.Value{}, err
		}
	}
	date, err := a.dateCtor()
	if err != nil {
		return js.Value{}, err
	}
	return a.r.New(date, a.val(math.Floor(f+0.5)))
}

// newStats is getStatsFromBinding(s, bigint): the binding's ten fields, then four (sec, nsec) times.
func (a *api) newStats(s statVals, bigint bool) (js.Value, error) {
	r := a.r
	if !bigint {
		o, err := r.NewObjectWithPrototype(a.statsProto)
		if err != nil {
			return js.Value{}, err
		}
		for i, f := range statsFields {
			if err := o.Set(f, s.num(i)); err != nil {
				return js.Value{}, err
			}
		}
		for i, t := range timeFields {
			if err := o.Set(t.ms, s.num(10+2*i)*1000+s.num(11+2*i)/1e6); err != nil {
				return js.Value{}, err
			}
		}
		return o, nil
	}
	o, err := r.NewObjectWithPrototype(a.bigStatsProto)
	if err != nil {
		return js.Value{}, err
	}
	b := func(i int) *big.Int { return big.NewInt(s[i]) }
	for i, f := range statsFields {
		v, err := r.NewBigInt(b(i))
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(f, v); err != nil {
			return js.Value{}, err
		}
	}
	ns := make([]*big.Int, 4)
	for i := range ns {
		ns[i] = new(big.Int).Add(new(big.Int).Mul(b(10+2*i), big.NewInt(1e9)), b(11+2*i))
	}
	for i, t := range timeFields {
		v, err := r.NewBigInt(new(big.Int).Quo(ns[i], big.NewInt(1e6)))
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(t.ms, v); err != nil {
			return js.Value{}, err
		}
	}
	for i, t := range timeFields {
		v, err := r.NewBigInt(ns[i])
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(t.ns, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

var statFsFields = []string{"type", "bsize", "blocks", "bfree", "bavail", "files", "ffree"}

// installStatFs makes internal/fs/utils' StatFs class, which statfs results are instances of.
func (a *api) installStatFs() error {
	ctor, err := goutil.Class(a.r, "StatFs", len(statFsFields), a.r.NewScopedFunction, func(c js.FunctionCall) (js.Value, error) {
		for i, f := range statFsFields {
			if err := c.This.Set(f, c.Argument(i)); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	a.statFsProto = proto.Keep()
	return nil
}

// newStatFs is getStatFsFromBinding: a StatFs of the binding's seven numbers, BigInts for bigint.
func (a *api) newStatFs(s []float64, bigint bool) (js.Value, error) {
	o, err := a.r.NewObjectWithPrototype(a.statFsProto)
	if err != nil {
		return js.Value{}, err
	}
	for i, f := range statFsFields {
		v := a.val(s[i])
		if bigint {
			if v, err = a.r.NewBigInt(new(big.Int).SetUint64(uint64(s[i]))); err != nil {
				return js.Value{}, err
			}
		}
		if err := o.Set(f, v); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (a *api) installDirent() error {
	r := a.r
	kType, err := r.NewSymbol("type")
	if err != nil {
		return err
	}
	a.kType = kType.Keep()
	ctor, err := goutil.Class(r, "Dirent", 3, r.NewScopedFunction, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, a.initDirent(call.This, call.Argument(0), call.Argument(1), call.Argument(2))
	})
	if err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	for _, d := range direntTypes {
		typ := d.typ
		f, err := r.NewScopedMethod(d.name, 0, func(call js.FunctionCall) (js.Value, error) {
			t, err := call.This.GetKey(a.kType)
			if err != nil {
				return js.Value{}, err
			}
			return a.val(t.StrictEquals(a.val(typ))), nil
		})
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(d.name, f, true, false, true); err != nil {
			return err
		}
	}
	get, err := r.NewScopedMethod("get", 0, func(call js.FunctionCall) (js.Value, error) {
		return call.This.Get("parentPath")
	})
	if err != nil {
		return err
	}
	util, err := builtin.Require(r, "internal/util")
	if err != nil {
		return err
	}
	deprecate, err := util.Get("deprecate")
	if err != nil {
		return err
	}
	if get, err = deprecate.Call(js.Value{}, get, a.val("dirent.path is deprecated in favor of dirent.parentPath"),
		a.val("DEP0178")); err != nil {
		return err
	}
	set, err := r.NewScopedMethod("set", 1, func(call js.FunctionCall) (js.Value, error) {
		return js.Value{}, call.This.DefineDataProperty("path", call.Argument(0), true, true, true)
	})
	if err != nil {
		return err
	}
	if err := proto.DefineAccessorProperty("path", get, set, false, true); err != nil {
		return err
	}
	a.dirent, a.direntProto = ctor.Keep(), proto.Keep()
	return a.installDirentFromStats()
}

// installDirentFromStats makes DirentFromStats, the Dirent of an entry whose type the listing did
// not give: of type null, each of Dirent's methods asking the entry's Stats.
func (a *api) installDirentFromStats() error {
	r := a.r
	kStats, err := r.NewSymbol("stats")
	if err != nil {
		return err
	}
	kStats = kStats.Keep()
	ctor, err := goutil.Class(r, "DirentFromStats", 3, r.NewScopedFunction, func(call js.FunctionCall) (js.Value, error) {
		if err := a.initDirent(call.This, call.Argument(0), a.null(), call.Argument(2)); err != nil {
			return js.Value{}, err
		}
		return js.Value{}, call.This.SetKey(kStats, call.Argument(1))
	})
	if err != nil {
		return err
	}
	if err := goutil.Extends(ctor, a.dirent); err != nil {
		return err
	}
	proto, err := ctor.Get("prototype")
	if err != nil {
		return err
	}
	// node's loop over Dirent.prototype's keys ran before the path accessor was there
	for _, d := range direntTypes {
		name := d.name
		f, err := r.NewScopedMethod("", 0, func(call js.FunctionCall) (js.Value, error) {
			st, err := call.This.GetKey(kStats)
			if err != nil {
				return js.Value{}, err
			}
			m, err := st.Get(name)
			if err != nil {
				return js.Value{}, err
			}
			return m.Call(st)
		})
		if err != nil {
			return err
		}
		if err := proto.Set(name, f); err != nil {
			return err
		}
	}
	a.direntStats = ctor.Keep()
	return nil
}

func (a *api) initDirent(this, name, typ, path js.Value) error {
	if err := this.Set("name", name); err != nil {
		return err
	}
	if err := this.Set("parentPath", path); err != nil {
		return err
	}
	return this.SetKey(a.kType, typ)
}

// newDirent is new Dirent(name, type, path).
func (a *api) newDirent(name string, typ int, path string) (js.Value, error) {
	o, err := a.r.NewObjectWithPrototype(a.direntProto)
	if err != nil {
		return js.Value{}, err
	}
	return o, a.initDirent(o, a.val(name), a.val(typ), a.val(path))
}
