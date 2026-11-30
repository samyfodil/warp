package runtime

import (
	"bytes"
	"testing"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/compiler"
	"github.com/samyfodil/warp/internal/value"
)

// TestStrHashMatchesCPython pins str and bytes hashes to CPython 3.12.3's under PYTHONHASHSEED 0, 1
// and the largest seed: SipHash-1-3 over 1-, 2- and 4-byte PEP 393 data (a lone surrogate included),
// the secret from lcg_urandom.
func TestStrHashMatchesCPython(t *testing.T) {
	src := `print(repr([hash(x) for x in ("abc", "h\xe9llo", "€", "\U0001f600x", b"abc", "", "a"*20, "\udc80x")]))`
	for seed, want := range map[uint32]string{
		0:          "[-4594863902769663758, 6395329678795984700, -5529981157763016009, -8926728262118538918, -4594863902769663758, 0, 3291541819775287794, 8334736155318599875]\n",
		1:          "[-4667308735975688587, 4627783765987660535, 4443362316794630049, 8904275969526274476, -4667308735975688587, 0, 6515188088311800068, -5925069788881599521]\n",
		4294967295: "[-6122489556238538401, 3491461287047953188, 1723250505947338019, 461681878319395138, -6122489556238538401, 0, -8783915034034107174, -8793776417847512491]\n",
	} {
		art, err := compiler.Compile(src, "t.py")
		if err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		r, err := New(art, Options{MaxStack: 1 << 20, Out: &out, Config: Config{HashSeed: &seed}, Host: hostos.Real()})
		if err != nil {
			t.Fatal(err)
		}
		if err := r.Run(); err != nil {
			t.Fatal(err)
		}
		if out.String() != want {
			t.Errorf("seed %d: %s want %s", seed, out.String(), want)
		}
	}
}

// TestStrHashKeptInCell checks the hash a str keeps in its cell: made at run time or interned, the
// second hash reads the kept one and agrees with the first, and with a fresh computation.
func TestStrHashKeptInCell(t *testing.T) {
	seed := uint32(1)
	art, err := compiler.Compile(`pass`, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{MaxStack: 1 << 20, Config: Config{HashSeed: &seed}, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	made, err := r.newStr("h\xe9llo w\u20acrld")
	if err != nil {
		t.Fatal(err)
	}
	key, err := r.internKey("some_attribute_name")
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []mem.Ref{mem.Ref(made[1]), mem.Ref(key)} {
		if r.m.Cell(ref).Aux&value.StrSlot == 0 {
			t.Fatalf("cell %d has no hash slot", ref)
		}
		want := r.strHash(r.m.ReadString(ref))
		if got := r.strCellHash(ref); got != want {
			t.Fatalf("first hash %x want %x", got, want)
		}
		if kept := r.m.StringSlot(ref); kept != want {
			t.Fatalf("kept hash %x want %x", kept, want)
		}
		if got := r.strCellHash(ref); got != want {
			t.Fatalf("second hash %x want %x", got, want)
		}
	}
	if got, want := r.nameHash("some_attribute_name"), r.strHash("some_attribute_name"); got != want {
		t.Fatalf("nameHash %x want %x", got, want)
	}
}

// TestNameKeyAddressReused checks nameKey's memo against a name whose bytes change in place: the key
// follows the text, not the address.
func TestNameKeyAddressReused(t *testing.T) {
	art, err := compiler.Compile(`pass`, "t.py")
	if err != nil {
		t.Fatal(err)
	}
	r, err := New(art, Options{MaxStack: 1 << 20, Host: hostos.Real()})
	if err != nil {
		t.Fatal(err)
	}
	ka, err := r.internKey("alpha_name")
	if err != nil {
		t.Fatal(err)
	}
	kb, err := r.internKey("bravo_name")
	if err != nil {
		t.Fatal(err)
	}
	buf := []byte("alpha_name")
	name := unsafe.String(&buf[0], len(buf))
	if k, ok := r.nameKey(name); !ok || k != ka {
		t.Fatalf("alpha: %d %v want %d", k, ok, ka)
	}
	copy(buf, "bravo_name")
	if k, ok := r.nameKey(name); !ok || k != kb {
		t.Fatalf("bravo at alpha's address: %d %v want %d", k, ok, kb)
	}
	copy(buf, "zulu__name")
	if k, ok := r.nameKey(name); ok {
		t.Fatalf("never interned name found as %d", k)
	}
}
