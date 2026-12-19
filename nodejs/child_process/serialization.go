package child_process

import (
	"math"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/streambase"
	"github.com/samyfodil/warp/nodejs/internal/stringdecoder"
)

// lib/internal/child_process/serialization.js: the IPC channel's two message formats, newline
// delimited JSON ('json') and length-prefixed V8 serialization ('advanced'). Each is an object of
// initMessageChannel, parseChannelMessages (a generator function, whose generators are Go machines
// here) and writeChannelMessage. A channel's JSON decoder is Go state behind a host object.

// The internal fields of a parseChannelMessages generator.
const (
	pgBrand = iota
	pgState
	pgAdvanced // 1 for the advanced format's
	pgChannel
	pgReadData
	pgChunks     // json: the lines; advanced: messageBufferHead
	pgIncomplete // json: the last line, which has no newline yet
	pgI          // json: the next line
	pgN          // json: numCompleteChunks
	pgFields
)

// A generator's state.
const (
	genStart = iota
	genSuspended
	genRunning
	genDone
)

// A request on a generator.
const (
	reqNext = iota
	reqReturn
	reqThrow
)

// A jsonDecoder is a channel's channel[kStringDecoder]: the state of its UTF-8 decoding.
type jsonDecoder struct{ st stringdecoder.State }

func loadSerialization(r *js.Runtime, module js.Value) error {
	m, err := cpOf(r)
	if err != nil {
		return err
	}
	if err := m.makeSerialization(); err != nil {
		return err
	}
	return m.exports(module, "advanced", m.serAdvanced, "json", m.serJSON)
}

