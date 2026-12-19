package util

import (
	"slices"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// internal/options: the options binding's values, info and embedder options, each read once (the
// values again after refreshOptions), the JSON schema of a config file's nodeOptions, and the
// warning NODE_TLS_REJECT_UNAUTHORIZED=0 gives, once.
func init() { builtin.RegisterInternal("internal/options", loadOptions) }

type optionsLib struct {
	r                                        *js.Runtime
	l                                        *goutil.Lib
	f                                        *goutil.Frames
	getValues, getInfo, getEmbedder, process js.Value
	values, info, embedder                   js.Value // kept once read
	warned                                   bool
}

func loadOptions(r *js.Runtime, module js.Value) error {
	o := &optionsLib{r: r, l: goutil.NewLib(r), f: goutil.NewFrames(r, "node:internal/options")}
	if err := builtin.Take(r, o.l,
		builtin.Bind("options", &o.getValues, "getCLIOptionsValues"),
		builtin.Bind("options", &o.getInfo, "getCLIOptionsInfo"),
		builtin.Bind("options", &o.getEmbedder, "getEmbedderOptions"),
		builtin.Imp("process", &o.process),
	); err != nil {
		return err
	}
	var info, get, allow, embedder, schema, refresh js.Value
	if err := o.l.Functions(
		goutil.Declare(&info, "getCLIOptionsInfoFromBinding", 0, func(js.FunctionCall) (js.Value, error) {
			return o.once(&o.info, o.getInfo)
		}),
		goutil.Declare(&get, "getOptionValue", 1, o.getOptionValueJS),
		goutil.Declare(&allow, "getAllowUnauthorized", 0, o.getAllowUnauthorizedJS),
		goutil.Declare(&embedder, "getEmbedderOptions", 0, func(js.FunctionCall) (js.Value, error) {
			return o.once(&o.embedder, o.getEmbedder)
		}),
		goutil.Declare(&schema, "generateConfigJsonSchema", 0, o.generateConfigJsonSchemaJS),
		goutil.Declare(&refresh, "refreshOptions", 0, func(js.FunctionCall) (js.Value, error) {
			o.values = js.Value{}
			return js.Value{}, nil
		}),
	); err != nil {
		return err
	}
	exports, err := o.l.Scope("getCLIOptionsInfo", info, "getOptionValue", get, "getAllowUnauthorized", allow,
		"getEmbedderOptions", embedder, "generateConfigJsonSchema", schema, "refreshOptions", refresh)
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}

// once is *v ??= read().
func (o *optionsLib) once(v *js.Value, read js.Value) (js.Value, error) {
	if !v.IsNullish() {
		return *v, nil
	}
	got, err := o.r.Call(read, js.Value{})
	if err != nil {
		return js.Value{}, err
	}
	*v = got.Keep()
	return *v, nil
}

func (o *optionsLib) getOptionValueJS(c js.FunctionCall) (js.Value, error) {
	values, err := o.once(&o.values, o.getValues)
	if err != nil {
		return js.Value{}, err
	}
	name := c.Argument(0)
	if name.IsString() {
		return goutil.Get(o.r, values, name)
	}
	return o.l.In(o.f, "getOptionValue", 92, 36, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		return x.GetK(92, 36, values, name)
	})
}

func (o *optionsLib) getAllowUnauthorizedJS(c js.FunctionCall) (js.Value, error) {
	return o.l.In(o.f, "getAllowUnauthorized", 96, 29, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		v := x.Get(96, 41, x.Get(96, 37, o.process, "env"), "NODE_TLS_REJECT_UNAUTHORIZED")
		allow := v.IsString() && v.String() == "0"
		if allow && !o.warned {
			o.warned = true
			x.Invoke(100, 13, o.process, "emitWarning", "process.emitWarning", x.Str("Setting the "+
				"NODE_TLS_REJECT_UNAUTHORIZED environment variable to '0' makes TLS connections and HTTPS "+
				"requests insecure by disabling certificate verification."))
		}
		return x.Bool(allow)
	})
}

// generateConfigJsonSchemaJS is the schema of a config file: its nodeOptions, by name without the
// leading --, sorted, each of its type, and an array option a string or a list of them.
func (o *optionsLib) generateConfigJsonSchemaJS(c js.FunctionCall) (js.Value, error) {
	return o.l.In(o.f, "generateConfigJsonSchema", 41, 15, c.This, js.Value{}, func(x *goutil.Run) js.Value {
		null := x.Null()
		obj := func(proto js.Value, kv ...any) js.Value {
			return x.Do(41, 15, func() (js.Value, error) { return o.object(proto, kv...) })
		}
		types := map[string]string{}
		var names []string
		for _, e := range builtin.EnvOptionsInputType() {
			name := strings.Replace(e[0], "--", "", 1)
			if _, ok := types[name]; !ok {
				names = append(names, name)
			}
			types[name] = e[1]
		}
		slices.Sort(names)
		props := make([]any, 0, 2*len(names))
		for _, name := range names {
			var v js.Value
			if t := types[name]; t == "array" {
				items := obj(null, "type", x.Str("string"), "minItems", x.Number(1))
				v = obj(null, "oneOf", x.Array(obj(null, "type", x.Str("string")),
					obj(null, "items", items, "type", x.Str("array"))))
			} else {
				v = obj(null, "type", x.Str(t))
			}
			props = append(props, name, v)
		}
		nodeOptions := obj(null, "additionalProperties", x.Bool(false), "properties", obj(js.Value{}, props...),
			"type", x.Str("object"))
		return obj(null, "$schema", x.Str("https://json-schema.org/draft/2020-12/schema"),
			"additionalProperties", x.Bool(false), "properties", obj(null, "nodeOptions", nodeOptions),
			"type", x.Str("object"))
	})
}

// object is an object literal of proto (the zero Value for Object.prototype) with keys and values
// in pairs.
func (o *optionsLib) object(proto js.Value, kv ...any) (js.Value, error) {
	keys, values := make([]js.PropKey, 0, len(kv)/2), make([]js.Value, 0, len(kv)/2)
	for i := 0; i < len(kv); i += 2 {
		k, err := o.r.PropKey(kv[i].(string))
		if err != nil {
			return js.Value{}, err
		}
		keys, values = append(keys, k), append(values, kv[i+1].(js.Value))
	}
	return o.r.NewObjectWith(proto, keys, values)
}
