package runtime

import (
	"crypto/md5"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha3"
	"crypto/sha512"
	"crypto/subtle"
	"encoding"
	"encoding/binary"
	"encoding/hex"
	"hash"
	"math"
	"math/bits"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// The hash modules are docs/56 §7.71, CPython 3.12's in its default build: _hashlib as OpenSSL
// provides it (HASH, HASHXOF, HMAC, pbkdf2_hmac, scrypt, compare_digest) and the builtin _md5,
// _sha1, _sha2, _sha3 and _blake2, over Go's hashes and blake2.go. A hash object keeps its state
// in its native record as the bytes the Go hash marshals to, so copy() copies bytes. CPython's
// hashlib.py and hmac.py run over them.

// hashState is a Go hash whose state marshals to bytes.
type hashState interface {
	Write([]byte) (int, error)
	encoding.BinaryMarshaler
	encoding.BinaryUnmarshaler
}

type hashAlgo struct {
	name          string
	digest, block int
	xof           bool
	mk            func() hashState
	// The sha3 objects' _capacity_bits, _rate_bits and _suffix.
	capacity, rate int
	suffix         byte
}

func sha3Algo(name string, digest int, xof bool, mk func() hashState) *hashAlgo {
	rate := 200 - 2*digest
	suffix := byte(6)
	if xof {
		rate, suffix = 200-2*digest, 0x1f
	}
	a := &hashAlgo{name: name, digest: digest, block: rate, xof: xof, mk: mk, capacity: 1600 - 8*rate, rate: 8 * rate, suffix: suffix}
	if xof {
		a.digest = 0
	}
	return a
}

// md5sha1 is OpenSSL's md5-sha1: both digests, concatenated.
type md5sha1 struct{ m, s hash.Hash }

func newMD5SHA1() *md5sha1 { return &md5sha1{md5.New(), sha1.New()} }

func (h *md5sha1) Write(p []byte) (int, error) {
	h.m.Write(p)
	return h.s.Write(p)
}
func (h *md5sha1) Sum(b []byte) []byte { return h.s.Sum(h.m.Sum(b)) }
func (h *md5sha1) MarshalBinary() ([]byte, error) {
	a, err := h.m.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return nil, err
	}
	b, err := h.s.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return nil, err
	}
	return append(binary.LittleEndian.AppendUint32(nil, uint32(len(a))), append(a, b...)...), nil
}
func (h *md5sha1) UnmarshalBinary(d []byte) error {
	n := int(binary.LittleEndian.Uint32(d))
	if err := h.m.(encoding.BinaryUnmarshaler).UnmarshalBinary(d[4 : 4+n]); err != nil {
		return err
	}
	return h.s.(encoding.BinaryUnmarshaler).UnmarshalBinary(d[4+n:])
}

func goHash(h hash.Hash) hashState { return h.(hashState) }

var hashAlgos = map[string]*hashAlgo{}

func init() {
	for _, a := range []*hashAlgo{
		{name: "md5", digest: 16, block: 64, mk: func() hashState { return goHash(md5.New()) }},
		{name: "sha1", digest: 20, block: 64, mk: func() hashState { return goHash(sha1.New()) }},
		{name: "sha224", digest: 28, block: 64, mk: func() hashState { return goHash(sha256.New224()) }},
		{name: "sha256", digest: 32, block: 64, mk: func() hashState { return goHash(sha256.New()) }},
		{name: "sha384", digest: 48, block: 128, mk: func() hashState { return goHash(sha512.New384()) }},
		{name: "sha512", digest: 64, block: 128, mk: func() hashState { return goHash(sha512.New()) }},
		{name: "sha512_224", digest: 28, block: 128, mk: func() hashState { return goHash(sha512.New512_224()) }},
		{name: "sha512_256", digest: 32, block: 128, mk: func() hashState { return goHash(sha512.New512_256()) }},
		{name: "md5-sha1", digest: 36, block: 64, mk: func() hashState { return newMD5SHA1() }},
		sha3Algo("sha3_224", 28, false, func() hashState { return sha3.New224() }),
		sha3Algo("sha3_256", 32, false, func() hashState { return sha3.New256() }),
		sha3Algo("sha3_384", 48, false, func() hashState { return sha3.New384() }),
		sha3Algo("sha3_512", 64, false, func() hashState { return sha3.New512() }),
		sha3Algo("shake_128", 16, true, func() hashState { return sha3.NewSHAKE128() }),
		sha3Algo("shake_256", 32, true, func() hashState { return sha3.NewSHAKE256() }),
		{name: "blake2b", digest: 64, block: 128, mk: func() hashState { return newBlake2(false, blake2Params{digestSize: 64, fanout: 1, depth: 1}, nil) }},
		{name: "blake2s", digest: 32, block: 64, mk: func() hashState { return newBlake2(true, blake2Params{digestSize: 32, fanout: 1, depth: 1}, nil) }},
		{name: "ripemd160", digest: 20, block: 64, mk: func() hashState { return newRIPEMD160() }},
		{name: "sm3", digest: 32, block: 64, mk: func() hashState { return newSM3() }},
	} {
		hashAlgos[a.name] = a
	}
}

// opensslNames are the names _hashlib.new takes besides the canonical ones, as OpenSSL's digest
// lookup knows them; lookup is case-insensitive.
var opensslNames = map[string]string{"sha2-224": "sha224", "sha2-256": "sha256", "sha2-384": "sha384", "sha2-512": "sha512",
	"sha512-224": "sha512_224", "sha512-256": "sha512_256", "sha2-512/224": "sha512_224", "sha2-512/256": "sha512_256",
	"sha3-224": "sha3_224", "sha3-256": "sha3_256", "sha3-384": "sha3_384", "sha3-512": "sha3_512",
	"shake128": "shake_128", "shake256": "shake_256", "blake2b512": "blake2b", "blake2s256": "blake2s", "ssl3-md5": "md5",
	"ssl3-sha1": "sha1", "rmd160": "ripemd160", "ripemd": "ripemd160", "ripemd-160": "ripemd160"}

