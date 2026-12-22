package builtin

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
)

// internalBinding('options') (src/node_options.cc): node's command-line options for node's own
// lib/internal/options.js. The table is node's (nodeoptions.json, which nodeoptions.gen.js writes
// from the node release this layer ports): the defaults, save warpDefaults, which a Runtime's
// Options (cliargs.go) set as node's command line, NODE_OPTIONS or a Worker's execArgv give them.

type nodeOptions struct {
	Values       optionValues  `json:"values"`
	Options      []optionEntry `json:"options"`
	Aliases      [][2]any      `json:"aliases"`
	EnvInputType [][2]string   `json:"envInputType"`

	info    map[string]optionInfo // the options by name
	aliases map[string][]string   // each alias's expansion
}

// optionEntry is an option and its info, a [name, info] pair in the table.
type optionEntry struct {
	name string
	info optionInfo
}

// optionInfo is an option's info, its fields in node's order.
type optionInfo struct {
	HelpText       string `json:"helpText" js:"helpText"`
	EnvVarSettings int    `json:"envVarSettings" js:"envVarSettings"`
	Type           int    `json:"type" js:"type"`
	DefaultIsTrue  bool   `json:"defaultIsTrue" js:"defaultIsTrue"`
}

func (e *optionEntry) UnmarshalJSON(b []byte) error {
	var pair [2]json.RawMessage
	if err := json.Unmarshal(b, &pair); err != nil {
		return err
	}
	if err := json.Unmarshal(pair[0], &e.name); err != nil {
		return err
	}
	return json.Unmarshal(pair[1], &e.info)
}

// optionValues is the table's option values, and their names in its (node's) order.
type optionValues struct {
	names []string
	m     map[string]any
}

func (v *optionValues) UnmarshalJSON(b []byte) error {
	if err := json.Unmarshal(b, &v.m); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	if _, err := dec.Token(); err != nil {
		return err
	}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return err
		}
		v.names = append(v.names, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			return err
		}
	}
	return nil
}

// warpDefaults are the options whose default warp sets otherwise than node 23.11.1 does.
var warpDefaults = map[string]any{
	// node 24's default: AsyncLocalStorage rides the engine's continuation-preserved data.
	"--experimental-async-context-frame": true,
}

func init() {
	RegisterBinding("options", optionsBinding)
}

// optionTable is node's option table with warp's defaults, a list its []string and a host and port
// its HostPort.
var optionTable = sync.OnceValues(func() (*nodeOptions, error) {
	table := &nodeOptions{info: map[string]optionInfo{}, aliases: map[string][]string{}}
	if err := json.Unmarshal(nodeOptionsJSON, table); err != nil {
		return nil, err
	}
	for k, v := range warpDefaults {
		table.Values.m[k] = v
	}
	for k, v := range table.Values.m {
		switch v := v.(type) {
		case []any:
			list := make([]string, len(v))
			for i, s := range v {
				list[i], _ = s.(string)
			}
			table.Values.m[k] = list
		case map[string]any:
			host, _ := v["host"].(string)
			port, _ := v["port"].(float64)
			table.Values.m[k] = HostPort{host, int(port)}
		}
	}
	for _, o := range table.Options {
		table.info[o.name] = o.info
	}
	for _, a := range table.Aliases {
		from, _ := a[0].(string)
		to, _ := a[1].([]any)
		exp := make([]string, len(to))
		for i, s := range to {
			exp[i], _ = s.(string)
		}
		table.aliases[from] = exp
	}
	return table, nil
})

// OptionValue is lib/internal/options.js's getOptionValue(name) for Go modules, r's: a bool,
// float64, string, []string or HostPort, nil for an option node does not have.
func OptionValue(r *js.Runtime, name string) any { return RuntimeOptions(r).Value(name) }

// OptionBool is a boolean option's value.
func OptionBool(r *js.Runtime, name string) bool {
	b, _ := OptionValue(r, name).(bool)
	return b
}