func (m *cpMod) makeSerialization() error {
	if !m.serJSON.IsUndefined() {
		return nil
	}
	r := m.r
	m.fs = goutil.NewFrames(r, serializationScript)
	var defaultSerializer, defaultDeserializer js.Value
	if err := builtin.Take(m.r, m.l,
		builtin.Imp("buffer", &m.buffer, "Buffer"),
		builtin.Imp("string_decoder", nil),
		builtin.Imp("v8", &defaultSerializer, "DefaultSerializer"), builtin.Imp("v8", &defaultDeserializer, "DefaultDeserializer"),
		builtin.Imp("internal/util/types", nil),
		builtin.Imp("internal/assert", nil),
		builtin.Bind("stream_wrap", nil),
	); err != nil {
		return err
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	for _, e := range []struct {
		dst  *js.Value
		name string
	}{
		{&m.jsonParse, "JSONParse"}, {&m.jsonStringify, "JSONStringify"},
		{&m.split, "StringPrototypeSplit"}, {&m.subarray, "TypedArrayPrototypeSubarray"}, {&m.reflectGet, "ReflectGet"},
	} {
		v, err := p.Get(e.name)
		if err := keepValue(e.dst, v, err); err != nil {
			return err
		}
	}
	for _, s := range []struct {
		dst  *js.Value
		desc string
	}{
		{&m.kMessageBuffer, "kMessageBuffer"}, {&m.kMessageBufferSize, "kMessageBufferSize"},
		{&m.kJSONBuffer, "kJSONBuffer"}, {&m.kStringDecoder, "kStringDecoder"},
	} {
		v, err := r.NewSymbol(s.desc)
		if err := keepValue(s.dst, v, err); err != nil {
			return err
		}
	}
	if err := m.makeSerdes(defaultSerializer, defaultDeserializer); err != nil {
		return err
	}
	if err := m.makeParseGenerators(); err != nil {
		return err
	}
	advanced, err := m.serMode(m.advancedInit, m.parseAdvanced, m.advancedWrite)
	if err := keepValue(&m.serAdvanced, advanced, err); err != nil {
		return err
	}
	json, err := m.serMode(m.jsonInit, m.parseJSON, m.jsonWrite)
	return keepValue(&m.serJSON, json, err)
}

// serMode is the object literal of a format: its methods.
func (m *cpMod) serMode(init js.Func, parse js.Value, write js.Func) (js.Value, error) {
	o, err := m.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		name   string
		length int
		body   js.Func
	}{{"initMessageChannel", 1, init}, {"parseChannelMessages", 2, nil}, {"writeChannelMessage", 4, write}} {
		fn := parse
		if f.body != nil {
			if fn, err = m.r.NewScopedMethod(f.name, f.length, f.body); err != nil {
				return js.Value{}, err
			}
			if err := goutil.AddBody(m.r, fn, f.body); err != nil {
				return js.Value{}, err
			}
		}
		if err := m.l.Define(o, f.name, fn); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// makeSerdes makes ChildProcessSerializer and ChildProcessDeserializer, the v8 module's default
// serializer and deserializer with host objects that are no ArrayBufferView written as plain objects.
func (m *cpMod) makeSerdes(ser, des js.Value) error {
	for _, c := range []struct {
		dst, base js.Value
		out       *js.Value
		name      string
		method    string
		length    int
		body      js.Func
	}{
		{base: ser, out: &m.cpSerializer, name: "ChildProcessSerializer", method: "_writeHostObject", length: 1, body: m.writeHostObjectFn},
		{base: des, out: &m.cpDeserializer, name: "ChildProcessDeserializer", method: "_readHostObject", length: 0, body: m.readHostObjectFn},
	} {
		base := c.base
		cls, err := goutil.Subclass(m.r, c.name, 0, base, m.r.NewScopedFunction, func(call js.FunctionCall) (js.Value, error) {
			return m.r.Construct(base, call.NewTarget, call.Arguments...)
		})
		if err := keepValue(c.out, cls, err); err != nil {
			return err
		}
		proto, err := cls.Get("prototype")
		if err != nil {
			return err
		}
		fn, err := m.r.NewScopedMethod(c.method, c.length, c.body)
		if err != nil {
			return err
		}
		if err := proto.DefineDataProperty(c.method, fn, true, false, true); err != nil {
			return err
		}
	}
	return nil
}

// superMethod is super[name] of a method of class cls: name of the prototype cls.prototype inherits.
func (m *cpMod) superMethod(x *goutil.Run, line, col int, cls, this js.Value, name string) js.Value {
	return x.Do(line, col, func() (js.Value, error) {
		proto, err := cls.Get("prototype")
		if err != nil {
			return js.Value{}, err
		}
		home, err := proto.Prototype()
		if err != nil || home.IsNull() {
			return js.Value{}, err
		}
		return m.r.Call(m.reflectGet, js.Value{}, home, m.l.Key(name), this)
	})
}

// writeHostObjectFn is ChildProcessSerializer's _writeHostObject(object).
func (m *cpMod) writeHostObjectFn(c js.FunctionCall) (js.Value, error) {
	this, object := c.This, c.Argument(0)
	return m.run(m.fs, "_writeHostObject", 30, 9, this, js.Value{}, func(x *goutil.Run) js.Value {
		if object.IsArrayBufferView() {
			x.Invoke(31, 12, this, "writeUint32", "this.writeUint32", x.Number(0))
			super := m.superMethod(x, 32, 20, m.cpSerializer, this, "_writeHostObject")
			return x.CallFn(32, 20, super, this, "(intermediate value)._writeHostObject", object)
		}
		x.Invoke(34, 10, this, "writeUint32", "this.writeUint32", x.Number(1))
		write := x.Get(35, 10, this, "writeValue")
		copied := x.New(emptyLit)
		x.Do(35, 23, func() (js.Value, error) { return js.Value{}, copied.CopyDataProperties(object) })
		x.CallFn(35, 10, write, this, "this.writeValue", copied)
		return js.Value{}
	})
}

// readHostObjectFn is ChildProcessDeserializer's _readHostObject().
func (m *cpMod) readHostObjectFn(c js.FunctionCall) (js.Value, error) {
	this := c.This
	return m.run(m.fs, "_readHostObject", 41, 22, this, js.Value{}, func(x *goutil.Run) js.Value {
		tag := x.Invoke(41, 22, this, "readUint32", "this.readUint32")
		if x.Err != nil {
			return js.Value{}
		}
		if goutil.IsNumber(tag, 0) {
			super := m.superMethod(x, 43, 20, m.cpDeserializer, this, "_readHostObject")
			return x.CallFn(43, 20, super, this, "(intermediate value)._readHostObject")
		}
		m.assert(x, 45, 5, goutil.IsNumber(tag, 1))
		return x.Invoke(46, 17, this, "readValue", "this.readValue")
	})
}

// advancedInit is advanced.initMessageChannel(channel).
func (m *cpMod) advancedInit(c js.FunctionCall) (js.Value, error) {
	channel := c.Argument(0)
	return m.run(m.fs, "initMessageChannel", 56, 29, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.SetK(56, 29, channel, m.kMessageBuffer, x.Array())
		x.SetK(57, 33, channel, m.kMessageBufferSize, x.Number(0))
		x.Set(58, 23, channel, "buffering", x.Bool(false))
		return js.Value{}
	})
}

// jsonInit is json.initMessageChannel(channel).
func (m *cpMod) jsonInit(c js.FunctionCall) (js.Value, error) {
	channel := c.Argument(0)
	return m.run(m.fs, "initMessageChannel", 138, 26, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		x.SetK(138, 26, channel, m.kJSONBuffer, x.Str(""))
		x.SetK(139, 29, channel, m.kStringDecoder, js.Value{})
		return js.Value{}
	})
}

