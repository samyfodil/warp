package unitcache

import (
	"crypto/sha256"
	"encoding/binary"

	"github.com/samyfodil/warp/internal/bytecode"
)

// A Dep is one module a linking compilation asked its loader for and what the loader gave: the
// file and the digest of the source, Found false when it gave none.
type Dep struct {
	Name  string
	File  string
	Found bool
	Sum   [32]byte
}

// DepOf is the Dep of a loader's answer for name.
func DepOf(name, src, file string, found bool) Dep {
	d := Dep{Name: name, File: file, Found: found}
	if found {
		d.Sum = sha256.Sum256([]byte(src))
	}
	return d
}

// A Recorder is a loader that records what it is asked, once per name, in the order first asked.
type Recorder struct {
	Deps []Dep
	seen map[string]bool
}

// Record notes the loader's answer for name and returns it.
func (r *Recorder) Record(name, src, file string, found bool) (string, string, bool) {
	if r.seen == nil {
		r.seen = map[string]bool{}
	}
	if !r.seen[name] {
		r.seen[name] = true
		r.Deps = append(r.Deps, DepOf(name, src, file, found))
	}
	return src, file, found
}

// A linked unit, compiled with the modules its loader found, is kept under a key of its spec and
// its deps; the deps are kept under a key of the spec alone, so a later run asks its loader again
// for each module and finds the unit only while every answer is the one the unit was compiled with.
// A deterministic compiler asks for the same modules again while their sources are unchanged. The
// deps need no seal: other deps name another key, and a sealed unit's seal covers its key.

func depsKey(k Key) Key { return sha256.Sum256(append([]byte("deps\x00"), k[:]...)) }

func linkedKey(k Key, deps []byte) Key {
	h := sha256.New()
	h.Write([]byte("linked\x00"))
	h.Write(k[:])
	h.Write(deps)
	var out Key
	h.Sum(out[:0])
	return out
}

func encodeDeps(deps []Dep) []byte {
	var b []byte
	for _, d := range deps {
		b = binary.LittleEndian.AppendUint32(b, uint32(len(d.Name)))
		b = append(b, d.Name...)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(d.File)))
		b = append(b, d.File...)
		if d.Found {
			b = append(b, 1)
			b = append(b, d.Sum[:]...)
		} else {
			b = append(b, 0)
		}
	}
	return b
}

func decodeDeps(b []byte) ([]Dep, bool) {
	var deps []Dep
	str := func() (string, bool) {
		if len(b) < 4 {
			return "", false
		}
		n := binary.LittleEndian.Uint32(b)
		if uint64(len(b)-4) < uint64(n) {
			return "", false
		}
		s := string(b[4 : 4+n])
		b = b[4+n:]
		return s, true
	}
	for len(b) > 0 {
		var d Dep
		var ok bool
		if d.Name, ok = str(); !ok {
			return nil, false
		}
		if d.File, ok = str(); !ok || len(b) < 1 {
			return nil, false
		}
		d.Found, b = b[0] == 1, b[1:]
		if d.Found {
			if len(b) < len(d.Sum) {
				return nil, false
			}
			copy(d.Sum[:], b)
			b = b[len(d.Sum):]
		}
		deps = append(deps, d)
	}
	return deps, true
}

// LoadLinked is the unit st holds for s compiled together with the modules a loader found, nil
// when it holds none or lookup, asked again for each module, now answers otherwise.
func LoadLinked(st Store, s Spec, lookup func(name string) Dep) *bytecode.Artifact {
	k := s.Key()
	raw := st.Get(depsKey(k))
	if raw == nil {
		return nil
	}
	deps, ok := decodeDeps(raw)
	if !ok {
		return nil
	}
	for _, d := range deps {
		if lookup(d.Name) != d {
			return nil
		}
	}
	a, err := decode(st, linkedKey(k, raw))
	if err != nil || a.Lang != s.Lang || a.Source != s.Source || a.SourceName != s.Name {
		return nil
	}
	return a
}

// SaveLinked gives st the unit a compiled from s with the modules deps names.
func SaveLinked(st Store, s Spec, deps []Dep, a *bytecode.Artifact) {
	k := s.Key()
	raw := encodeDeps(deps)
	lk := linkedKey(k, raw)
	data, err := encode(st, lk, a)
	if err != nil {
		return
	}
	st.Put(lk, data)
	st.Put(depsKey(k), raw)
}