// OptionString is a string option's value.
func OptionString(r *js.Runtime, name string) string {
	s, _ := OptionValue(r, name).(string)
	return s
}

// OptionList is a list option's value.
func OptionList(r *js.Runtime, name string) []string {
	l, _ := OptionValue(r, name).([]string)
	return l
}

// OptionJS is getOptionValue(name) as JavaScript has it.
func OptionJS(r *js.Runtime, name string) (js.Value, error) { return optionJS(r, OptionValue(r, name)) }

// EnvOptionsInputType is getEnvOptionsInputType's entries: each option a config file's nodeOptions
// may set, with its JSON type.
func EnvOptionsInputType() [][2]string {
	table, err := optionTable()
	if err != nil {
		return nil
	}
	return table.EnvInputType
}

// BashCompletion is GetBashCompletion (src/node_options.cc), what --completion-bash prints: a bash
// completion function over node's options and then their aliases, in the order of node's table,
// those named [like this] left out.
func BashCompletion() (string, error) {
	table, err := optionTable()
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("_node_complete() {\n" +
		"  local cur_word options\n" +
		"  cur_word=\"${COMP_WORDS[COMP_CWORD]}\"\n" +
		"  if [[ \"${cur_word}\" == -* ]] ; then\n" +
		"    COMPREPLY=( $(compgen -W '")
	for _, o := range table.Options {
		if !strings.HasPrefix(o.name, "[") {
			b.WriteString(o.name + " ")
		}
	}
	for _, a := range table.Aliases {
		if from, _ := a[0].(string); !strings.HasPrefix(from, "[") {
			b.WriteString(from + " ")
		}
	}
	s := b.String()
	if len(table.Aliases) > 0 {
		s = s[:len(s)-1]
	}
	return s + "' -- \"${cur_word}\") )\n" +
		"    return 0\n" +
		"  else\n" +
		"    COMPREPLY=( $(compgen -f \"${cur_word}\") )\n" +
		"    return 0\n" +
		"  fi\n" +
		"}\n" +
		"complete -o filenames -o nospace -o bashdefault -F _node_complete node node_g", nil
}

// AllowedEnvFlags is per_thread.js's buildAllowedFlags list: the options NODE_OPTIONS may carry
// (each boolean one with its --no- form too), then the aliases whose every expansion it may carry.
func AllowedEnvFlags() []string {
	table, err := optionTable()
	if err != nil {
		return nil
	}
	const kAllowedInEnvvar, kBoolean = 0, 2
	options := map[string]int{}
	var flags []string
	for _, o := range table.Options {
		name, env := o.name, o.info.EnvVarSettings
		options[name] = env
		if env == kAllowedInEnvvar {
			flags = append(flags, name)
			if o.info.Type == kBoolean {
				flags = append(flags, "--no-"+name[2:])
			}
		}
	}
	aliases := map[string][]string{}
	var order []string
	for _, a := range table.Aliases {
		from, _ := a[0].(string)
		var exp []string
		list, _ := a[1].([]any)
		for _, x := range list {
			s, _ := x.(string)
			exp = append(exp, s)
		}
		aliases[from] = exp
		order = append(order, from)
	}
	var accepted func(to string) bool
	accepted = func(to string) bool {
		if to == "" || to[0] != '-' || to == "--" {
			return true
		}
		if exp, ok := aliases[to]; ok {
			if len(exp) > 0 && exp[0] == to {
				exp = exp[1:]
				aliases[to] = exp
			}
			for _, e := range exp {
				if !accepted(e) {
					return false
				}
			}
			return true
		}
		return options[to] == kAllowedInEnvvar
	}
	for _, from := range order {
		ok := true
		for _, e := range aliases[from] {
			if !accepted(e) {
				ok = false
				break
			}
		}
		if !ok {
			continue
		}
		canonical := strings.TrimSuffix(from, "=")
		canonical = strings.TrimSuffix(canonical, " <arg>")
		flags = append(flags, canonical)
	}
	return flags
}