// advancedWrite is advanced.writeChannelMessage(channel, req, message, handle).
func (m *cpMod) advancedWrite(c js.FunctionCall) (js.Value, error) {
	channel, req, message, handle := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	return m.run(m.fs, "writeChannelMessage", 110, 17, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		ser := x.Construct(110, 17, m.cpSerializer)
		writeRaw := x.Get(112, 9, ser, "writeRawBytes")
		x.CallFn(112, 9, writeRaw, ser, "ser.writeRawBytes", x.Invoke(112, 30, m.buffer, "allocUnsafe", "Buffer.allocUnsafe", x.Number(4)))
		x.Invoke(113, 9, ser, "writeHeader", "ser.writeHeader")
		x.Invoke(114, 9, ser, "writeValue", "ser.writeValue", message)
		msg := x.Invoke(116, 35, ser, "releaseBuffer", "ser.releaseBuffer")
		n := x.Sub(117, 62, x.Get(117, 55, msg, "length"), x.Number(4))
		if x.Err != nil {
			return js.Value{}
		}
		set := x.Get(119, 23, msg, "set")
		l := toInt32(num(n))
		header := x.Array(x.Number(float64(l>>24&0xff)), x.Number(float64(l>>16&0xff)), x.Number(float64(l>>8&0xff)), x.Number(float64(l&0xff)))
		x.CallFn(119, 23, set, msg, "serializedMessage.set", header, x.Number(0))
		result := x.Invoke(126, 28, channel, "writeBuffer", "channel.writeBuffer", req, msg, handle)
		if x.Err != nil {
			return js.Value{}
		}
		async, err := streambase.LastWriteWasAsync(m.r)
		x.Fail(err)
		if async {
			x.Set(130, 18, req, "buffer", msg)
		}
		return result
	})
}

// jsonWrite is json.writeChannelMessage(channel, req, message, handle).
func (m *cpMod) jsonWrite(c js.FunctionCall) (js.Value, error) {
	channel, req, message, handle := c.Argument(0), c.Argument(1), c.Argument(2), c.Argument(3)
	return m.run(m.fs, "writeChannelMessage", 164, 20, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		s := x.Add(164, 43, x.Prim(164, 20, m.jsonStringify, message), x.Str("\n"))
		return x.Invoke(165, 20, channel, "writeUtf8String", "channel.writeUtf8String", req, s, handle)
	})
}

