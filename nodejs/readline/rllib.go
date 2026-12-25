package readline

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// node 23.11.1's lib/internal/readline/utils.js and emitKeypressEvents.js in Go. Each function runs
// in the frame node's has, moved to each of its operations that can throw or run JavaScript, at the
// line and column of the operation in node's file, so what they throw shows node's stack. They read,
// convert and call what node's code does, in its order: a value a script handed them is read,
// compared and converted as node's operators and primordials do it.

const (
	utilsScript    = "node:internal/readline/utils"
	keypressScript = "node:internal/readline/emitKeypressEvents"
)

type libKey struct{}

// rlLib is what readline's modules share in a Runtime.
type rlLib struct {
	*goutil.Lib

	// primordials
	codePointAt, charCodeAt, toLowerCase, exec, toSorted, slice, fromCharCode js.Value

	u  *utilsState    // internal/readline/utils'
	kp *keypressState // internal/readline/emitKeypressEvents'
}

func libOf(r *js.Runtime) (*rlLib, error) {
	if l, ok := r.Data(libKey{}).(*rlLib); ok {
		return l, nil
	}
	p, err := builtin.Primordials(r)
	if err != nil {
		return nil, err
	}
	l := &rlLib{Lib: goutil.NewLib(r)}
	for _, x := range []struct {
		v    *js.Value
		name string
	}{
		{&l.codePointAt, "StringPrototypeCodePointAt"}, {&l.charCodeAt, "StringPrototypeCharCodeAt"},
		{&l.toLowerCase, "StringPrototypeToLowerCase"}, {&l.exec, "RegExpPrototypeExec"},
		{&l.toSorted, "ArrayPrototypeToSorted"}, {&l.slice, "StringPrototypeSlice"},
		{&l.fromCharCode, "StringFromCharCode"},
	} {
		v, err := p.Get(x.name)
		if err := keep(x.v, v, err); err != nil {
			return nil, err
		}
	}
	r.SetData(libKey{}, l)
	return l, nil
}

func keep(dst *js.Value, v js.Value, err error) error {
	if err == nil {
		*dst = v.Keep()
	}
	return err
}
