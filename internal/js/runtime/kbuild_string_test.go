package runtime

import (
	"strings"
	"testing"

	"github.com/samyfodil/warp/internal/arenastr"
	"github.com/samyfodil/warp/internal/kbuild"
	_ "github.com/samyfodil/warp/internal/kbuild/defs"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/value"
)

// kbuildCall runs builder kernel name on the tier2 kernel interpreter over vm's own arena, so what it
// allocates is the VM's: its answer, or declined.
func kbuildCall(t *testing.T, vm *VM, name string, this value.Value, args ...value.Value) (value.Value, bool) {
	t.Helper()
	region := append([]value.Value{this, value.Undefined}, args...)
	ans, declined, err := kbuild.Run(name, vm.mem.Bytes(), region, len(args))
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return ans, declined
}

func kbuildStr(t *testing.T, vm *VM, v value.Value) string {
	t.Helper()
	if !v.IsString() {
		t.Fatalf("not a string: %v", v)
	}
	s, err := arenastr.View(vm.mem, v.Ref())
	if err != nil {
		t.Fatal(err)
	}
	return strings.Clone(s)
}

func kbuildVM(t *testing.T) *VM {
	t.Helper()
	vm := New(mem.New(8<<20, 1<<16))
	if err := vm.InstallBuiltins(); err != nil {
		t.Fatal(err)
	}
	return vm
}

func (vm *VM) kbuildMustStr(t *testing.T, s string) value.Value {
	t.Helper()
	v, err := vm.AllocString(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// kbuildStrings are the inputs of the string kernels' tests: ASCII with and without letters to map,
// escapes, non-ASCII, empty, long, and ropes (a cons string, then the same flattened).
func kbuildStrings(t *testing.T, vm *VM) []value.Value {
	var out []value.Value
	for _, s := range []string{"", "abc", "ABC", "Content-Type", "x-Forwarded-FOR", "already lower", "MiXeD 123 _-",
		"é", "abcÉ", "ABCé", "Ünïcode", "a\"b", "a\\b", "line\nbreak", "\x00\x1f\x7f", "tab\there", "{}[]:,",
		strings.Repeat("AbC", 30), strings.Repeat("x", 1<<16), strings.Repeat("Y", 1<<16+1), "\x80bad"} {
		out = append(out, vm.kbuildMustStr(t, s))
	}
	l, r := vm.kbuildMustStr(t, strings.Repeat("Left-", 8)), vm.kbuildMustStr(t, strings.Repeat("RIGHT", 8))
	cons, err := vm.concatStrRefs(l.Ref(), r.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if vm.mem.Cell(mem.Ref(cons)).Tag != value.TagConsString {
		t.Fatalf("concat of 80 bytes is not a rope")
	}
	out = append(out, value.NewString(cons))
	cons2, err := vm.concatStrRefs(l.Ref(), r.Ref())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := vm.flattenStr(cons2); err != nil {
		t.Fatal(err)
	}
	return append(out, value.NewString(cons2))
}

// TestKbuildJSONStringifyString: JSON.stringify of a string with nothing to escape answers what the
// Go builtin does; an escape, a non-ASCII character, a replacer or space object and a value that is
// not a string decline.
func TestKbuildJSONStringifyString(t *testing.T) {
	vm := kbuildVM(t)
	plain := func(s string) bool {
		for i := 0; i < len(s); i++ {
			if c := s[i]; c < 0x20 || c > 0x7e || c == '"' || c == '\\' {
				return false
			}
		}
		return true
	}
	answered := 0
	for _, in := range kbuildStrings(t, vm) {
		src := kbuildStr(t, vm, in)
		for _, extra := range [][]value.Value{nil, {value.Null}, {value.Undefined, value.Number(2)}, {value.Null, in}} {
			args := append([]value.Value{in}, extra...)
			ans, declined := kbuildCall(t, vm, "JSONStringifyString", value.Undefined, args...)
			flatOK := vm.mem.Cell(mem.Ref(in.Ref())).Tag != value.TagConsString || vm.readU32(in.Ref(), value.ConsRightOff) == 0
			if declined {
				// A long string may also find the allocation buffer too full.
				if plain(src) && flatOK && len(src) < 1<<12 && boundsHold() {
					t.Errorf("stringify(%.40q) declined", src)
				}
				continue
			}
			answered++
			want, err := hostJSONStringify(vm, value.Undefined, args)
			if err != nil {
				t.Fatal(err)
			}
			if got, w := kbuildStr(t, vm, ans), kbuildStr(t, vm, want); got != w {
				t.Errorf("stringify(%.40q) = %.40q, want %.40q", src, got, w)
			}
		}
	}
	if answered < 20 && boundsHold() {
		t.Errorf("answered only %d", answered)
	}
	s := vm.kbuildMustStr(t, "x")
	obj, err := vm.newObject()
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]value.Value{nil, {value.Number(1)}, {value.True}, {obj}, {s, obj}, {s, value.Null, obj}} {
		if _, declined := kbuildCall(t, vm, "JSONStringifyString", value.Undefined, args...); !declined {
			t.Errorf("stringify(%v) answered", args)
		}
	}
}

// TestKbuildJSONStringifyStringLanes: the kernel tests a word of bytes at a time; every ASCII byte
// and a non-ASCII character, in every lane of both words of a 16-byte string and in its tail, is
// answered or declined as its bytes one by one say.
//
// Ablate: drop the 0x7f test (the add of one) from jsonPlainWord, and a DEL in a word is answered.
func TestKbuildJSONStringifyStringLanes(t *testing.T) {
	vm := kbuildVM(t)
	const base = "abcdefghijklmnopqr"
	for at := 0; at < len(base); at++ {
		for c := 0; c <= 0x80; c++ {
			ch := string(rune(c))
			if c == 0x80 {
				ch = "é"
			}
			src := base[:at] + ch + base[at+1:]
			plain := c >= 0x20 && c < 0x7f && c != '"' && c != '\\'
			ans, declined := kbuildCall(t, vm, "JSONStringifyString", value.Undefined, vm.kbuildMustStr(t, src))
			if declined == plain && (!declined || boundsHold()) {
				t.Fatalf("stringify(%q): declined %v", src, declined)
			}
			if !declined {
				if got := kbuildStr(t, vm, ans); got != `"`+src+`"` {
					t.Fatalf("stringify(%q) = %q", src, got)
				}
			}
		}
	}
}
