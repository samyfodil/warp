package coreout

import "testing"

func TestRaiseFormatTypeOf(t *testing.T) {
	r := Raise{Exc: "TypeError", Msg: "expected str, %v found at %d"}
	if n := CountVerbs(r.Msg); n != 3 {
		t.Fatalf("CountVerbs = %d, want 3", n)
	}
	got := r.Format([MaxRaiseArgs]uint64{11, 13, 7}, func(verb byte, arg int) string { return "" }, func(kind, payload uint64) string {
		if kind != 11 || payload != 13 {
			t.Fatalf("typeOf(%d, %d)", kind, payload)
		}
		return "int"
	})
	if want := "expected str, int found at 7"; got != want {
		t.Fatalf("Format = %q, want %q", got, want)
	}
}
