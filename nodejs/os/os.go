package os

import (
	"math/bits"
	"runtime"
	"strconv"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

// The module itself: node's lib/os.js in Go, over the binding (module.go).

const isWindows = runtime.GOOS == "windows"

type mod struct {
	r                *js.Runtime
	b, creds         js.Value
	toPrimitive      js.Value
	avg              js.Value
	endian           string
	osInfo           [4]js.Value
	systemError      js.Value
	systemErrorFrame js.Value
}

func (m *mod) val(x any) js.Value {
	v, err := m.r.ToValue(x)
	if err != nil {
		return js.Value{}
	}
	return v
}

func (m *mod) call(name string, args ...js.Value) (js.Value, error) {
	f, err := m.b.Get(name)
	if err != nil {
		return js.Value{}, err
	}
	return f.Call(m.b, args...)
}

// throwSystem is `throw new ERR_SYSTEM_ERROR(ctx)` (or its HideStackFramesError, as
// getCheckedFunction throws it), the class internal/errors defines.
func (m *mod) throwSystem(ctx js.Value, hidden bool) error {
	ctor := m.systemError
	if hidden {
		ctor = m.systemErrorFrame
	}
	e, err := m.r.New(ctor, ctx)
	if err != nil {
		return err
	}
	if hidden {
		// hideStackFrames' wrapper recaptures the stack from its caller.
		capture, err := goutil.Global(m.r, "Error", "captureStackTrace")
		if err != nil {
			return err
		}
		if _, err := capture.Call(js.Value{}, e); err != nil {
			return err
		}
	}
	return m.r.Throw(e)
}

func (m *mod) process() (js.Value, error) { return require.Require(m.r, "process") }

func (m *mod) processProp(name string) (js.Value, error) {
	p, err := m.process()
	if err != nil {
		return js.Value{}, err
	}
	return p.Get(name)
}

// withToPrimitive gives f the Symbol.toPrimitive os.js gives it: an arrow returning f's result.
func (m *mod) withToPrimitive(f js.Value, result func() (js.Value, error)) error {
	prim, err := m.r.NewMethod("", 0, func(js.FunctionCall) (js.Value, error) { return result() })
	if err != nil {
		return err
	}
	return f.SetKey(m.toPrimitive, prim)
}

// checked is getCheckedFunction(fn): hideStackFrames' wrappedFn around checkError, which calls the
// binding function name with a ctx object and throws ERR_SYSTEM_ERROR when it fails.
func (m *mod) checked(name string) (js.Value, error) {
	r := m.r
	check := func(js.FunctionCall) (js.Value, error) {
		ctx, err := r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		ret, err := m.call(name, ctx)
		if err != nil {
			return js.Value{}, err
		}
		if ret.IsUndefined() {
			return js.Value{}, m.throwSystem(ctx, true)
		}
		return ret, nil
	}
	checkError, err := goutil.Function(r, "checkError", 0, check)
	if err != nil {
		return js.Value{}, err
	}
	wrapped, err := goutil.Function(r, "wrappedFn", 0, check)
	if err != nil {
		return js.Value{}, err
	}
	if err := wrapped.Set("withoutStackTrace", checkError); err != nil {
		return js.Value{}, err
	}
	return wrapped, nil
}

func (m *mod) loadavg(js.FunctionCall) (js.Value, error) {
	if _, err := m.call("getLoadAvg", m.avg); err != nil {
		return js.Value{}, err
	}
	out := make([]js.Value, 3)
	for i := range out {
		v, err := m.avg.Get(strconv.Itoa(i))
		if err != nil {
			return js.Value{}, err
		}
		out[i] = v
	}
	return m.r.NewArray(out...)
}

func (m *mod) object(kv ...any) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i+1 < len(kv); i += 2 {
		if err := o.Set(kv[i].(string), kv[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

func (m *mod) cpus(js.FunctionCall) (js.Value, error) {
	data, err := m.call("getCPUs")
	if err != nil {
		return js.Value{}, err
	}
	var out []js.Value
	if data.ToBoolean() {
		lv, err := data.Get("length")
		if err != nil {
			return js.Value{}, err
		}
		n, _ := lv.ToNumber()
		at := func(i int) js.Value {
			v, _ := data.Get(strconv.Itoa(i))
			return v
		}
		for i := 0; i < int(n); i += 7 {
			times, err := m.object("user", at(i+2), "nice", at(i+3), "sys", at(i+4), "idle", at(i+5), "irq", at(i+6))
			if err != nil {
				return js.Value{}, err
			}
			cpu, err := m.object("model", at(i), "speed", at(i+1), "times", times)
			if err != nil {
				return js.Value{}, err
			}
			out = append(out, cpu)
		}
	}
	return m.r.NewArray(out...)
}

func (m *mod) tmpdir(js.FunctionCall) (js.Value, error) {
	if isWindows {
		env, err := m.processProp("env")
		if err != nil {
			return js.Value{}, err
		}
		get := func(k string) js.Value {
			v, _ := env.Get(k)
			return v
		}
		path := get("TEMP")
		if !path.ToBoolean() {
			path = get("TMP")
		}
		var p string
		if path.ToBoolean() {
			p = path.String()
		} else {
			root := get("SystemRoot")
			if !root.ToBoolean() {
				root = get("windir")
			}
			p = root.String() + "\\temp"
		}
		if len(p) > 1 && p[len(p)-1] == '\\' && p[len(p)-2] != ':' {
			p = p[:len(p)-1]
		}
		return m.r.ToValue(p)
	}
	get, err := m.creds.Get("getTempDir")
	if err != nil {
		return js.Value{}, err
	}
	d, err := get.Call(m.creds)
	if err != nil || d.ToBoolean() {
		return d, err
	}
	return m.r.ToValue("/tmp")
}

// cidr is os.js's getCIDR: the address with its prefix length, or null when the netmask is no prefix.
func cidr(address, netmask, family string) any {
	ones := 0
	split, base, groupLength := byte('.'), 10, 8
	if family == "IPv6" {
		split, base, groupLength = ':', 16, 16
	}
	hasZeros := false
	lastPos := 0
	for i := 0; i < len(netmask); i++ {
		if netmask[i] != split {
			if i+1 < len(netmask) {
				continue
			}
			i++
		}
		part := netmask[lastPos:i]
		lastPos = i + 1
		if part == "" {
			continue
		}
		if hasZeros {
			if part != "0" {
				return nil
			}
			continue
		}
		n, _ := strconv.ParseInt(part, base, 64)
		b := bits.OnesCount32(uint32(n))
		ones += b
		if b != groupLength {
			if n&1 != 0 {
				return nil
			}
			hasZeros = true
		}
	}
	return address + "/" + strconv.Itoa(ones)
}

func (m *mod) networkInterfaces(get js.Value) js.Func {
	return func(js.FunctionCall) (js.Value, error) {
		data, err := get.Call(js.Value{})
		if err != nil {
			return js.Value{}, err
		}
		result, err := m.r.NewObject()
		if err != nil || data.IsUndefined() {
			return result, err
		}
		lv, err := data.Get("length")
		if err != nil {
			return js.Value{}, err
		}
		n, _ := lv.ToNumber()
		at := func(i int) js.Value {
			v, _ := data.Get(strconv.Itoa(i))
			return v
		}
		for i := 0; i < int(n); i += 7 {
			name := at(i).String()
			entry, err := m.object("address", at(i+1), "netmask", at(i+2), "family", at(i+3), "mac", at(i+4),
				"internal", at(i+5), "cidr", cidr(at(i+1).String(), at(i+2).String(), at(i+3).String()))
			if err != nil {
				return js.Value{}, err
			}
			if scope, _ := at(i + 6).ToNumber(); scope != -1 {
				if err := entry.Set("scopeid", at(i+6)); err != nil {
					return js.Value{}, err
				}
			}
			existing, err := result.Get(name)
			if err != nil {
				return js.Value{}, err
			}
			if !existing.IsUndefined() {
				push, err := existing.Get("push")
				if err != nil {
					return js.Value{}, err
				}
				if _, err := push.Call(existing, entry); err != nil {
					return js.Value{}, err
				}
				continue
			}
			list, err := m.r.NewArray(entry)
			if err != nil {
				return js.Value{}, err
			}
			if err := result.Set(name, list); err != nil {
				return js.Value{}, err
			}
		}
		return result, nil
	}
}

func (m *mod) setPriority(call js.FunctionCall) (js.Value, error) {
	r := m.r
	pid, priority := call.Argument(0), call.Argument(1)
	if priority.IsUndefined() {
		priority, pid = pid, m.val(0)
	}
	if err := errors.ValidateInt32(r, pid, "pid", -2147483648, 2147483647); err != nil {
		return js.Value{}, err
	}
	if err := errors.ValidateInt32(r, priority, "priority", -20, 19); err != nil {
		return js.Value{}, err
	}
	ctx, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	ret, err := m.call("setPriority", pid, priority, ctx)
	if err != nil {
		return js.Value{}, err
	}
	if n, _ := ret.ToNumber(); n != 0 || !ret.IsNumber() {
		return js.Value{}, m.throwSystem(ctx, false)
	}
	return js.Value{}, nil
}

func (m *mod) getPriority(call js.FunctionCall) (js.Value, error) {
	r := m.r
	pid := call.Argument(0)
	if pid.IsUndefined() {
		pid = m.val(0)
	} else if err := errors.ValidateInt32(r, pid, "pid", -2147483648, 2147483647); err != nil {
		return js.Value{}, err
	}
	ctx, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	p, err := m.call("getPriority", pid, ctx)
	if err != nil {
		return js.Value{}, err
	}
	if p.IsUndefined() {
		return js.Value{}, m.throwSystem(ctx, false)
	}
	return p, nil
}

func (m *mod) userInfo(call js.FunctionCall) (js.Value, error) {
	options := call.Argument(0)
	if options.IsFunction() || !options.IsObject() && !options.IsNull() {
		options = m.val(nil)
	}
	ctx, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	user, err := m.call("getUserInfo", options, ctx)
	if err != nil {
		return js.Value{}, err
	}
	if user.IsUndefined() {
		return js.Value{}, m.throwSystem(ctx, false)
	}
	return user, nil
}

func Require(r *js.Runtime, module js.Value) error {
	b, err := builtin.Binding(r, "os")
	if err != nil {
		return err
	}
	creds, err := builtin.Binding(r, "credentials")
	if err != nil {
		return err
	}
	consts, err := builtin.Binding(r, "constants")
	if err != nil {
		return err
	}
	constants, err := consts.Get("os")
	if err != nil {
		return err
	}
	errs, err := builtin.Require(r, "internal/errors")
	if err != nil {
		return err
	}
	codes, err := errs.Get("codes")
	if err != nil {
		return err
	}
	sysErr, err := codes.Get("ERR_SYSTEM_ERROR")
	if err != nil {
		return err
	}
	sysErrFrame, err := sysErr.Get("HideStackFramesError")
	if err != nil {
		return err
	}
	toPrimitive, err := r.Symbol("toPrimitive")
	if err != nil {
		return err
	}
	avg, err := goutil.NewTypedArray(r, "Float64Array", 3)
	if err != nil {
		return err
	}
	m := &mod{r: r, b: b, creds: creds, toPrimitive: toPrimitive, avg: avg, systemError: sysErr, systemErrorFrame: sysErrFrame}

	info, err := m.call("getOSInformation")
	if err != nil {
		return err
	}
	for i := range m.osInfo {
		if m.osInfo[i], err = info.Get(strconv.Itoa(i)); err != nil {
			return err
		}
	}
	big, err := b.Get("isBigEndian")
	if err != nil {
		return err
	}
	m.endian = "LE"
	if big.ToBoolean() {
		m.endian = "BE"
	}

	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	binding := func(name string) (js.Value, error) { return b.Get(name) }
	callOf := func(f js.Value) func() (js.Value, error) {
		return func() (js.Value, error) { return f.Call(js.Value{}) }
	}
	// osString is one of os.js's arrows over the uname fields read at load.
	osString := func(name string, i int) (js.Value, error) {
		f, err := r.NewMethod(name, 0, func(js.FunctionCall) (js.Value, error) { return m.osInfo[i], nil })
		if err != nil {
			return js.Value{}, err
		}
		return f, m.withToPrimitive(f, func() (js.Value, error) { return m.osInfo[i], nil })
	}
	// fromBinding is a binding function os exports itself, with a Symbol.toPrimitive calling it.
	fromBinding := func(name string) (js.Value, error) {
		f, err := binding(name)
		if err != nil {
			return js.Value{}, err
		}
		return f, m.withToPrimitive(f, callOf(f))
	}
	// declared is one of os.js's function declarations, with a Symbol.toPrimitive calling it when
	// prim is set.
	declared := func(name string, length int, fn js.Func, prim bool) (js.Value, error) {
		f, err := goutil.Function(r, name, length, fn)
		if err != nil || !prim {
			return f, err
		}
		return f, m.withToPrimitive(f, callOf(f))
	}
	// processString is arch or platform: process[prop], and a Symbol.toPrimitive reading it too.
	processString := func(name string) (js.Value, error) {
		read := func() (js.Value, error) { return m.processProp(name) }
		f, err := goutil.Function(r, name, 0, func(js.FunctionCall) (js.Value, error) { return read() })
		if err != nil {
			return js.Value{}, err
		}
		return f, m.withToPrimitive(f, read)
	}
	checked := func(name string) (js.Value, error) {
		f, err := m.checked(name)
		if err != nil {
			return js.Value{}, err
		}
		return f, m.withToPrimitive(f, callOf(f))
	}
	ifaces, err := m.checked("getInterfaceAddresses")
	if err != nil {
		return err
	}
	endianness := func(js.FunctionCall) (js.Value, error) { return m.r.ToValue(m.endian) }

	for _, e := range []struct {
		name string
		make func() (js.Value, error)
	}{
		{"arch", func() (js.Value, error) { return processString("arch") }},
		{"availableParallelism", func() (js.Value, error) { return fromBinding("getAvailableParallelism") }},
		{"cpus", func() (js.Value, error) { return declared("cpus", 0, m.cpus, false) }},
		{"endianness", func() (js.Value, error) {
			f, err := goutil.Function(r, "endianness", 0, endianness)
			if err != nil {
				return js.Value{}, err
			}
			return f, m.withToPrimitive(f, func() (js.Value, error) { return m.r.ToValue(m.endian) })
		}},
		{"freemem", func() (js.Value, error) { return fromBinding("getFreeMem") }},
		{"getPriority", func() (js.Value, error) { return declared("getPriority", 1, m.getPriority, false) }},
		{"homedir", func() (js.Value, error) { return checked("getHomeDirectory") }},
		{"hostname", func() (js.Value, error) { return checked("getHostname") }},
		{"loadavg", func() (js.Value, error) { return declared("loadavg", 0, m.loadavg, false) }},
		{"networkInterfaces", func() (js.Value, error) {
			return declared("networkInterfaces", 0, m.networkInterfaces(ifaces), false)
		}},
		{"platform", func() (js.Value, error) { return processString("platform") }},
		{"release", func() (js.Value, error) { return osString("getOSRelease", 2) }},
		{"setPriority", func() (js.Value, error) { return declared("setPriority", 2, m.setPriority, false) }},
		{"tmpdir", func() (js.Value, error) { return declared("tmpdir", 0, m.tmpdir, true) }},
		{"totalmem", func() (js.Value, error) { return fromBinding("getTotalMem") }},
		{"type", func() (js.Value, error) { return osString("getOSType", 0) }},
		{"userInfo", func() (js.Value, error) { return declared("userInfo", 1, m.userInfo, false) }},
		{"uptime", func() (js.Value, error) { return checked("getUptime") }},
		{"version", func() (js.Value, error) { return osString("getOSVersion", 1) }},
		{"machine", func() (js.Value, error) { return osString("getMachine", 3) }},
	} {
		v, err := e.make()
		if err != nil {
			return err
		}
		if err := exports.Set(e.name, v); err != nil {
			return err
		}
	}
	if err := exports.DefineDataProperty("constants", constants, false, true, false); err != nil {
		return err
	}
	eol, devNull := "\n", "/dev/null"
	if isWindows {
		eol, devNull = "\r\n", `\\.\nul`
	}
	for _, kv := range [][2]string{{"EOL", eol}, {"devNull", devNull}} {
		if err := exports.DefineDataProperty(kv[0], m.val(kv[1]), false, true, true); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}
