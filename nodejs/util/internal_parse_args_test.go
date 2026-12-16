package util_test

import (
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// internal/util/parse_args/utils' and parse_args' exports, parseArgs over every option kind, token
// and error, and the frames of what is thrown through them, against node with --expose-internals.
func TestInternalParseArgs(t *testing.T) {
	nodetest.Check(t, "testdata/internal_util_parse_args.js", func(vm *js.Runtime) error {
		for name, id := range map[string]string{
			"internalParseArgsUtils": "internal/util/parse_args/utils",
			"internalParseArgs":      "internal/util/parse_args/parse_args",
		} {
			m, err := builtin.Require(vm, id)
			if err != nil {
				return err
			}
			if err := vm.Set(name, m); err != nil {
				return err
			}
		}
		return nil
	})
}
