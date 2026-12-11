package js

import (
	"reflect"
	"testing"
)

// TestProgramRequests: a compiled Module lists its static requests in source order, each specifier
// once, with their attributes and its name as Referrer, but not its import() calls; a Script lists
// none.
func TestProgramRequests(t *testing.T) {
	p, err := CompileModule("/m.mjs", `import a from './a.mjs';
export { b } from "./b.mjs";
import './a.mjs';
import data from './d.json' with { type: 'json' };
export * from './c.mjs';
const later = () => import('./dyn.mjs');`)
	if err != nil {
		t.Fatal(err)
	}
	want := []ModuleRequest{
		{Referrer: "/m.mjs", Specifier: "./a.mjs"},
		{Referrer: "/m.mjs", Specifier: "./b.mjs"},
		{Referrer: "/m.mjs", Specifier: "./d.json", Attributes: map[string]string{"type": "json"}},
		{Referrer: "/m.mjs", Specifier: "./c.mjs"},
	}
	got := p.Requests()
	for i := range got {
		if len(got[i].Attributes) == 0 {
			got[i].Attributes = nil
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("requests %+v, want %+v", got, want)
	}
	s, err := Compile("s.js", "import('./x.mjs')")
	if err != nil {
		t.Fatal(err)
	}
	if r := s.Requests(); r != nil {
		t.Errorf("a Script's requests %+v", r)
	}
}