// opensslMeths is openssl_md_meth_names: the digests _hashlib provides.
var opensslMeths = []string{"blake2b", "blake2s", "md5", "md5-sha1", "ripemd160", "sha1", "sha224", "sha256", "sha384",
	"sha3_224", "sha3_256", "sha3_384", "sha3_512", "sha512", "sha512_224", "sha512_256", "shake_128", "shake_256", "sm3"}

func opensslAlgo(name string) (*hashAlgo, bool) {
	n := strings.ToLower(name)
	if c, ok := opensslNames[n]; ok {
		n = c
	}
	a, ok := hashAlgos[n]
	return a, ok
}

// Hash record fields after the kind: the algorithm's name, the state, which Python type the object
// is (hfOpenSSL...), and an HMAC's outer state.
const (
	hsName = iota
	hsState
	hsFlavor
	hsOuter
)

const (
	hfOpenSSL = iota
	hfBuiltin
	hfHMAC
)

func (r *Runtime) hashData(v Value) ([]byte, error) {
	u, err := r.bufferOf(v)
	if err != nil {
		return nil, err
	}
	switch u = r.unwrap(u); u[0] {
	case value.KindString:
		return nil, raise("TypeError", "Strings must be encoded before hashing")
	case model.KBytes, model.KByteArray, model.KMemView:
		return r.ioBuffer(u, "")
	}
	return nil, raise("TypeError", "object supporting the buffer API required")
}

func marshalState(h hashState) []byte {
	b, err := h.MarshalBinary()
	if err != nil {
		panic(err)
	}
	return b
}

func (r *Runtime) loadState(a *hashAlgo, st mem.Ref, field int) hashState {
	h := a.mk()
	if err := h.UnmarshalBinary([]byte(r.bytesOf(r.ioField(st, field)))); err != nil {
		panic(err)
	}
	return h
}

// newHashObj makes an object of class cls for algorithm a over state h.
func (r *Runtime) newHashObj(cls Value, a *hashAlgo, flavor int, h hashState, outer hashState) (Value, error) {
	name, err := r.newStr(a.name)
	if err != nil {
		return Value{}, err
	}
	r.hold(name)
	state, err := r.newBytes(string(marshalState(h)))
	if err != nil {
		return Value{}, err
	}
	r.hold(state)
	out := None
	if outer != nil {
		if out, err = r.newBytes(string(marshalState(outer))); err != nil {
			return Value{}, err
		}
		r.hold(out)
	}
	return r.ioNew(cls, ioHash, name, state, rawInt(int64(flavor)), out)
}

func (r *Runtime) hashSelf(v Value, method string) (mem.Ref, *hashAlgo, error) {
	st, err := r.ioState(v, ioHash, method)
	if err != nil {
		return 0, nil, err
	}
	return st, hashAlgos[r.m.ReadString(mem.Ref(r.ioField(st, hsName)[1]))], nil
}

// hashSum is the digest of the object's state, length bytes for an XOF.
func (r *Runtime) hashSum(st mem.Ref, a *hashAlgo, length int) []byte {
	h := r.loadState(a, st, hsState)
	if r.ioInt(st, hsFlavor) == hfHMAC {
		inner := h.(hash.Hash).Sum(nil)
		outer := r.loadState(a, st, hsOuter)
		outer.Write(inner)
		return outer.(hash.Hash).Sum(nil)
	}
	if a.xof {
		out := make([]byte, length)
		h.(interface{ Read([]byte) (int, error) }).Read(out)
		return out
	}
	return h.(interface{ Sum([]byte) []byte }).Sum(nil)
}

// hmacStates is HMAC's two keyed states: the inner one after the key xor ipad, the outer one after
// the key xor opad.
func hmacStates(a *hashAlgo, key []byte) (hashState, hashState) {
	if len(key) > a.block {
		k := a.mk()
		k.Write(key)
		key = k.(hash.Hash).Sum(nil)
	}
	ipad, opad := make([]byte, a.block), make([]byte, a.block)
	copy(ipad, key)
	copy(opad, key)
	for i := range ipad {
		ipad[i] ^= 0x36
		opad[i] ^= 0x5c
	}
	in, out := a.mk(), a.mk()
	in.Write(ipad)
	out.Write(opad)
	return in, out
}

func (r *Runtime) unsupportedDigest() error {
	msg, err := r.newStr("[digital envelope routines] unsupported")
	if err != nil {
		return err
	}
	exc, err := r.call(r.hostClasses["_hashlib.UnsupportedDigestmodError"], []Value{msg})
	if err != nil {
		return err
	}
	return r.excError(exc)
}

func (r *Runtime) hashClasses() error {
	if _, ok := r.hostClasses["_hashlib.HASH"]; ok {
		return nil
	}
	_, err := r.importModule("_hashlib")
	return err
}

// hashKw is a constructor's arguments: the data (positional or the keyword dataName, "" when the
// data is positional only), usedforsecurity, and the keywords extra names; fn names the function in
// errors.
func (r *Runtime) hashKw(fn, dataName string, args []Value, kwn []string, kwv []Value, extra []string) (Value, map[string]Value, error) {
	if len(args) > 1 {
		return Value{}, nil, raise("TypeError", "%s() takes at most 1 positional argument (%d given)", fn, len(args))
	}
	data := Value{}
	if len(args) == 1 {
		data = args[0]
	}
	kw := map[string]Value{}
	for i, k := range kwn {
		switch {
		case k == dataName && dataName != "":
			if data[0] != 0 {
				return Value{}, nil, raise("TypeError", "argument for %s() given by name ('%s') and position (1)", fn, k)
			}
			data = kwv[i]
		case k == "usedforsecurity" || indexOf(extra, k) >= 0:
			kw[k] = kwv[i]
		default:
			return Value{}, nil, raise("TypeError", "'%s' is an invalid keyword argument for %s()", k, fn)
		}
	}
	return data, kw, nil
}

// hashNew makes an object of cls for a with data hashed.
func (r *Runtime) hashNew(cls Value, a *hashAlgo, flavor int, data Value) (Value, error) {
	h := a.mk()
	if data[0] != 0 && data[0] != model.KNone {
		b, err := r.hashData(data)
		if err != nil {
			return Value{}, err
		}
		h.Write(b)
	}
	return r.newHashObj(cls, a, flavor, h, nil)
}

