// Package util is node's util module, lib/util.js, node's own.
package util

import (
	"bytes"
	"embed"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

const ModuleName = "util"

//go:embed all:lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.CoreModule(ModuleName, "util")
	builtin.CoreModule("util/types", "util/types")
}

// Util formats from Go the way util.format does in JS.
type Util struct {
	runtime *js.Runtime
	format  js.Value
}

// New returns the Runtime's util.format for Go callers.
func New(runtime *js.Runtime) (*Util, error) {
	exp, err := builtin.Require(runtime, "util")
	if err != nil {
		return nil, err
	}
	format, err := exp.Get("format")
	if err != nil {
		return nil, err
	}
	return &Util{runtime: runtime, format: format}, nil
}

// Format writes util.format(f, ...args) to b.
func (u *Util) Format(b *bytes.Buffer, f string, args ...js.Value) error {
	first, err := u.runtime.ToValue(f)
	if err != nil {
		return err
	}
	res, err := u.format.Call(js.Value{}, append([]js.Value{first}, args...)...)
	if err != nil {
		return err
	}
	b.WriteString(res.String())
	return nil
}
