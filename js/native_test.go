package js

import (
	"runtime"
	"testing"
)

func TestNativeSupported(t *testing.T) {
	want := runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64"
	if NativeSupported() != want {
		t.Fatalf("NativeSupported = %v on %s", NativeSupported(), runtime.GOARCH)
	}
	if newRT(t, WithInterpreterOnly()).Native() {
		t.Fatal("a Runtime with WithInterpreterOnly reports Native")
	}
	r := newRT(t)
	if r.Native() != want {
		t.Fatalf("Native = %v, want %v", r.Native(), want)
	}
	v, err := r.RunString(`let s = 0; for (let i = 0; i < 1000; i++) s += i; s`)
	if err != nil || v.tInt(t) != 499500 {
		t.Fatal(v, err)
	}
}