// compareDigest is compare_digest: two ASCII strs or two bytes-like objects, in time independent of
// where they differ.
func (r *Runtime) compareDigest(a, b Value) (Value, error) {
	ua, err := r.bufferOf(a)
	if err != nil {
		return Value{}, err
	}
	ub, err := r.bufferOf(b)
	if err != nil {
		return Value{}, err
	}
	ua, ub = r.unwrap(ua), r.unwrap(ub)
	var x, y []byte
	switch {
	case ua[0] == value.KindString && ub[0] == value.KindString:
		sx, sy := r.m.ReadString(mem.Ref(ua[1])), r.m.ReadString(mem.Ref(ub[1]))
		if !isASCII(sx) || !isASCII(sy) {
			return Value{}, raise("TypeError", "comparing strings with non-ASCII characters is not supported")
		}
		x, y = []byte(sx), []byte(sy)
	default:
		// Neither a buffer: the combination is refused; else each must give one.
		isBuf := func(u Value) bool { return u[0] == model.KBytes || u[0] == model.KByteArray || u[0] == model.KMemView }
		if !isBuf(ua) && !isBuf(ub) {
			return Value{}, raise("TypeError", "unsupported operand types(s) or combination of types: '%s' and '%s'", r.typeName(a), r.typeName(b))
		}
		var err error
		if x, err = r.ioBuffer(ua, ""); err != nil {
			return Value{}, err
		}
		if y, err = r.ioBuffer(ub, ""); err != nil {
			return Value{}, err
		}
	}
	return Bool(subtle.ConstantTimeCompare(x, y) == 1), nil
}

// hashDigestMod is hmac's digestmod: a name, or an openssl_* constructor (_constructors).
func (r *Runtime) hashDigestMod(v Value) (*hashAlgo, error) {
	if v[0] == model.KNone || v[0] == 0 {
		return nil, raise("TypeError", "Missing required parameter 'digestmod'.")
	}
	name := ""
	if v[0] == value.KindString {
		name = r.m.ReadString(mem.Ref(v[1]))
	} else if v[0] == model.KBuiltin {
		for n, id := range opensslCtorIDs {
			if uint64(id) == v[1] {
				name = n
			}
		}
	}
	a, ok := opensslAlgo(name)
	if !ok || name == "" {
		return nil, r.unsupportedDigest()
	}
	return a, nil
}

var opensslCtorIDs = map[string]int{}

// scryptKey is RFC 7914's scrypt over PBKDF2-HMAC-SHA256.
func scryptKey(password, salt []byte, n, rr, p, dklen int) ([]byte, error) {
	b, err := pbkdf2.Key(sha256.New, string(password), salt, 1, p*128*rr)
	if err != nil {
		return nil, err
	}
	x := make([]uint32, 32*rr)
	v := make([]uint32, 32*rr*n)
	tmp := make([]uint32, 16)
	for i := 0; i < p; i++ {
		block := b[i*128*rr : (i+1)*128*rr]
		for j := range x {
			x[j] = binary.LittleEndian.Uint32(block[4*j:])
		}
		for j := 0; j < n; j++ {
			copy(v[j*32*rr:], x)
			blockMix(tmp, x, rr)
		}
		for j := 0; j < n; j++ {
			k := int(x[(2*rr-1)*16]) & (n - 1)
			for l := range x {
				x[l] ^= v[k*32*rr+l]
			}
			blockMix(tmp, x, rr)
		}
		for j := range x {
			binary.LittleEndian.PutUint32(block[4*j:], x[j])
		}
	}
	return pbkdf2.Key(sha256.New, string(password), b, 1, dklen)
}

func blockMix(tmp, b []uint32, rr int) {
	copy(tmp, b[(2*rr-1)*16:])
	y := make([]uint32, len(b))
	for i := 0; i < 2*rr; i++ {
		for j := 0; j < 16; j++ {
			tmp[j] ^= b[i*16+j]
		}
		salsa208(tmp)
		dst := (i/2)*16 + (i%2)*rr*16
		copy(y[dst:], tmp)
	}
	copy(b, y)
}

func salsa208(b []uint32) {
	var x [16]uint32
	copy(x[:], b)
	for i := 0; i < 8; i += 2 {
		x[4] ^= bits.RotateLeft32(x[0]+x[12], 7)
		x[8] ^= bits.RotateLeft32(x[4]+x[0], 9)
		x[12] ^= bits.RotateLeft32(x[8]+x[4], 13)
		x[0] ^= bits.RotateLeft32(x[12]+x[8], 18)
		x[9] ^= bits.RotateLeft32(x[5]+x[1], 7)
		x[13] ^= bits.RotateLeft32(x[9]+x[5], 9)
		x[1] ^= bits.RotateLeft32(x[13]+x[9], 13)
		x[5] ^= bits.RotateLeft32(x[1]+x[13], 18)
		x[14] ^= bits.RotateLeft32(x[10]+x[6], 7)
		x[2] ^= bits.RotateLeft32(x[14]+x[10], 9)
		x[6] ^= bits.RotateLeft32(x[2]+x[14], 13)
		x[10] ^= bits.RotateLeft32(x[6]+x[2], 18)
		x[3] ^= bits.RotateLeft32(x[15]+x[11], 7)
		x[7] ^= bits.RotateLeft32(x[3]+x[15], 9)
		x[11] ^= bits.RotateLeft32(x[7]+x[3], 13)
		x[15] ^= bits.RotateLeft32(x[11]+x[7], 18)
		x[1] ^= bits.RotateLeft32(x[0]+x[3], 7)
		x[2] ^= bits.RotateLeft32(x[1]+x[0], 9)
		x[3] ^= bits.RotateLeft32(x[2]+x[1], 13)
		x[0] ^= bits.RotateLeft32(x[3]+x[2], 18)
		x[6] ^= bits.RotateLeft32(x[5]+x[4], 7)
		x[7] ^= bits.RotateLeft32(x[6]+x[5], 9)
		x[4] ^= bits.RotateLeft32(x[7]+x[6], 13)
		x[5] ^= bits.RotateLeft32(x[4]+x[7], 18)
		x[11] ^= bits.RotateLeft32(x[10]+x[9], 7)
		x[8] ^= bits.RotateLeft32(x[11]+x[10], 9)
		x[9] ^= bits.RotateLeft32(x[8]+x[11], 13)
		x[10] ^= bits.RotateLeft32(x[9]+x[8], 18)
		x[12] ^= bits.RotateLeft32(x[15]+x[14], 7)
		x[13] ^= bits.RotateLeft32(x[12]+x[15], 9)
		x[14] ^= bits.RotateLeft32(x[13]+x[12], 13)
		x[15] ^= bits.RotateLeft32(x[14]+x[13], 18)
	}
	for i := range b {
		b[i] += x[i]
	}
}