// makeParseGenerators makes the formats' parseChannelMessages, generator functions whose
// generators are Go machines: of prototype parseChannelMessages.prototype, which inherits next,
// return and throw from an object standing for %GeneratorPrototype% as an intrinsic generator's
// methods do, and that from %GeneratorPrototype% itself.
func (m *cpMod) makeParseGenerators() error {
	r := m.r
	genFuncProto, err := r.Intrinsic("GeneratorFunctionPrototype")
	if err != nil {
		return err
	}
	genProtoIntrinsic, err := r.Intrinsic("GeneratorPrototype")
	if err != nil {
		return err
	}
	genProto, err := r.NewObjectWithPrototype(genProtoIntrinsic)
	if err != nil {
		return err
	}
	for i, name := range []string{"next", "return", "throw"} {
		kind, name, site := i, name, r.FrameSite(name, "", 0, 0)
		fn, err := r.NewLentMethod(name, 1, func(c js.FunctionCall) (out js.Value, err error) {
			return out, r.InFrame(site, c.This, func() (err error) {
				out, err = m.genRequest(c.This, kind, name, c.Argument(0))
				return err
			})
		})
		if err != nil {
			return err
		}
		if err := genProto.DefineDataProperty(name, fn, true, false, true); err != nil {
			return err
		}
	}
	brand, err := r.NewObject()
	if err := keepValue(&m.genBrand, brand, err); err != nil {
		return err
	}
	for _, g := range []struct {
		fn, proto *js.Value
		advanced  float64
	}{{&m.parseJSON, &m.parseJSONProto, 0}, {&m.parseAdvanced, &m.parseAdvancedProto, 1}} {
		advanced, protoOut := g.advanced, g.proto
		f, err := r.NewScopedMethod("parseChannelMessages", 2, func(c js.FunctionCall) (js.Value, error) {
			return m.newParseGenerator(*protoOut, advanced, c.Argument(0), c.Argument(1))
		})
		if err := keepValue(g.fn, f, err); err != nil {
			return err
		}
		if err := f.SetPrototype(genFuncProto); err != nil {
			return err
		}
		proto, err := r.NewObjectWithPrototype(genProto)
		if err != nil {
			return err
		}
		if err := r.SetClassName(proto, "parseChannelMessages"); err != nil {
			return err
		}
		*g.proto = proto.Keep()
		if err := f.DefineDataProperty("prototype", proto, true, false, false); err != nil {
			return err
		}
	}
	return nil
}

// newParseGenerator is parseChannelMessages(channel, readData): a generator suspended at its start.
func (m *cpMod) newParseGenerator(proto js.Value, advanced float64, channel, readData js.Value) (js.Value, error) {
	g, err := m.r.NewObjectWithPrototype(proto)
	if err != nil {
		return js.Value{}, err
	}
	if err := g.SetInternalFieldCount(pgFields); err != nil {
		return js.Value{}, err
	}
	for _, f := range []struct {
		i int
		v js.Value
	}{{pgBrand, m.genBrand}, {pgChannel, channel}, {pgReadData, readData}} {
		if err := g.SetInternalField(f.i, f.v); err != nil {
			return js.Value{}, err
		}
	}
	g.SetInternalFieldNumber(pgAdvanced, advanced)
	return g, g.SetInternalFieldNumber(pgState, genStart)
}

// toInt32 is ToInt32(f).
func toInt32(f float64) int32 {
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return int32(uint32(int64(math.Mod(math.Trunc(f), 1<<32))))
}

func field(g js.Value, i int) js.Value {
	v, _ := g.GetInternalField(i)
	return v
}

func intField(g js.Value, i int) int {
	f, _ := g.GetInternalFieldNumber(i)
	return int(f)
}

// genRequest is %GeneratorPrototype%'s next, return or throw on g with v.
func (m *cpMod) genRequest(g js.Value, kind int, name string, v js.Value) (js.Value, error) {
	r := m.r
	if !g.IsObject() || g.InternalFieldCount() != pgFields || !field(g, pgBrand).StrictEquals(m.genBrand) {
		return js.Value{}, r.ThrowTypeError("Method [Generator].prototype.%s called on incompatible receiver %s", name, r.NoSideEffectsToString(g))
	}
	state := intField(g, pgState)
	if state == genRunning {
		return js.Value{}, r.ThrowTypeError("Generator is already running")
	}
	switch kind {
	case reqReturn:
		g.SetInternalFieldNumber(pgState, genDone)
		return r.NewIterResult(v, true)
	case reqThrow:
		g.SetInternalFieldNumber(pgState, genDone)
		return js.Value{}, r.Throw(v)
	}
	if state == genDone {
		return r.NewIterResult(js.Value{}, true)
	}
	g.SetInternalFieldNumber(pgState, genRunning)
	step := m.jsonStep
	if intField(g, pgAdvanced) == 1 {
		step = m.advancedStep
	}
	var done bool
	out, err := m.run(m.fs, "parseChannelMessages", 62, 18, js.Value{}, js.Value{}, func(x *goutil.Run) js.Value {
		var v js.Value
		v, done = step(x, g, state == genStart)
		return v
	})
	if err != nil || done {
		g.SetInternalFieldNumber(pgState, genDone)
		if err != nil {
			return js.Value{}, err
		}
		return r.NewIterResult(js.Value{}, true)
	}
	g.SetInternalFieldNumber(pgState, genSuspended)
	return r.NewIterResult(out, false)
}

