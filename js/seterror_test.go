package js

import "testing"

// Set, SetValue and SetIndex on a value that is no object throw what strict code's assignment
// throws.
func TestSetOnPrimitive(t *testing.T) {
	r := newRT(t)
	for _, src := range []string{`undefined`, `null`, `'abc'`, `5`, `true`, `5n`, `Symbol('a')`} {
		v, err := r.RunString(src)
		if err != nil {
			t.Fatal(err)
		}
		want, err := r.RunString(`(() => { 'use strict'; try { (` + src + `).fd = 1; } catch (e) { return e.message; } })()`)
		if err != nil {
			t.Fatal(err)
		}
		wantIndex, err := r.RunString(`(() => { 'use strict'; try { (` + src + `)[3] = 1; } catch (e) { return e.message; } })()`)
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range []struct {
			name string
			err  error
			want Value
		}{
			{"Set", v.Set("fd", 1), want},
			{"SetValue", v.SetValue("fd", r.Number(1)), want},
			{"SetIndex", v.SetIndex(3, r.Number(1)), wantIndex},
		} {
			ex, ok := c.err.(*Exception)
			if !ok {
				t.Errorf("%s on %s: %v, want a TypeError", c.name, src, c.err)
				continue
			}
			msg, err := ex.Value().Get("message")
			if err != nil {
				t.Fatal(err)
			}
			if msg.String() != c.want.String() {
				t.Errorf("%s on %s: %q, want %q", c.name, src, msg.String(), c.want.String())
			}
		}
	}
}
