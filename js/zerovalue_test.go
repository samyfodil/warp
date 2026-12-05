package js

import (
	"errors"
	"reflect"
	"testing"
)

// TestZeroValueNeverPanics calls every exported Value method on the zero Value (undefined with no
// Runtime) with zero arguments: none may panic, and those that need a Runtime return ErrZeroValue.
func TestZeroValueNeverPanics(t *testing.T) {
	zv := reflect.ValueOf(Value{})
	ty := zv.Type()
	for i := range ty.NumMethod() {
		m := ty.Method(i)
		args := make([]reflect.Value, m.Type.NumIn()-1)
		for j := range args {
			args[j] = reflect.Zero(m.Type.In(j + 1))
		}
		func() {
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("Value{}.%s panicked: %v", m.Name, p)
				}
			}()
			if m.Type.IsVariadic() {
				zv.Method(i).CallSlice(args)
			} else {
				zv.Method(i).Call(args)
			}
		}()
	}
	if err := (Value{}).Set("x", 1); !errors.Is(err, ErrZeroValue) {
		t.Fatalf("Set on the zero Value: %v, want ErrZeroValue", err)
	}
}

func TestNewRejectsBadMemory(t *testing.T) {
	for _, opts := range [][]Option{
		{WithMemoryLimit(0)},
		{WithMemoryLimit(-1)},
		{WithMemoryLimit(5 << 30)}, // past the 4 GiB a 32-bit ref reaches: cells there took truncated refs
		{WithMemoryLimit(4 << 20), WithStackLimit(8 << 20)},
		{WithMemoryLimit(1 << 20), WithStackLimit(-1)},
	} {
		r, err := New(opts...)
		if !errors.Is(err, ErrConfig) || r != nil {
			t.Fatalf("New(%d opts): %v, want ErrConfig", len(opts), err)
		}
	}
}