// hashClass describes one Python hash type: its module and name, the algorithms it serves, the
// flavor of object it makes, and whether calling the type itself constructs (the _sha3 and _blake2
// types) and under what name its argument errors appear.
type hashClass struct {
	module, name string
	flavor       int
	ctorName     string // "" for a type without tp_new
	final        bool
}

func (r *Runtime) hashClass(key string) Value { return r.hostClasses[key] }

func init() {
	method := func(name string, fn func(r *Runtime, st mem.Ref, a *hashAlgo, self Value, args []Value) (Value, error)) member {
		return member{name, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, a, err := r.hashSelf(args[0], name)
			if err != nil {
				return Value{}, err
			}
			return fn(r, st, a, args[0], args[1:])
		})}
	}
	update := method("update", func(r *Runtime, st mem.Ref, a *hashAlgo, self Value, args []Value) (Value, error) {
		if err := arity("update", args, 1, 1); err != nil {
			return Value{}, err
		}
		b, err := r.hashData(args[0])
		if err != nil {
			return Value{}, err
		}
		h := r.loadState(a, st, hsState)
		h.Write(b)
		state, err := r.newBytes(string(marshalState(h)))
		if err != nil {
			return Value{}, err
		}
		r.setField(st, 1+hsState, state)
		return None, nil
	})
	xofLength := func(r *Runtime, args []Value, fn string) (int, error) {
		if len(args) == 0 {
			return 0, raise("TypeError", "%s() missing required argument 'length' (pos 1)", fn)
		}
		if err := arity(fn, args, 1, 1); err != nil {
			return 0, err
		}
		n, err := r.toIndex(args[0])
		if err != nil {
			return 0, err
		}
		x := r.intOf(n)
		if x.Sign() < 0 {
			return 0, raise("ValueError", "value must be positive")
		}
		if !x.IsInt64() || x.Int64() >= 1<<29 {
			return 0, raise("ValueError", "length is too large")
		}
		return int(x.Int64()), nil
	}
	digest := method("digest", func(r *Runtime, st mem.Ref, a *hashAlgo, self Value, args []Value) (Value, error) {
		n := 0
		if a.xof && r.ioInt(st, hsFlavor) != hfHMAC {
			var err error
			if n, err = xofLength(r, args, "digest"); err != nil {
				return Value{}, err
			}
		} else if err := arity("digest", args, 0, 0); err != nil {
			return Value{}, err
		}
		return r.newBytes(string(r.hashSum(st, a, n)))
	})
	hexdigest := method("hexdigest", func(r *Runtime, st mem.Ref, a *hashAlgo, self Value, args []Value) (Value, error) {
		n := 0
		if a.xof && r.ioInt(st, hsFlavor) != hfHMAC {
			var err error
			if n, err = xofLength(r, args, "hexdigest"); err != nil {
				return Value{}, err
			}
		} else if err := arity("hexdigest", args, 0, 0); err != nil {
			return Value{}, err
		}
		return r.newStr(hex.EncodeToString(r.hashSum(st, a, n)))
	})
	cp := method("copy", func(r *Runtime, st mem.Ref, a *hashAlgo, self Value, args []Value) (Value, error) {
		if err := arity("copy", args, 0, 0); err != nil {
			return Value{}, err
		}
		var outer hashState
		if r.ioInt(st, hsFlavor) == hfHMAC {
			outer = r.loadState(a, st, hsOuter)
		}
		return r.newHashObj(r.classOf(self), a, r.ioInt(st, hsFlavor), r.loadState(a, st, hsState), outer)
	})
	attr := func(name string, fn func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error)) nativeAttr {
		return nativeAttr{name, false, methodFn(name, func(r *Runtime, args []Value) (Value, error) {
			st, a, err := r.hashSelf(args[0], name)
			if err != nil {
				return Value{}, err
			}
			return fn(r, st, a)
		}), -1}
	}
	digestSize := attr("digest_size", func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error) {
		if a.name == "blake2b" || a.name == "blake2s" {
			return Int(int64(r.loadState(a, st, hsState).(*blake2).outlen)), nil
		}
		return Int(int64(a.digest)), nil
	})
	blockSize := attr("block_size", func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error) {
		return Int(int64(a.block)), nil
	})
	nameAttr := attr("name", func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error) {
		if r.ioInt(st, hsFlavor) == hfHMAC {
			return r.newStr("hmac-" + a.name)
		}
		return r.ioField(st, hsName), nil
	})
	hashRepr := member{"__repr__", methodFn("__repr__", func(r *Runtime, args []Value) (Value, error) {
		st, a, err := r.hashSelf(args[0], "__repr__")
		if err != nil {
			return Value{}, err
		}
		if r.ioInt(st, hsFlavor) == hfHMAC {
			return r.newStr("<" + a.name + " HMAC object @ " + idHex(args[0]) + ">")
		}
		return r.newStr("<" + a.name + " _hashlib.HASH object @ " + idHex(args[0]) + ">")
	})}
	common := []member{update, digest, hexdigest, cp}
	commonAttrs := []nativeAttr{digestSize, blockSize, nameAttr}

	// The constructors: _hashlib's openssl_* and new, the builtin modules' functions and types.
	opensslCtor := func(name string) {
		fn := "openssl_" + name
		id := modFn("_hashlib", fn, nil)
		opensslCtorIDs[name] = id
		ctor := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			data, _, err := r.hashKw(fn, "string", args, kwn, kwv, nil)
			if err != nil {
				return Value{}, err
			}
			if err := r.hashClasses(); err != nil {
				return Value{}, err
			}
			a := hashAlgos[name]
			cls := r.hashClass("_hashlib.HASH")
			if a.xof {
				cls = r.hashClass("_hashlib.HASHXOF")
			}
			return r.hashNew(cls, a, hfOpenSSL, data)
		}
		builtins[id].fn = func(r *Runtime, args []Value) (Value, error) { return ctor(r, args, nil, nil) }
		builtins[id].kw = ctor
	}
	for _, n := range []string{"md5", "sha1", "sha224", "sha256", "sha384", "sha512", "sha3_224", "sha3_256", "sha3_384",
		"sha3_512", "shake_128", "shake_256"} {
		opensslCtor(n)
	}
	newID := modFn("_hashlib", "new", nil)
	newKw := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		name := Value{}
		if len(args) > 0 {
			name, args = args[0], args[1:]
		}
		var rkwn []string
		var rkwv []Value
		for i, k := range kwn {
			if k == "name" && name[0] == 0 {
				name = kwv[i]
				continue
			}
			rkwn, rkwv = append(rkwn, k), append(rkwv, kwv[i])
		}
		if name[0] == 0 {
			return Value{}, raise("TypeError", "new() missing required argument 'name' (pos 1)")
		}
		if name = r.unwrap(name); name[0] != value.KindString {
			return Value{}, raise("TypeError", "name must be a string")
		}
		data, _, err := r.hashKw("new", "string", args, rkwn, rkwv, nil)
		if err != nil {
			return Value{}, err
		}
		if err := r.hashClasses(); err != nil {
			return Value{}, err
		}
		a, ok := opensslAlgo(r.m.ReadString(mem.Ref(name[1])))
		if !ok {
			return Value{}, r.unsupportedDigest()
		}
		cls := r.hashClass("_hashlib.HASH")
		if a.xof {
			cls = r.hashClass("_hashlib.HASHXOF")
		}
		return r.hashNew(cls, a, hfOpenSSL, data)
	}
	builtins[newID].fn = func(r *Runtime, args []Value) (Value, error) { return newKw(r, args, nil, nil) }
	builtins[newID].kw = newKw

	// The builtin modules' constructor functions (_md5.md5 ...), which make the module's type.
	builtinFn := func(module, name, typeKey string) {
		id := modFn(module, name, nil)
		ctor := func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			data, _, err := r.hashKw(name, "string", args, kwn, kwv, nil)
			if err != nil {
				return Value{}, err
			}
			if _, err := r.importModule(module); err != nil {
				return Value{}, err
			}
			return r.hashNew(r.hashClass(typeKey), hashAlgos[name], hfBuiltin, data)
		}
		builtins[id].fn = func(r *Runtime, args []Value) (Value, error) { return ctor(r, args, nil, nil) }
		builtins[id].kw = ctor
	}
	builtinFn("_md5", "md5", "_md5.md5")
	builtinFn("_sha1", "sha1", "_sha1.sha1")
	for _, n := range []string{"sha224", "sha256", "sha384", "sha512"} {
		builtinFn("_sha2", n, "_sha2.SHA"+n[3:]+"Type")
	}

	// sha3's types construct; CPython's argument clinic names every one sha3_224 in its errors.
	sha3New := func(name string) member {
		return member{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 || !isClass(args[0]) {
				return Value{}, raise("TypeError", "%s.__new__(X): X is not a type object", name)
			}
			data, _, err := r.hashKw("sha3_224", "", args[1:], kwn, kwv, nil)
			if err != nil {
				return Value{}, err
			}
			return r.hashNew(args[0], hashAlgos[name], hfBuiltin, data)
		})}
	}
	sha3Attrs := []nativeAttr{
		attr("_capacity_bits", func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error) { return Int(int64(a.capacity)), nil }),
		attr("_rate_bits", func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error) { return Int(int64(a.rate)), nil }),
		attr("_suffix", func(r *Runtime, st mem.Ref, a *hashAlgo) (Value, error) { return r.newBytes(string([]byte{a.suffix})) }),
	}

	// blake2b and blake2s construct with their parameter block.
	blake2New := func(name string) member {
		s := name == "blake2s"
		saltSize, keySize, digestMax, offMax := 16, 64, 64, uint64(math.MaxUint64)
		if s {
			saltSize, keySize, digestMax, offMax = 8, 32, 32, 1<<48-1
		}
		return member{"__new__", methodKw("__new__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
			if len(args) == 0 || !isClass(args[0]) {
				return Value{}, raise("TypeError", "%s.__new__(X): X is not a type object", name)
			}
			data, kw, err := r.hashKw(name, "", args[1:], kwn, kwv, []string{"digest_size", "key", "salt", "person", "fanout",
				"depth", "leaf_size", "node_offset", "node_depth", "inner_size", "last_node"})
			if err != nil {
				return Value{}, err
			}
			intOpt := func(k string, dflt int64) (int64, error) {
				v, ok := kw[k]
				if !ok {
					return dflt, nil
				}
				iv, err := r.toIndex(v)
				if err != nil {
					return 0, err
				}
				n := r.intOf(iv)
				if !n.IsInt64() {
					return math.MaxInt64, nil
				}
				return n.Int64(), nil
			}
			bytesOpt := func(k string) ([]byte, error) {
				v, ok := kw[k]
				if !ok {
					return nil, nil
				}
				return r.hashData(v)
			}
			p := blake2Params{}
			ds, err := intOpt("digest_size", int64(digestMax))
			if err != nil {
				return Value{}, err
			}
			if ds < 1 || ds > int64(digestMax) {
				return Value{}, raise("ValueError", "digest_size must be between 1 and %d bytes", digestMax)
			}
			p.digestSize = int(ds)
			if p.salt, err = bytesOpt("salt"); err != nil {
				return Value{}, err
			}
			if len(p.salt) > saltSize {
				return Value{}, raise("ValueError", "maximum salt length is %d bytes", saltSize)
			}
			if p.person, err = bytesOpt("person"); err != nil {
				return Value{}, err
			}
			if len(p.person) > saltSize {
				return Value{}, raise("ValueError", "maximum person length is %d bytes", saltSize)
			}
			fanout, err := intOpt("fanout", 1)
			if err != nil {
				return Value{}, err
			}
			if fanout < 0 || fanout > 255 {
				return Value{}, raise("ValueError", "fanout must be between 0 and 255")
			}
			depth, err := intOpt("depth", 1)
			if err != nil {
				return Value{}, err
			}
			if depth <= 0 || depth > 255 {
				return Value{}, raise("ValueError", "depth must be between 1 and 255")
			}
			p.fanout, p.depth = int(fanout), int(depth)
			if v, ok := kw["leaf_size"]; ok {
				n, err := r.blake2Unsigned(v)
				if err != nil {
					return Value{}, err
				}
				if n > math.MaxUint32 {
					return Value{}, raise("OverflowError", "leaf_size is too large")
				}
				p.leafSize = uint32(n)
			}
			if v, ok := kw["node_offset"]; ok {
				n, err := r.blake2Unsigned(v)
				if err != nil {
					return Value{}, err
				}
				if n > offMax {
					return Value{}, raise("OverflowError", "node_offset is too large")
				}
				p.nodeOffset = n
			}
			nd, err := intOpt("node_depth", 0)
			if err != nil {
				return Value{}, err
			}
			if nd < 0 || nd > 255 {
				return Value{}, raise("ValueError", "node_depth must be between 0 and 255")
			}
			is, err := intOpt("inner_size", 0)
			if err != nil {
				return Value{}, err
			}
			if is < 0 || is > int64(digestMax) {
				return Value{}, raise("ValueError", "inner_size must be between 0 and is %d", digestMax)
			}
			p.nodeDepth, p.innerSize = int(nd), int(is)
			if v, ok := kw["last_node"]; ok {
				if p.lastNode, err = r.truth(v); err != nil {
					return Value{}, err
				}
			}
			key, err := bytesOpt("key")
			if err != nil {
				return Value{}, err
			}
			if len(key) > keySize {
				return Value{}, raise("ValueError", "maximum key length is %d bytes", keySize)
			}
			h := newBlake2(s, p, key)
			if data[0] != 0 {
				b, err := r.hashData(data)
				if err != nil {
					return Value{}, err
				}
				h.Write(b)
			}
			return r.newHashObj(args[0], hashAlgos[name], hfBuiltin, h, nil)
		})}
	}

	classes := []struct {
		hc      hashClass
		members []member
		attrs   []nativeAttr
		consts  []moduleConst
		base    string
	}{
		{hc: hashClass{"_hashlib", "HASH", hfOpenSSL, "", false}, members: append([]member{hashRepr}, common...), attrs: commonAttrs},
		{hc: hashClass{"_hashlib", "HASHXOF", hfOpenSSL, "", true}, members: []member{digest, hexdigest}, attrs: []nativeAttr{digestSize}, base: "_hashlib.HASH"},
		{hc: hashClass{"_hashlib", "HMAC", hfHMAC, "", true}, members: append([]member{hashRepr}, common...), attrs: commonAttrs},
		{hc: hashClass{"_md5", "md5", hfBuiltin, "", true}, members: common, attrs: commonAttrs},
		{hc: hashClass{"_sha1", "sha1", hfBuiltin, "", true}, members: common, attrs: commonAttrs},
	}
	for _, n := range []string{"224", "256", "384", "512"} {
		classes = append(classes, struct {
			hc      hashClass
			members []member
			attrs   []nativeAttr
			consts  []moduleConst
			base    string
		}{hc: hashClass{"_sha2", "SHA" + n + "Type", hfBuiltin, "", true}, members: common, attrs: commonAttrs})
	}
	for _, n := range []string{"sha3_224", "sha3_256", "sha3_384", "sha3_512", "shake_128", "shake_256"} {
		classes = append(classes, struct {
			hc      hashClass
			members []member
			attrs   []nativeAttr
			consts  []moduleConst
			base    string
		}{hc: hashClass{"_sha3", n, hfBuiltin, n, true}, members: append([]member{sha3New(n)}, common...), attrs: append(append([]nativeAttr(nil), commonAttrs...), sha3Attrs...)})
	}
	for _, n := range []string{"blake2b", "blake2s"} {
		salt, key, dig := int64(16), int64(64), int64(64)
		if n == "blake2s" {
			salt, key, dig = 8, 32, 32
		}
		classes = append(classes, struct {
			hc      hashClass
			members []member
			attrs   []nativeAttr
			consts  []moduleConst
			base    string
		}{hc: hashClass{"_blake2", n, hfBuiltin, n, true}, members: append([]member{blake2New(n)}, common...), attrs: commonAttrs,
			consts: []moduleConst{{"SALT_SIZE", Int(salt)}, {"PERSON_SIZE", Int(salt)}, {"MAX_KEY_SIZE", Int(key)}, {"MAX_DIGEST_SIZE", Int(dig)}}})
	}
	// makeClasses makes module's hash types.
	makeClasses := func(r *Runtime, module string) ([]moduleConst, error) {
		var out []moduleConst
		for _, c := range classes {
			if c.hc.module != module {
				continue
			}
			base := typeValue(tyObject)
			if c.base != "" {
				base = r.hostClasses[c.base]
			}
			cls, err := r.goClass(module, c.hc.name, base, c.members, c.consts...)
			if err != nil {
				return nil, err
			}
			r.hold(cls)
			if err := r.addNativeAttrs(cls, c.attrs); err != nil {
				return nil, err
			}
			if r.hostClasses == nil {
				r.hostClasses = map[string]Value{}
			}
			r.forever(cls)
			r.hostClasses[module+"."+c.hc.name] = cls
			if c.hc.final {
				r.markFinal(cls, module+"."+c.hc.name)
			}
			if c.hc.ctorName == "" {
				r.markNoNew(cls)
			}
			out = append(out, moduleConst{c.hc.name, cls})
		}
		return out, nil
	}

	modFn("_hashlib", "get_fips_mode", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("get_fips_mode", args, 0, 0); err != nil {
			return Value{}, err
		}
		return Int(0), nil
	})
	modFn("_hashlib", "compare_digest", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("compare_digest", args, 2, 2); err != nil {
			return Value{}, err
		}
		return r.compareDigest(args[0], args[1])
	})
	modKw("_hashlib", "pbkdf2_hmac", []string{"hash_name", "password", "salt", "iterations", "dklen"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		get := func(i int, k string) Value {
			if i < len(args) {
				return args[i]
			}
			return kw[k]
		}
		if len(args) > 5 {
			return Value{}, raise("TypeError", "pbkdf2_hmac() takes at most 5 arguments (%d given)", len(args))
		}
		names := []string{"hash_name", "password", "salt", "iterations"}
		for i, k := range names {
			if v := get(i, k); v[0] == 0 {
				return Value{}, raise("TypeError", "pbkdf2_hmac() missing required argument '%s' (pos %d)", k, i+1)
			}
		}
		hn := get(0, "hash_name")
		if r.unwrap(hn)[0] != value.KindString {
			return Value{}, raise("TypeError", "pbkdf2_hmac() argument 'hash_name' must be str, not %s", r.typeName(hn))
		}
		hn = r.unwrap(hn)
		password, err := r.ioBuffer(get(1, "password"), "")
		if err != nil {
			return Value{}, err
		}
		salt, err := r.ioBuffer(get(2, "salt"), "")
		if err != nil {
			return Value{}, err
		}
		it, err := r.toIndex(get(3, "iterations"))
		if err != nil {
			return Value{}, err
		}
		iters := r.intOf(it)
		if iters.Sign() < 1 {
			return Value{}, raise("ValueError", "iteration value must be greater than 0.")
		}
		if !iters.IsInt64() || iters.Int64() > math.MaxInt32 {
			return Value{}, raise("OverflowError", "iteration value is too great.")
		}
		if err := r.hashClasses(); err != nil {
			return Value{}, err
		}
		a, ok := opensslAlgo(r.m.ReadString(mem.Ref(hn[1])))
		if !ok || a.xof {
			return Value{}, r.unsupportedDigest()
		}
		dklen := int64(a.digest)
		if v := get(4, "dklen"); v[0] != 0 && v[0] != model.KNone {
			dv, err := r.toIndex(v)
			if err != nil {
				return Value{}, err
			}
			n := r.intOf(dv)
			if n.Sign() < 1 {
				return Value{}, raise("ValueError", "key length must be greater than 0.")
			}
			if !n.IsInt64() || n.Int64() > math.MaxInt32 {
				return Value{}, raise("OverflowError", "key length is too great.")
			}
			dklen = n.Int64()
		}
		key, err := pbkdf2.Key(func() hash.Hash { return a.mk().(hash.Hash) }, string(password), salt, int(iters.Int64()), int(dklen))
		if err != nil {
			return Value{}, raise("ValueError", "%s", err.Error())
		}
		return r.newBytes(string(key))
	})
	modKw("_hashlib", "scrypt", []string{"password", "salt", "n", "r", "p", "maxmem", "dklen"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if len(args) > 1 {
			return Value{}, raise("TypeError", "scrypt() takes at most 1 positional argument (%d given)", len(args))
		}
		pw := kw["password"]
		if len(args) == 1 {
			pw = args[0]
		}
		if pw[0] == 0 {
			return Value{}, raise("TypeError", "scrypt() missing required argument 'password' (pos 1)")
		}
		password, err := r.ioBuffer(pw, "")
		if err != nil {
			return Value{}, err
		}
		for _, k := range []string{"salt", "n", "r", "p"} {
			if v, ok := kw[k]; !ok || v[0] == model.KNone {
				return Value{}, raise("TypeError", "%s is required", k)
			}
		}
		salt, err := r.ioBuffer(kw["salt"], "")
		if err != nil {
			return Value{}, err
		}
		num := func(k string, dflt int64) (int64, error) {
			v, ok := kw[k]
			if !ok {
				return dflt, nil
			}
			iv, err := r.toIndex(v)
			if err != nil {
				return 0, err
			}
			n := r.intOf(iv)
			if !n.IsInt64() {
				return 0, raise("OverflowError", "Python int too large to convert to C long")
			}
			return n.Int64(), nil
		}
		n, err := num("n", 0)
		if err != nil {
			return Value{}, err
		}
		if n < 2 || n&(n-1) != 0 {
			return Value{}, raise("ValueError", "n must be a power of 2.")
		}
		rr, err := num("r", 0)
		if err != nil {
			return Value{}, err
		}
		p, err := num("p", 0)
		if err != nil {
			return Value{}, err
		}
		maxmem, err := num("maxmem", 0)
		if err != nil {
			return Value{}, err
		}
		if maxmem < 0 || maxmem > math.MaxInt32 {
			return Value{}, raise("ValueError", "maxmem must be positive and smaller than %d", math.MaxInt32)
		}
		dklen, err := num("dklen", 64)
		if err != nil {
			return Value{}, err
		}
		if dklen < 1 || dklen > math.MaxInt32 {
			return Value{}, raise("ValueError", "dklen must be greater than 0 and smaller than %d", math.MaxInt32)
		}
		// EVP_PBE_scrypt's parameter check, then its memory limit (32 MiB when maxmem is 0).
		if rr <= 0 || p <= 0 || uint64(rr)*uint64(p) >= 1<<30 {
			return Value{}, raise("ValueError", "Invalid parameter combination for n, r, p, maxmem.")
		}
		limit := uint64(maxmem)
		if limit == 0 {
			limit = 32 << 20
		}
		need := uint64(p)*128*uint64(rr) + 32*uint64(rr)*(uint64(n)+2)*4
		if need > limit {
			return Value{}, raise("ValueError", "[digital envelope routines] memory limit exceeded")
		}
		key, err := scryptKey(password, salt, int(n), int(rr), int(p), int(dklen))
		if err != nil {
			return Value{}, raise("ValueError", "%s", err.Error())
		}
		return r.newBytes(string(key))
	})
	hmacArgs := func(r *Runtime, key, msg, digestmod Value) (Value, error) {
		k, err := r.ioBuffer(key, "")
		if err != nil {
			return Value{}, err
		}
		if err := r.hashClasses(); err != nil {
			return Value{}, err
		}
		a, err := r.hashDigestMod(digestmod)
		if err != nil {
			return Value{}, err
		}
		if a.xof {
			return Value{}, raise("ValueError", "no reason supplied")
		}
		in, out := hmacStates(a, k)
		if msg[0] != 0 && msg[0] != model.KNone {
			b, err := r.hashData(msg)
			if err != nil {
				return Value{}, err
			}
			in.Write(b)
		}
		return r.newHashObj(r.hashClass("_hashlib.HMAC"), a, hfHMAC, in, out)
	}
	modKw("_hashlib", "hmac_new", []string{"key", "msg", "digestmod"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("hmac_new", args, 0, 3); err != nil {
			return Value{}, err
		}
		pick := func(i int, k string) Value {
			if i < len(args) {
				return args[i]
			}
			return kw[k]
		}
		key := pick(0, "key")
		if key[0] == 0 {
			return Value{}, raise("TypeError", "hmac_new() missing required argument 'key' (pos 1)")
		}
		return hmacArgs(r, key, pick(1, "msg"), pick(2, "digestmod"))
	})
	modKw("_hashlib", "hmac_digest", []string{"key", "msg", "digest"}, func(r *Runtime, args []Value, kw map[string]Value) (Value, error) {
		if err := arity("hmac_digest", args, 0, 3); err != nil {
			return Value{}, err
		}
		pick := func(i int, k string) Value {
			if i < len(args) {
				return args[i]
			}
			return kw[k]
		}
		for i, k := range []string{"key", "msg", "digest"} {
			if pick(i, k)[0] == 0 {
				return Value{}, raise("TypeError", "hmac_digest() missing required argument '%s' (pos %d)", k, i+1)
			}
		}
		h, err := hmacArgs(r, pick(0, "key"), pick(1, "msg"), pick(2, "digest"))
		if err != nil {
			return Value{}, err
		}
		st, a, err := r.hashSelf(h, "digest")
		if err != nil {
			return Value{}, err
		}
		return r.newBytes(string(r.hashSum(st, a, 0)))
	})

	spec("_hashlib").consts = func(r *Runtime) ([]moduleConst, error) {
		bases, err := r.newTuple([]Value{typeValue(typeIDs["ValueError"])})
		if err != nil {
			return nil, err
		}
		unsup, err := r.goClassBases("_hashlib", "UnsupportedDigestmodError", bases, nil)
		if err != nil {
			return nil, err
		}
		r.hold(unsup)
		if r.hostClasses == nil {
			r.hostClasses = map[string]Value{}
		}
		r.forever(unsup)
		r.hostClasses["_hashlib.UnsupportedDigestmodError"] = unsup
		consts, err := makeClasses(r, "_hashlib")
		if err != nil {
			return nil, err
		}
		names := make([]Value, len(opensslMeths))
		for i, n := range opensslMeths {
			if names[i], err = r.newStr(n); err != nil {
				return nil, err
			}
			r.hold(names[i])
		}
		nl, err := r.newList(names)
		if err != nil {
			return nil, err
		}
		r.hold(nl)
		meths, err := r.call(typeValue(tyFrozenset), []Value{nl})
		if err != nil {
			return nil, err
		}
		r.hold(meths)
		ctors, err := r.newDict()
		if err != nil {
			return nil, err
		}
		r.hold(ctors)
		for _, n := range []string{"md5", "sha1", "sha224", "sha256", "sha384", "sha512", "sha3_224", "sha3_256", "sha3_384", "sha3_512", "shake_128", "shake_256"} {
			nv, err := r.newStr(n)
			if err != nil {
				return nil, err
			}
			if err := r.dictSet(mem.Ref(ctors[1]), Value{model.KBuiltin, uint64(opensslCtorIDs[n])}, nv); err != nil {
				return nil, err
			}
		}
		proxy, err := r.newProxy(ctors)
		if err != nil {
			return nil, err
		}
		return append(consts, moduleConst{"UnsupportedDigestmodError", unsup}, moduleConst{"openssl_md_meth_names", meths},
			moduleConst{"_constructors", proxy}), nil
	}
	spec("_md5").consts = func(r *Runtime) ([]moduleConst, error) {
		c, err := makeClasses(r, "_md5")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"MD5Type", c[0].v}}, nil
	}
	spec("_sha1").consts = func(r *Runtime) ([]moduleConst, error) {
		c, err := makeClasses(r, "_sha1")
		if err != nil {
			return nil, err
		}
		return []moduleConst{{"SHA1Type", c[0].v}}, nil
	}
	spec("_sha2").consts = func(r *Runtime) ([]moduleConst, error) { return makeClasses(r, "_sha2") }
	spec("_sha3").consts = func(r *Runtime) ([]moduleConst, error) {
		c, err := makeClasses(r, "_sha3")
		if err != nil {
			return nil, err
		}
		impl, err := r.newStr("HACL")
		if err != nil {
			return nil, err
		}
		return append(c, moduleConst{"implementation", impl}), nil
	}
	spec("_blake2").consts = func(r *Runtime) ([]moduleConst, error) {
		c, err := makeClasses(r, "_blake2")
		if err != nil {
			return nil, err
		}
		return append(c, moduleConst{"BLAKE2B_SALT_SIZE", Int(16)}, moduleConst{"BLAKE2B_PERSON_SIZE", Int(16)},
			moduleConst{"BLAKE2B_MAX_KEY_SIZE", Int(64)}, moduleConst{"BLAKE2B_MAX_DIGEST_SIZE", Int(64)},
			moduleConst{"BLAKE2S_SALT_SIZE", Int(8)}, moduleConst{"BLAKE2S_PERSON_SIZE", Int(8)},
			moduleConst{"BLAKE2S_MAX_KEY_SIZE", Int(32)}, moduleConst{"BLAKE2S_MAX_DIGEST_SIZE", Int(32)}), nil
	}
}

// blake2Unsigned is an unsigned argument of _blake2's: a negative one is a ValueError.
func (r *Runtime) blake2Unsigned(v Value) (uint64, error) {
	iv, err := r.toIndex(v)
	if err != nil {
		return 0, err
	}
	n := r.intOf(iv)
	if n.Sign() < 0 {
		return 0, raise("ValueError", "value must be positive")
	}
	if !n.IsUint64() {
		return 0, raise("OverflowError", "int too big to convert")
	}
	return n.Uint64(), nil
}