// optionJS is an option's value as getCLIOptionsValues gives it: a host and port a null-prototype
// object.
func optionJS(r *js.Runtime, v any) (js.Value, error) {
	hp, ok := v.(HostPort)
	if !ok {
		return r.ToValue(v)
	}
	o, err := nullProtoObject(r)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("host", hp.Host); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("port", hp.Port)
}

func optionsBinding(r *js.Runtime) (js.Value, error) {
	table, err := optionTable()
	if err != nil {
		return js.Value{}, err
	}
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	prim, err := Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	mapCtor, err := prim.Get("SafeMap")
	if err != nil {
		return js.Value{}, err
	}
	newMap := func(entries [][2]any) (js.Value, error) {
		items := make([]any, len(entries))
		for i, e := range entries {
			items[i] = []any{e[0], e[1]}
		}
		arr, err := r.ToValue(items)
		if err != nil {
			return js.Value{}, err
		}
		return r.New(mapCtor, arr)
	}
	fns := map[string]js.Func{
		"getCLIOptionsValues": func(js.FunctionCall) (js.Value, error) {
			v, err := nullProtoObject(r)
			if err != nil {
				return js.Value{}, err
			}
			opts := RuntimeOptions(r)
			for _, k := range table.Values.names {
				x, err := optionJS(r, opts.Value(k))
				if err != nil {
					return js.Value{}, err
				}
				if err := v.Set(k, x); err != nil {
					return js.Value{}, err
				}
			}
			return v, nil
		},
		"getCLIOptionsInfo": func(js.FunctionCall) (js.Value, error) {
			entries := make([][2]any, len(table.Options))
			for i, o := range table.Options {
				entries[i] = [2]any{o.name, o.info}
			}
			opts, err := newMap(entries)
			if err != nil {
				return js.Value{}, err
			}
			aliases, err := newMap(table.Aliases)
			if err != nil {
				return js.Value{}, err
			}
			info, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := info.Set("options", opts); err != nil {
				return js.Value{}, err
			}
			return info, info.Set("aliases", aliases)
		},
		"getEmbedderOptions": func(js.FunctionCall) (js.Value, error) {
			return r.ToValue(struct {
				ShouldNotRegisterESMLoader bool `js:"shouldNotRegisterESMLoader"`
				NoGlobalSearchPaths        bool `js:"noGlobalSearchPaths"`
				NoBrowserGlobals           bool `js:"noBrowserGlobals"`
				HasEmbedderPreload         bool `js:"hasEmbedderPreload"`
			}{NoGlobalSearchPaths: OptionBool(r, "--no-global-search-paths")})
		},
		"getEnvOptionsInputType": func(js.FunctionCall) (js.Value, error) {
			entries := make([][2]any, len(table.EnvInputType))
			for i, e := range table.EnvInputType {
				entries[i] = [2]any{e[0], e[1]}
			}
			return newMap(entries)
		},
	}
	if err := goutil.SetFuncs(r, o, fns, "getCLIOptionsValues", "getCLIOptionsInfo", "getEmbedderOptions",
		"getEnvOptionsInputType"); err != nil {
		return js.Value{}, err
	}
	if err := o.Set("envSettings", struct {
		KAllowedInEnvvar    int `js:"kAllowedInEnvvar"`
		KDisallowedInEnvvar int `js:"kDisallowedInEnvvar"`
	}{0, 1}); err != nil {
		return js.Value{}, err
	}
	return o, o.Set("types", struct {
		KNoOp       int `js:"kNoOp"`
		KV8Option   int `js:"kV8Option"`
		KBoolean    int `js:"kBoolean"`
		KInteger    int `js:"kInteger"`
		KUInteger   int `js:"kUInteger"`
		KString     int `js:"kString"`
		KHostPort   int `js:"kHostPort"`
		KStringList int `js:"kStringList"`
	}{0, 1, 2, 3, 4, 5, 6, 7})
}
