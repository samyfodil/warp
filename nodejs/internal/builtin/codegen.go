package builtin

import (
	"errors"

	"github.com/samyfodil/warp/js"
)

// codeGen is node's ModifyCodeGenerationFromStrings (src/api/environment.cc), the callback the
// engine asks whether a context may compile a string, or what to make of another value eval was
// given. It allows what the context's own setting allows (a vm context's codeGeneration.strings;
// every other context allows it) and, while source maps are on, first hands the source to the
// lib's maybeCacheGeneratedSourceMap, ignoring what that throws.
//
// node turns the engine's flag off on every context, so that the engine always asks the callback.
// Here a context's flag is its own setting while source maps are off, which decides as the callback
// would without a call, and off on every context while they are on; the callback is installed once
// a context disallows code generation or source maps come on, and it decides from then on.
//
// The main context allows code generation unless the engine's --disallow-code-generation-from-strings
// is on, which node's InitializeContextRuntime reads off the engine's flag.
type codeGen struct {
	r              *js.Runtime
	main           js.Value
	mainDisallowed bool
	installed      bool
	on             bool        // source maps are on: every context's flag is off
	allowing       []js.Global // the vm contexts that allow code generation, weakly
	live           int         // len(allowing) when it was last pruned
}

// codeGenDisallowed marks the global of a context whose setting disallows code generation from
// strings (node's ContextEmbedderIndex::kAllowCodeGenFromStrings).
var codeGenDisallowed = js.NewPrivate("allowCodeGenFromStrings")

type codeGenKey struct{}

// codeGenOf is r's codeGen, made with the builtin state, while the main context is the current one.
func codeGenOf(r *js.Runtime) (*codeGen, error) {
	if c, ok := r.Data(codeGenKey{}).(*codeGen); ok {
		return c, nil
	}
	g, err := r.GlobalObject()
	if err != nil {
		return nil, err
	}
	c := &codeGen{r: r, main: g.Keep()}
	r.SetData(codeGenKey{}, c)
	if off, _ := RuntimeOptions(r).EngineFlag("disallow-code-generation-from-strings").(bool); off {
		c.mainDisallowed = true
		c.install()
		if err := g.SetPrivate(codeGenDisallowed, r.Bool(true)); err != nil {
			return nil, err
		}
		if err := r.AllowCodeGenerationFromStrings(g, false); err != nil {
			return nil, err
		}
	}
	return c, nil
}

func (c *codeGen) install() {
	if !c.installed {
		c.installed = true
		c.r.SetModifyCodeGenerationFromStringsCallback(c.modify)
	}
}

func (c *codeGen) modify(context, source js.Value, _ bool) (js.ModifyCodeGenerationFromStringsResult, error) {
	r := c.r
	if h := ErrorHooksOf(r); h.SourceMapsEnabled && h.MaybeCacheGeneratedSourceMap.IsFunction() {
		var err error
		if h.MaybeCacheGeneratedSourceMapGo != nil {
			err = h.MaybeCacheGeneratedSourceMapGo(source)
		} else {
			_, err = r.Call(h.MaybeCacheGeneratedSourceMap, context, source)
		}
		var ex *js.Exception
		if err != nil && !errors.As(err, &ex) {
			return js.ModifyCodeGenerationFromStringsResult{}, err
		}
	}
	v, err := context.GetPrivate(codeGenDisallowed)
	if err != nil {
		return js.ModifyCodeGenerationFromStringsResult{}, err
	}
	return js.ModifyCodeGenerationFromStringsResult{CodegenAllowed: !v.ToBoolean()}, nil
}

// contextCodeGeneration sets up a new vm context, whose global is global, to allow code generation
// from strings or not.
func contextCodeGeneration(r *js.Runtime, global js.Value, allow bool) error {
	c, err := codeGenOf(r)
	if err != nil {
		return err
	}
	if !allow {
		c.install()
		if err := global.SetPrivate(codeGenDisallowed, r.Bool(true)); err != nil {
			return err
		}
		return r.AllowCodeGenerationFromStrings(global, false)
	}
	g, err := r.NewGlobal(global)
	if err != nil {
		return err
	}
	g.SetWeak()
	if len(c.allowing) >= 2*c.live+8 {
		c.prune()
	}
	c.allowing = append(c.allowing, g)
	if c.on {
		return r.AllowCodeGenerationFromStrings(global, false)
	}
	return nil
}

// prune drops the contexts the collector took.
func (c *codeGen) prune() {
	live := c.allowing[:0]
	for _, g := range c.allowing {
		if _, ok := g.Value(); ok {
			live = append(live, g)
		} else {
			g.Reset()
		}
	}
	clear(c.allowing[len(live):])
	c.allowing, c.live = live, len(live)
}

// setSourceMaps turns source maps on or off for the callback: on, every context that allows code
// generation from strings has the engine ask the callback.
func (c *codeGen) setSourceMaps(on bool) error {
	if on == c.on {
		return nil
	}
	c.on = on
	if on {
		c.install()
	}
	c.prune()
	if err := c.r.AllowCodeGenerationFromStrings(c.main, !on && !c.mainDisallowed); err != nil {
		return err
	}
	for _, g := range c.allowing {
		if v, ok := g.Value(); ok {
			if err := c.r.AllowCodeGenerationFromStrings(v, !on); err != nil {
				return err
			}
		}
	}
	return nil
}
