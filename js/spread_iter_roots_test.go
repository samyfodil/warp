package js

import (
	"strconv"
	"testing"
)

// callingIndexed answers an indexed read below n with what the JS function item returns for the
// index, so the read runs JS that can collect.
type callingIndexed struct {
	item Value
	n    int
}

func (c *callingIndexed) Get(_, key Value) (Value, bool, error) {
	i, err := strconv.Atoi(key.String())
	if err != nil || i < 0 || i >= c.n {
		return Value{}, false, nil
	}
	v, err := c.item.Call(Value{}, key)
	return v, true, err
}

func (c *callingIndexed) Set(_, _, _ Value, _, _ bool) (bool, error) { return false, nil }

func (c *callingIndexed) Query(_, key Value) (PropertyFlags, bool, error) {
	i, err := strconv.Atoi(key.String())
	return Enumerable | Configurable, err == nil && i >= 0 && i < c.n, nil
}

func (c *callingIndexed) Delete(_, _ Value) (bool, bool, error)      { return false, false, nil }
func (c *callingIndexed) Define(_, _, _ Value) (bool, error)         { return false, nil }
func (c *callingIndexed) Descriptor(_, _ Value) (Value, bool, error) { return Value{}, false, nil }
func (c *callingIndexed) Keys(Value) ([]Value, error)                { return nil, nil }

// TestSpreadIteratorSurvivesCollection spreads an array-like object whose items an interceptor reads
// through a JS function that allocates enough to collect: the iterator and its next method, held
// by the spread alone between steps, must live through it.
func TestSpreadIteratorSurvivesCollection(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	item, err := r.RunScript("item.js", `(i) => { let a = []; for (let k = 0; k < 20000; k++) a.push({ k, s: 'x' + k }); return 'v' + i + ':' + a.length; }`)
	if err != nil {
		t.Fatal(err)
	}
	const n = 40
	tmpl := r.NewObjectTemplate()
	tmpl.SetHandler(nil, &callingIndexed{item: item, n: n})
	proto, err := r.RunScript("proto.js", "({})")
	if err != nil {
		t.Fatal(err)
	}
	list, err := tmpl.NewInstance(proto)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Set("list", list); err != nil {
		t.Fatal(err)
	}
	v, err := r.RunScript("spread.js", `list.length = `+strconv.Itoa(n)+`; list[Symbol.iterator] = Array.prototype.values; [...list].join()`)
	if err != nil {
		t.Fatal(err)
	}
	want := ""
	for i := range n {
		if i > 0 {
			want += ","
		}
		want += "v" + strconv.Itoa(i) + ":20000"
	}
	if got := v.String(); got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
