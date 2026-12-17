package js

import "testing"

// CurrentStack's frames carry their script's id, as V8's StackFrame::GetScriptId: one per script,
// never 0, the same for every frame of a script, and the same for every host frame site naming one
// script.
//
// Ablate: in registerModule, leave m.scriptID unset (every script's frames report 0).
func TestStackFrameScriptID(t *testing.T) {
	r := newRT(t)
	var stack []StackFrame
	probe, err := r.NewFunction("probe", func(FunctionCall) (Value, error) {
		a, b := r.FrameSite("a", "node:internal/x", 1, 1), r.FrameSite("b", "node:internal/x", 2, 2)
		c := r.FrameSite("c", "node:internal/y", 3, 3)
		return Value{}, r.InFrame(a, Value{}, func() error {
			return r.InFrame(b, Value{}, func() error {
				return r.InFrame(c, Value{}, func() error {
					stack = r.CurrentStack(10)
					return nil
				})
			})
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("probe", probe); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunScript("one.js", `function one() { two(); }`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.RunScript("two.js", "function two() { probe(); }\none();"); err != nil {
		t.Fatal(err)
	}
	var got []string
	ids := map[string]int{}
	for _, f := range stack {
		got = append(got, f.FunctionName+"@"+f.ScriptName)
		if f.ScriptID == 0 {
			t.Errorf("frame %s of %s has no script id", f.FunctionName, f.ScriptName)
		}
		if id, ok := ids[f.ScriptName]; ok && id != f.ScriptID {
			t.Errorf("frames of %s have script ids %d and %d", f.ScriptName, id, f.ScriptID)
		}
		ids[f.ScriptName] = f.ScriptID
	}
	if len(ids) != 4 {
		t.Fatalf("stack %v: want frames of 4 scripts, got %v", got, ids)
	}
	seen := map[int]string{}
	for name, id := range ids {
		if other, ok := seen[id]; ok {
			t.Errorf("scripts %s and %s share id %d", name, other, id)
		}
		seen[id] = name
	}
}
