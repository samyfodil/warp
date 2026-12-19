package js

import (
	"reflect"
	"testing"
)

type (
	dataKeyA struct{}
	dataKeyB struct{}
)

// Data answers each key with what SetData stored under it last, nil for none, whatever slot of its
// cache two keys share: more key types than it has slots, values of one key type, a stored nil, and
// a Value, kept.
func TestDataKeys(t *testing.T) {
	r, err := New()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	keys := []any{dataKeyA{}, dataKeyB{}, "a", "b", 1, 2, int64(1), uint8(1), 1.5, true, [1]int{}, [2]int{},
		reflect.TypeOf(0), reflect.TypeOf(""), struct{ x int }{1}, struct{ x int }{2}}
	for i := range 40 {
		keys = append(keys, [3]int{i})
	}
	for _, k := range keys {
		if v := r.Data(k); v != nil {
			t.Fatalf("Data(%v) = %v before any SetData", k, v)
		}
	}
	for round := range 3 {
		for i, k := range keys {
			r.SetData(k, i+round)
		}
		for i, k := range keys {
			if v := r.Data(k); v != i+round {
				t.Fatalf("round %d: Data(%v) = %v, want %d", round, k, v, i+round)
			}
		}
	}
	r.SetData(dataKeyA{}, nil)
	if v := r.Data(dataKeyA{}); v != nil {
		t.Fatalf("Data after SetData nil = %v", v)
	}
	if v := r.Data(dataKeyB{}); v != 1+2 {
		t.Fatalf("Data(dataKeyB) = %v", v)
	}
	s, err := r.RunString(`({ n: 7 })`)
	if err != nil {
		t.Fatal(err)
	}
	r.SetData(dataKeyA{}, s)
	got, ok := r.Data(dataKeyA{}).(Value)
	if !ok {
		t.Fatal("Data lost the Value")
	}
	if n, err := got.Get("n"); err != nil || n.tInt(t) != 7 {
		t.Fatalf("kept Value: %v, %v", n, err)
	}
}
