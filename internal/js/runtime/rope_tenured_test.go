package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// TestTenuredRopeFlattenedLater: a rope tenured with the builtins and flattened afterwards points at a
// young flat cell that nothing else holds; only the remembered set keeps that cell alive.
func TestTenuredRopeFlattenedLater(t *testing.T) {
	m := mem.New(1<<22, 1<<16)
	v := loadVM(t, m, "0")
	a := strings.Repeat("a", 40)
	b := strings.Repeat("b", 40)
	left, err := m.AllocString(value.TagString, a, uint32(len(a)))
	if err != nil {
		t.Fatal(err)
	}
	right, err := m.AllocString(value.TagString, b, uint32(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	rope, err := v.makeCons(uint32(left), uint32(right))
	if err != nil {
		t.Fatal(err)
	}
	v.PushHostLocal(value.NewString(rope))
	if err := v.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	if !m.IsTenured(mem.Ref(rope)) {
		t.Fatal("the rope was not tenured with the builtins")
	}
	flat, err := v.flattenStr(rope)
	if err != nil {
		t.Fatal(err)
	}
	if m.IsTenured(mem.Ref(flat)) {
		t.Fatal("the flat cell is tenured")
	}
	m.SetGCStress(true)
	v.collect()
	m.SetGCStress(false)
	for range 64 {
		if _, err := m.AllocString(value.TagString, strings.Repeat("z", 80), 80); err != nil {
			t.Fatal(err)
		}
	}
	got, err := v.flattenStr(rope)
	if err != nil {
		t.Fatal(err)
	}
	if s := m.ReadString(mem.Ref(got)); s != a+b {
		t.Fatalf("the rope reads %q", s)
	}
}
