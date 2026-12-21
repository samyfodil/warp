package process_test

import (
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// process.env against node: the env proxy template's handlers, its prototype and constructor.
func TestEnvAgainstNode(t *testing.T) { nodetest.Check(t, "testdata/env.js", nil) }

// process.env's DEP0104 and Decipheriv's DEP0182, which share one warning.
//
// Ablate: give each its own flag, and envwarning_pending.js warns twice.
func TestEnvWarning(t *testing.T) { nodetest.Check(t, "testdata/envwarning.js", nil) }

func TestEnvWarningPending(t *testing.T) {
	o, err := builtin.NewOptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := o.Parse([]string{"--pending-deprecation"}, false); len(errs) > 0 {
		t.Fatal(errs)
	}
	nodetest.Check(t, "testdata/envwarning_pending.js", nil, builtin.WithOptions(o))
}

// A require of ES module syntax with require(esm) off warns through emitWarningSync, every time.
//
// Ablate: call process.emitWarning instead, and the warnings come after the SyntaxErrors.
func TestRequireESMWarning(t *testing.T) {
	o, err := builtin.NewOptions()
	if err != nil {
		t.Fatal(err)
	}
	if _, errs := o.Parse([]string{"--no-experimental-require-module"}, false); len(errs) > 0 {
		t.Fatal(errs)
	}
	nodetest.Check(t, "testdata/esmwarning.js", nil, builtin.WithOptions(o))
}
