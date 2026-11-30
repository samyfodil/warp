package runtime

import (
	"errors"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// mainDrainJobs queues promise jobs that allocate, so the drain after <main> collects (under stress, at
// every safe point) while Run still holds main's result or the error it threw.
const mainDrainJobs = `for (var i = 0; i < 20; i++) Promise.resolve(i).then(function (v) {
  var a = [];
  for (var j = 0; j < 20; j++) a.push({ j: j, s: "s" + j });
  return a;
});
`

// runMainDrain runs src on one tier with the collector at every safe point and returns Run's result
// and error.
func runMainDrain(t *testing.T, src string, opts ...Option) (*VM, value.Value, error) {
	t.Helper()
	v := New(mem.New(1<<22, 1<<16), opts...)
	if err := v.LoadProgram(compileProgram(t, src)); err != nil {
		t.Fatalf("LoadProgram: %v", err)
	}
	if err := v.InstallBuiltins(); err != nil {
		t.Fatalf("InstallBuiltins: %v", err)
	}
	v.mem.SetGCStress(true)
	res, err := v.Run()
	v.mem.SetGCStress(false)
	return v, res, err
}

// TestMainThrowSurvivesJobDrain checks that the error <main> threw is still intact when Run returns it,
// though the jobs main queued ran (and collected) after the throw.
func TestMainThrowSurvivesJobDrain(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"new", `throw new RangeError(["main", "threw", 42].join(" "));`, "RangeError: main threw 42"},
		{"engine", `notDefinedAnywhere(1);`, "ReferenceError: notDefinedAnywhere is not defined"},
	} {
		for _, native := range []bool{false, true} {
			v, _, err := runMainDrain(t, mainDrainJobs+c.src, boolOpt(native)...)
			var thrown *ThrownError
			if !errors.As(err, &thrown) {
				t.Fatalf("%s native=%v: run: %v, want a throw", c.name, native, err)
			}
			if got := describeThrown(v, thrown.Value); got != c.want {
				t.Errorf("%s native=%v: thrown = %q, want %q", c.name, native, got, c.want)
			}
			v.Close()
		}
	}
}

// TestMainResultSurvivesJobDrain checks the same for main's completion value.
func TestMainResultSurvivesJobDrain(t *testing.T) {
	for _, native := range []bool{false, true} {
		v, res, err := runMainDrain(t, mainDrainJobs+`["main", "result", 7].join("-");`, boolOpt(native)...)
		if err != nil {
			t.Fatalf("native=%v: run: %v", native, err)
		}
		if got := v.ToString(res); got != "main-result-7" {
			t.Errorf("native=%v: result = %q", native, got)
		}
		v.Close()
	}
}

// describeThrown renders a thrown value as "Name: message" for an error and as its string otherwise.
func describeThrown(v *VM, val value.Value) string {
	name, nerr := v.GetProperty(val, "name")
	msg, merr := v.GetProperty(val, "message")
	if nerr != nil || merr != nil || !name.IsString() {
		return v.ToString(val)
	}
	if m := v.ToString(msg); m != "" {
		return v.ToString(name) + ": " + m
	}
	return v.ToString(name)
}
