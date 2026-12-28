package runtime

import (
	"html"
	"sort"
	"strings"

	"github.com/samyfodil/warp/internal/py/model"
)

// gc, _html and builtins (docs/56 §7.35, §7.36): gc reports on a collector that runs on its own
// schedule (the memory budget), so collect() is a no-op returning 0 and
// enable/disable only record the state.

func lazyInit25() {
	spec("builtins").consts = builtinsConsts
	modFn("_html", "unescape", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("unescape", args, 1, 1); err != nil {
			return Value{}, err
		}
		s, err := r.strArg(args[0], "unescape")
		if err != nil {
			return Value{}, err
		}
		if !strings.Contains(s, "&") {
			return args[0], nil
		}
		return r.newStr(html.UnescapeString(s))
	})
}

// isBuiltinType reports whether type id, named n, is one a builtins name reaches.
func isBuiltinType(n string, id int) bool {
	return !hiddenTypes[n] && (types[id].ctor != "" || isExcType(id) || n == "type" || n == "object" || n == "super")
}

// builtinsConsts fills the builtins module: every builtin function, type and constant a global
// name reaches, since global lookups read this dict once it exists (docs/56 §7.56).
func builtinsConsts(r *Runtime) ([]moduleConst, error) {
	var out []moduleConst
	names := make([]string, 0, len(globalBuiltins))
	for n := range globalBuiltins {
		if !strings.HasPrefix(n, "__exceptstar_") {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		out = append(out, moduleConst{n, Value{Kind: model.KBuiltin, Payload: uint64(globalBuiltins[n])}})
	}
	tnames := make([]string, 0, len(typeIDs))
	for n, id := range typeIDs {
		if isBuiltinType(n, id) {
			tnames = append(tnames, n)
		}
	}
	sort.Strings(tnames)
	for _, n := range tnames {
		out = append(out, moduleConst{n, typeValue(typeIDs[n])})
	}
	out = append(out, moduleConst{"None", None}, moduleConst{"True", Bool(true)}, moduleConst{"False", Bool(false)},
		moduleConst{"NotImplemented", Value{Kind: model.KNotImplemented, Payload: 0}}, moduleConst{"Ellipsis", Value{Kind: model.KEllipsis, Payload: 0}},
		moduleConst{"__debug__", Bool(true)})
	return out, nil
}

func init() { lazyInits = append(lazyInits, lazyInit25) }
