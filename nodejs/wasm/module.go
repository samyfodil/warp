package wasm

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/wazy"
	"github.com/samyfodil/wazy/binary"
)

// module is a WebAssembly.Module's Go data: wazy's compiled module and its decoded sections (for
// the import and export descriptors, the custom sections and the import types linking needs), and
// its bytes, which another runtime a message carries it to compiles.
type module struct {
	compiled wazy.CompiledModule
	decoded  *binary.Module
	wire     []byte
	owner    *state
}

func (*module) IsWasmModule() bool { return true }

// Clone is the module a message carries (V8's WasmModuleObject::FromCompiledModule): in its own
// runtime another Module over the same compiled module, in another the same bytes compiled there.
func (m *module) Clone(r *js.Runtime) (js.Value, error) {
	s, err := get(r)
	if err != nil {
		return js.Value{}, err
	}
	c := m
	if s != m.owner {
		if c, err = s.main.compileBytes(m.wire); err != nil {
			return js.Value{}, err
		}
	}
	return s.main.moduleObject(c, s.main.module.proto)
}

// compileBytes compiles a module; it runs off the loop for compile and instantiate.
func (s *realm) compileBytes(b []byte) (*module, error) {
	if err := checkHeader(b); err != nil {
		return nil, err
	}
	decoded, err := binary.Decode(b, features)
	if err != nil {
		return nil, err
	}
	compiled, err := s.rt.CompileModule(s.ctx, b)
	if err != nil {
		return nil, err
	}
	return &module{compiled: compiled, decoded: decoded, wire: b, owner: s.state}, nil
}

// checkHeader reports a bad preamble in V8's words.
func checkHeader(b []byte) error {
	if len(b) == 0 {
		return errors.New("BufferSource argument is empty")
	}
	for _, f := range []struct {
		name string
		want []byte
		at   int
	}{{"magic word", []byte{0, 0x61, 0x73, 0x6d}, 0}, {"version", []byte{1, 0, 0, 0}, 4}} {
		if len(b) < f.at+4 {
			return fmt.Errorf("expected 4 bytes, fell off end @+%d", f.at)
		}
		if got := b[f.at : f.at+4]; !bytes.Equal(got, f.want) {
			return fmt.Errorf("expected %s % x, found % x @+%d", f.name, f.want, got, f.at)
		}
	}
	return nil
}

func (s *realm) moduleObject(m *module, proto js.Value) (js.Value, error) {
	s.rememberTypes(m.decoded)
	return s.r.NewHostObject(proto, m)
}

func (s *realm) moduleOf(v js.Value) (*module, bool) {
	d, _ := s.r.HostData(v)
	m, ok := d.(*module)
	return m, ok
}

func (s *realm) newModule(call js.FunctionCall) (js.Value, error) {
	if err := s.codegenRefused("WebAssembly.Module()"); err != nil {
		return js.Value{}, err
	}
	b, ok := s.bytesOf(call.Argument(0))
	if !ok {
		return js.Value{}, s.typeError("WebAssembly.Module()", "Argument 0 must be a buffer source")
	}
	m, err := s.compileBytes(b)
	if err != nil {
		return js.Value{}, s.throwNew(s.compileError, "WebAssembly.Module(): "+wazyMessage(err))
	}
	s.rememberTypes(m.decoded)
	return js.Value{}, s.r.SetHostData(call.This, m)
}

var externKinds = map[byte]string{externFunc: "function", externTable: "table", externMemory: "memory", externGlobal: "global", externTag: "tag"}

func (s *realm) defineModuleStatics() error {
	ctor := s.module.ctor
	arg := func(call js.FunctionCall, api string) (*module, error) {
		m, ok := s.moduleOf(call.Argument(0))
		if !ok {
			return nil, s.typeError(api, "Argument 0 must be a WebAssembly.Module")
		}
		return m, nil
	}
	descriptors := func(list []js.Value) (js.Value, error) { return s.r.NewArray(list...) }
	if err := s.method(ctor, "exports", 1, func(call js.FunctionCall) (js.Value, error) {
		m, err := arg(call, "WebAssembly.Module.exports()")
		if err != nil {
			return js.Value{}, err
		}
		var out []js.Value
		for _, e := range m.decoded.ExportSection {
			o, err := s.object("name", e.Name, "kind", externKinds[byte(e.Type)])
			if err != nil {
				return js.Value{}, err
			}
			out = append(out, o)
		}
		return descriptors(out)
	}); err != nil {
		return err
	}
	if err := s.method(ctor, "imports", 1, func(call js.FunctionCall) (js.Value, error) {
		m, err := arg(call, "WebAssembly.Module.imports()")
		if err != nil {
			return js.Value{}, err
		}
		var out []js.Value
		for _, i := range m.decoded.ImportSection {
			o, err := s.object("module", i.Module, "name", i.Name, "kind", externKinds[byte(i.Type)])
			if err != nil {
				return js.Value{}, err
			}
			out = append(out, o)
		}
		return descriptors(out)
	}); err != nil {
		return err
	}
	return s.method(ctor, "customSections", 2, func(call js.FunctionCall) (js.Value, error) {
		m, err := arg(call, "WebAssembly.Module.customSections()")
		if err != nil {
			return js.Value{}, err
		}
		if call.Argument(1).IsUndefined() {
			return js.Value{}, s.typeError("WebAssembly.Module.customSections()", "Argument 1 is required")
		}
		name, err := call.Argument(1).ToString()
		if err != nil {
			return js.Value{}, err
		}
		var out []js.Value
		for _, c := range m.decoded.CustomSections {
			if c.Name != name {
				continue
			}
			ab, err := s.r.NewArrayBuffer(append([]byte(nil), c.Data...))
			if err != nil {
				return js.Value{}, err
			}
			out = append(out, ab)
		}
		return descriptors(out)
	})
}

func (s *realm) object(props ...any) (js.Value, error) {
	o, err := s.r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i+1 < len(props); i += 2 {
		if err := o.Set(props[i].(string), props[i+1]); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}