// jsonStep runs json.parseChannelMessages from its start or its yield to the next yield: the value
// yielded, or done at its end.
func (m *cpMod) jsonStep(x *goutil.Run, g js.Value, start bool) (js.Value, bool) {
	channel := field(g, pgChannel)
	var i int
	if start {
		readData := field(g, pgReadData)
		if goutil.IsNumber(x.Get(143, 18, readData, "length"), 0) || x.Err != nil {
			return js.Value{}, true
		}
		dec := x.GetK(145, 16, channel, m.kStringDecoder)
		if x.Err == nil && dec.IsUndefined() {
			d, err := m.r.NewHostObject(x.Null(), &jsonDecoder{st: stringdecoder.UTF8State()})
			x.Fail(err)
			x.SetK(146, 31, channel, m.kStringDecoder, d)
		}
		dec = x.GetK(148, 35, channel, m.kStringDecoder)
		if x.Err != nil {
			return js.Value{}, true
		}
		var text js.Value
		if d, ok := m.r.HostData(dec); ok {
			b, _ := m.r.Bytes(readData)
			text = x.Do(148, 52, func() (js.Value, error) { return stringdecoder.Decode(m.r, &d.(*jsonDecoder).st, b) })
		} else {
			text = x.Invoke(148, 52, dec, "write", "channel[kStringDecoder].write", readData)
		}
		chunks := x.Prim(148, 7, m.split, text, x.Str("\n"))
		n := x.Sub(149, 45, x.Get(149, 38, chunks, "length"), x.Number(1))
		incomplete := x.GetK(151, 35, chunks, n)
		if x.Err != nil {
			return js.Value{}, true
		}
		if goutil.IsNumber(n, 0) {
			buffered := x.GetK(153, 14, channel, m.kJSONBuffer)
			x.SetK(153, 28, channel, m.kJSONBuffer, x.Add(153, 28, buffered, incomplete))
			m.jsonBuffering(x, channel)
			return js.Value{}, true
		}
		first := x.Add(155, 40, x.GetK(155, 26, channel, m.kJSONBuffer), x.GetK(155, 48, chunks, x.Number(0)))
		x.SetK(155, 17, chunks, x.Number(0), first)
		x.Fail(g.SetInternalField(pgChunks, chunks))
		x.Fail(g.SetInternalField(pgIncomplete, incomplete))
		x.Fail(g.SetInternalField(pgN, n))
	} else {
		i = intField(g, pgI) + 1
	}
	if x.Err != nil {
		return js.Value{}, true
	}
	if x.Lt(156, 25, x.Number(float64(i)), field(g, pgN)) {
		g.SetInternalFieldNumber(pgI, float64(i))
		v := x.Prim(157, 15, m.jsonParse, x.GetK(157, 31, field(g, pgChunks), x.Number(float64(i))))
		return v, x.Err != nil
	}
	x.SetK(158, 28, channel, m.kJSONBuffer, field(g, pgIncomplete))
	m.jsonBuffering(x, channel)
	return js.Value{}, true
}

// jsonBuffering is channel.buffering = channel[kJSONBuffer].length !== 0.
func (m *cpMod) jsonBuffering(x *goutil.Run, channel js.Value) {
	n := x.Get(160, 46, x.GetK(160, 32, channel, m.kJSONBuffer), "length")
	x.Set(160, 23, channel, "buffering", x.Bool(!goutil.IsNumber(n, 0)))
}

