package js

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type convAddr struct {
	City string `js:"city"`
	Zip  int    `js:"zip,omitempty"`
}

type convUser struct {
	Name    string            `js:"name"`
	Age     int               `js:"age"`
	Tags    []string          `js:"tags"`
	Addr    *convAddr         `js:"addr"`
	Meta    map[string]any    `js:"meta"`
	Scores  map[string]int    `js:"scores"`
	Secret  string            `js:"-"`
	private int               // unexported: invisible to JS
	Born    time.Time         `js:"born"`
	Extra   map[string]string `js:"extra,omitempty"`
}

func newConvRuntime(t *testing.T) *Runtime {
	t.Helper()
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.Close)
	return r
}

func TestToValueStructAndBack(t *testing.T) {
	r := newConvRuntime(t)
	born := time.UnixMilli(946684800123)
	u := convUser{Name: "ada", Age: 36, Tags: []string{"x", "y"}, Addr: &convAddr{City: "London"},
		Meta: map[string]any{"k": 1.5, "on": true}, Scores: map[string]int{"a": 3}, Secret: "s", Born: born}
	if err := r.Set("u", u); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunString(`[u.name, u.age, u.tags.join("+"), u.addr.city, "zip" in u.addr, u.meta.k, u.scores.a,
		"Secret" in u, "private" in u, u.born.getTime(), "extra" in u].join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "ada,36,x+y,London,false,1.5,3,false,false,946684800123,false"; got != want {
		t.Fatalf("JS saw %q, want %q", got, want)
	}

	obj, err := r.RunString(`({name: "bob", age: 7, tags: ["p"], addr: {city: "Paris", zip: 75001},
		meta: {n: null, list: [1, "two"]}, scores: {q: 9}, born: new Date(1000)})`)
	if err != nil {
		t.Fatal(err)
	}
	var back convUser
	if err := r.ExportTo(obj, &back); err != nil {
		t.Fatal(err)
	}
	want := convUser{Name: "bob", Age: 7, Tags: []string{"p"}, Addr: &convAddr{City: "Paris", Zip: 75001},
		Meta: map[string]any{"n": nil, "list": []any{1.0, "two"}}, Scores: map[string]int{"q": 9}, Born: time.UnixMilli(1000)}
	if !reflect.DeepEqual(back, want) {
		t.Fatalf("ExportTo:\n got %+v\nwant %+v", back, want)
	}
}

func TestExportDeep(t *testing.T) {
	r := newConvRuntime(t)
	v, err := r.RunString(`const o = {a: [1, {b: "c"}], d: new Date(5), f() {}}; o.self = o; o`)
	if err != nil {
		t.Fatal(err)
	}
	m, ok := v.Export().(map[string]any)
	if !ok {
		t.Fatalf("Export = %T", v.Export())
	}
	a := m["a"].([]any)
	if a[0] != 1.0 || a[1].(map[string]any)["b"] != "c" {
		t.Fatalf("a = %#v", a)
	}
	if !m["d"].(time.Time).Equal(time.UnixMilli(5)) || m["f"] != nil {
		t.Fatalf("d, f = %v, %v", m["d"], m["f"])
	}
	if reflect.ValueOf(m["self"]).Pointer() != reflect.ValueOf(m).Pointer() {
		t.Fatal("a cycle should export as the same map")
	}
}

func TestGoFuncsBothWays(t *testing.T) {
	r := newConvRuntime(t)
	r.Set("add", func(a, b int) int { return a + b })
	r.Set("join", func(sep string, parts ...string) string { return strings.Join(parts, sep) })
	r.Set("fail", func(s string) (string, error) {
		if s == "" {
			return "", errors.New("empty")
		}
		return s + "!", nil
	})
	v, err := r.RunString(`let caught; try { fail("") } catch (e) { caught = e.message }
		[add(2, 3), join("-", "a", "b", "c"), fail("hi"), caught].join(",")`)
	if err != nil {
		t.Fatal(err)
	}
	if v.String() != "5,a-b-c,hi!,empty" {
		t.Fatalf("got %q", v.String())
	}
	// A wrong argument type is a TypeError in JS, not a panic in Go.
	if _, err := r.RunString(`add(1.5, 2)`); err == nil || !strings.Contains(err.Error(), "TypeError") {
		t.Fatalf("add(1.5, 2): err = %v", err)
	}

	fnv, err := r.RunString(`(function (x, y) { if (x < 0) throw new RangeError("neg"); return x * y })`)
	if err != nil {
		t.Fatal(err)
	}
	var mul func(int, int) (int, error)
	if err := r.ExportTo(fnv, &mul); err != nil {
		t.Fatal(err)
	}
	if n, err := mul(6, 7); n != 42 || err != nil {
		t.Fatalf("mul(6, 7) = %v, %v", n, err)
	}
	if _, err := mul(-1, 2); err == nil || !strings.Contains(err.Error(), "neg") {
		t.Fatalf("mul(-1, 2): err = %v", err)
	}
}

func TestExportToErrors(t *testing.T) {
	r := newConvRuntime(t)
	v, _ := r.RunString(`({age: 1.5, tags: "nope"})`)
	var u convUser
	err := r.ExportTo(v, &u)
	if !errors.Is(err, ErrExport) || !strings.Contains(err.Error(), "value.age") {
		t.Fatalf("err = %v", err)
	}
	if err := r.ExportTo(v, u); !errors.Is(err, ErrExport) {
		t.Fatalf("non-pointer target: err = %v", err)
	}
}
