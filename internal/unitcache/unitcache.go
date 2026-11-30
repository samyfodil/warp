// Package unitcache keeps compiled units, of every language warp compiles, for later runs: the
// store an embedder hands a runtime (V8's ScriptCompiler::CachedData kept by the embedder), the key
// that names a unit by everything its compilation depends on, and a store over a directory.
package unitcache

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"errors"

	"github.com/samyfodil/warp/internal/bytecode"
	"github.com/samyfodil/warp/internal/warpfile"
)

// Key names one compiled unit.
type Key [32]byte

// Store is the embedder's store of compiled units: Get is what Put stored under key, nil for
// nothing. A Store may be used by several goroutines at once.
type Store interface {
	Get(key Key) []byte
	Put(key Key, data []byte)
}

// A SyncStore is a Store whose PutSync has the unit stored, where another process finds it, when it
// returns: what a file naming the unit (a .pyc stub) is written after.
type SyncStore interface {
	Store
	PutSync(key Key, data []byte) error
}

// A Sealer is a Store with a secret the code it runs never reads. Every unit it is given carries a
// seal, an HMAC-SHA256 under the secret of the unit's key and bytes, so a unit whose seal holds is
// this build's compiler output and loads without bytecode.Verify; one whose seal fails is not
// loaded. A Store that is not a Sealer, or has no secret, has every unit it holds verified.
type Sealer interface {
	Store
	Secret() []byte
}

const sealSize = sha256.Size

func secret(st Store) []byte {
	if s, ok := st.(Sealer); ok {
		return s.Secret()
	}
	return nil
}

func sealOf(secret []byte, k Key, data []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write(k[:])
	m.Write(data)
	return m.Sum(nil)
}

// encode is the bytes st keeps for a, sealed when st has a secret.
func encode(st Store, k Key, a *bytecode.Artifact) ([]byte, error) {
	data, err := warpfile.EncodeCode(a)
	if err != nil {
		return nil, err
	}
	if sec := secret(st); sec != nil {
		data = append(data, sealOf(sec, k, data)...)
	}
	return data, nil
}

// decode is the unit st keeps under k.
func decode(st Store, k Key) (*bytecode.Artifact, error) {
	data := st.Get(k)
	if data == nil {
		return nil, errNone
	}
	sec := secret(st)
	if sec == nil {
		return warpfile.DecodeCode(data)
	}
	n := len(data) - sealSize
	if n < 0 || !hmac.Equal(sealOf(sec, k, data[:n]), data[n:]) {
		return nil, errSeal
	}
	return warpfile.DecodeCompiled(data[:n])
}

var (
	errNone = errors.New("unitcache: no unit")
	errSeal = errors.New("unitcache: the unit's seal does not hold")
)

// Spec is everything one compilation depends on besides the build: the language, the file name the
// code reports, the source, and the language's compile options (built with Options).
type Spec struct {
	Lang    bytecode.Lang
	Name    string
	Source  string
	Options []byte
}

// Key is the key of the unit s compiles to in this build.
func (s Spec) Key() Key {
	h := sha256.New()
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], bytecode.BuildFingerprint())
	h.Write(n[:])
	binary.LittleEndian.PutUint64(n[:], uint64(s.Lang))
	h.Write(n[:])
	for _, f := range [...]string{s.Name, s.Source, string(s.Options)} {
		binary.LittleEndian.PutUint64(n[:], uint64(len(f)))
		h.Write(n[:])
		h.Write([]byte(f))
	}
	var k Key
	h.Sum(k[:0])
	return k
}

// Load is the unit st holds for s, nil when it holds none this build can run: what it holds goes
// through warpfile.DecodeCode (or, sealed, DecodeCompiled), and must be code of s's language compiled from s's source.
func Load(st Store, s Spec) *bytecode.Artifact {
	a, err := decode(st, s.Key())
	if err != nil || a.Lang != s.Lang || a.Source != s.Source {
		return nil
	}
	return a
}

// LoadKey is the unit st holds under k, nil when it holds none this build can run: code of language
// lang that reports the file name name. Whether it is current is for whoever names k to know.
func LoadKey(st Store, k Key, lang bytecode.Lang, name string) *bytecode.Artifact {
	a, err := decode(st, k)
	if err != nil || a.Lang != lang || a.SourceName != name {
		return nil
	}
	return a
}

// SaveSync gives st the unit a compiled from s, stored when it returns when st is a SyncStore, and
// returns its key. An error is a unit that may not be stored.
func SaveSync(st Store, s Spec, a *bytecode.Artifact) (Key, error) {
	k := s.Key()
	data, err := encode(st, k, a)
	if err != nil {
		return k, err
	}
	if ss, ok := st.(SyncStore); ok {
		return k, ss.PutSync(k, data)
	}
	st.Put(k, data)
	return k, nil
}

// Save gives st the unit a compiled from s.
func Save(st Store, s Spec, a *bytecode.Artifact) {
	k := s.Key()
	if data, err := encode(st, k, a); err == nil {
		st.Put(k, data)
	}
}

// Options builds a Spec's Options: each field is appended length-prefixed, so no two sequences of
// fields build the same bytes.
type Options struct{ b []byte }

// Num appends a number.
func (o *Options) Num(v uint64) *Options {
	o.b = binary.LittleEndian.AppendUint64(o.b, v)
	return o
}

// Str appends a string.
func (o *Options) Str(s string) *Options {
	o.Num(uint64(len(s)))
	o.b = append(o.b, s...)
	return o
}

// Bool appends a flag.
func (o *Options) Bool(v bool) *Options {
	if v {
		return o.Num(1)
	}
	return o.Num(0)
}

// Bytes is the options built.
func (o *Options) Bytes() []byte { return o.b }