// advancedStep runs advanced.parseChannelMessages from its start or its yield to the next yield.
func (m *cpMod) advancedStep(x *goutil.Run, g js.Value, start bool) (js.Value, bool) {
	channel := field(g, pgChannel)
	var head js.Value
	if start {
		readData := field(g, pgReadData)
		if goutil.IsNumber(x.Get(62, 18, readData, "length"), 0) || x.Err != nil {
			return js.Value{}, true
		}
		if x.GetK(64, 16, channel, m.kMessageBufferSize).ToBoolean() &&
			x.Lt(64, 74, x.Get(64, 67, x.GetK(64, 63, x.GetK(64, 47, channel, m.kMessageBuffer), x.Number(0)), "length"), x.Number(4)) {
			list := x.GetK(66, 14, channel, m.kMessageBuffer)
			concat := x.Get(66, 43, m.buffer, "concat")
			parts := x.Array(x.GetK(66, 58, x.GetK(66, 50, channel, m.kMessageBuffer), x.Number(0)), readData)
			x.SetK(66, 34, list, x.Number(0), x.CallFn(66, 43, concat, m.buffer, "Buffer.concat", parts))
		} else {
			x.Push(68, 7, x.GetK(68, 33, channel, m.kMessageBuffer), readData)
		}
		size := x.GetK(70, 12, channel, m.kMessageBufferSize)
		x.SetK(70, 33, channel, m.kMessageBufferSize, x.Add(70, 33, size, x.Get(70, 45, readData, "length")))
		head = x.GetK(73, 52, x.GetK(73, 36, channel, m.kMessageBuffer), x.Number(0))
	} else {
		head = field(g, pgChunks)
	}
	for x.Err == nil && x.Ge(74, 37, x.Get(74, 30, head, "length"), x.Number(4)) {
		var b [4]int32
		for i := range b {
			b[i] = toInt32(x.Num(78+i, 26, x.GetK(78+i, 26, head, x.Number(float64(i)))))
		}
		full := x.Number(float64(b[0]<<24|b[1]<<16|b[2]<<8|b[3]) + 4)
		if x.Lt(84, 39, x.GetK(84, 18, channel, m.kMessageBufferSize), full) {
			break
		}
		var whole js.Value
		if goutil.IsNumber(x.Get(86, 58, x.GetK(86, 41, channel, m.kMessageBuffer), "length"), 1) {
			whole = x.GetK(87, 32, x.GetK(87, 16, channel, m.kMessageBuffer), x.Number(0))
		} else {
			concat := x.Get(88, 16, m.buffer, "concat")
			list, size := x.GetK(89, 18, channel, m.kMessageBuffer), x.GetK(90, 18, channel, m.kMessageBufferSize)
			whole = x.CallFn(88, 16, concat, m.buffer, "Buffer.concat", list, size)
		}
		des := x.Construct(93, 28, m.cpDeserializer, x.Prim(94, 9, m.subarray, whole, x.Number(4), full))
		head = x.Prim(97, 27, m.subarray, whole, full)
		x.SetK(98, 35, channel, m.kMessageBufferSize, x.Get(98, 55, head, "length"))
		list := x.Array()
		if !goutil.IsNumber(x.GetK(100, 16, channel, m.kMessageBufferSize), 0) {
			list = x.Array(head)
		}
		x.SetK(99, 31, channel, m.kMessageBuffer, list)
		x.Invoke(102, 20, des, "readHeader", "deserializer.readHeader")
		v := x.Invoke(103, 26, des, "readValue", "deserializer.readValue")
		if x.Err != nil {
			return js.Value{}, true
		}
		x.Fail(g.SetInternalField(pgChunks, head))
		return v, false
	}
	if x.Err == nil {
		x.Set(106, 23, channel, "buffering", x.Bool(x.Gt(106, 53, x.GetK(106, 32, channel, m.kMessageBufferSize), x.Number(0))))
	}
	return js.Value{}, true
}
