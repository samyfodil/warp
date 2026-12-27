package runtime

import (
	"math"
	"math/big"
	"strings"

	"github.com/samyfodil/warp/internal/mem"
	"github.com/samyfodil/warp/internal/py/model"
	"github.com/samyfodil/warp/internal/value"
)

// _io.TextIOWrapper, as Modules/_io/textio.c: text over a buffered binary stream, encoding through
// the codec's incremental encoder and decoder (UTF-8 natively), universal newlines through
// IncrementalNewlineDecoder's rules, writes gathered into pending bytes as C does, and tell()/seek()
// cookies packed as (position, decoder flags, bytes to feed, need EOF, chars to skip) so a position
// inside a multi-byte sequence or a decoded chunk can be restored.

// TextIOWrapper's state fields.
const (
	txBuffer         = iota // the binary buffer, None once detached
	txEncoding              // the encoding name, as given
	txErrors                // the error handler
	txReadNL                // newline as given
	txUniversal             // 1 for universal newlines reading
	txTranslate             // 1 when \r and \r\n read as \n
	txWriteTranslate        // 1 when \n written becomes txWriteNL
	txWriteNL               // what \n is written as
	txLineBuffering         // 1 for line buffering
	txWriteThrough          // 1 for write_through
	txEncoder               // the codec's incremental encoder; None for the native UTF-8 one
	txNativeUTF8            // 1 when the codec is UTF-8, encoded and decoded natively
	txDecoder               // the codec's incremental decoder; None before the first read, or native
	txHasDecoder            // 1 once a decoder exists
	txDecPending            // the native UTF-8 decoder's incomplete trailing bytes
	txNLPendingCR           // the newline decoder's held-back \r
	txNLSeen                // the newline kinds read
	txDecoded               // the decoded text not yet returned: a str
	txDecodedUsed           // code points of it returned
	txSnapshot              // (decoder flags, bytes fed since) for tell(), or None
	txSeekable              // 1 when the buffer is seekable
	txTelling               // 1 while tell() works (not during iteration)
	txHasRead1              // 1 when the buffer has read1
	txB2C                   // bytes per char of the last chunk: a float
	txPending               // bytes written but not yet passed to the buffer: a bytearray
	txOK                    // 1 once __init__ ran
	txDetached              // 1 after detach()
	txChunkSize             // _CHUNK_SIZE
	txEncoderStarted        // 1 once the encoder wrote, for the BOM of a stream reopened mid-file
)

func (r *Runtime) textState(self Value, method string) (mem.Ref, error) {
	st, err := r.ioState(self, ioText, method)
	if err != nil {
		return 0, err
	}
	if r.ioInt(st, txOK) == 0 {
		if r.ioInt(st, txDetached) != 0 {
			return 0, raise("ValueError", "underlying buffer has been detached")
		}
		return 0, raise("ValueError", "I/O operation on uninitialized object")
	}
	return st, nil
}

func (r *Runtime) textBuf(st mem.Ref) Value { return r.ioField(st, txBuffer) }

func (r *Runtime) textStr(st mem.Ref, i int) string {
	s, _ := r.strValue(r.ioField(st, i))
	return s
}

func (r *Runtime) textClosed(st mem.Ref) (bool, error) {
	v, err := r.getAttr(r.textBuf(st), "closed")
	if err != nil {
		return false, err
	}
	return r.truth(v)
}

func (r *Runtime) checkTextClosed(st mem.Ref) error {
	closed, err := r.textClosed(st)
	if err != nil {
		return err
	}
	if closed {
		return raise("ValueError", "I/O operation on closed file.")
	}
	return nil
}

// textFlushPending passes the pending bytes to the buffer.
func (r *Runtime) textFlushPending(st mem.Ref) error {
	pb := mem.Ref(r.ioField(st, txPending).Payload)
	n := r.baLen(pb)
	if n == 0 {
		return nil
	}
	b, err := r.newBytes(string(r.baSlice(pb, 0, n)))
	if err != nil {
		return err
	}
	if err := r.baTruncate(pb, 0); err != nil {
		return err
	}
	_, err = r.callMethod(r.textBuf(st), "write", b)
	return err
}

// textEncode encodes s with the stream's encoder.
func (r *Runtime) textEncode(st mem.Ref, s string) ([]byte, error) {
	errs := r.textStr(st, txErrors)
	if r.ioInt(st, txNativeUTF8) != 0 {
		if errs == "strict" && plainUTF8(s) {
			return []byte(s), nil
		}
		b, err := r.encodeStr(utf8Encoder, s, errs)
		if err != nil {
			return nil, r.uniErr(err)
		}
		return []byte(b), nil
	}
	enc := r.ioField(st, txEncoder)
	if enc.Kind == model.KNone {
		var err error
		if enc, err = r.textMakeEncoder(st); err != nil {
			return nil, err
		}
	}
	sv, err := r.newStr(s)
	if err != nil {
		return nil, err
	}
	b, err := r.callMethod(enc, "encode", sv)
	if err != nil {
		return nil, err
	}
	if b.Kind != model.KBytes {
		return nil, raise("TypeError", "encoder should return a bytes object, not '%s'", r.typeName(b))
	}
	r.ioSetInt(st, txEncoderStarted, 1)
	return []byte(r.bytesOf(b)), nil
}

func (r *Runtime) textMakeEncoder(st mem.Ref) (Value, error) {
	codecs, err := r.importModule("codecs")
	if err != nil {
		return Value{}, err
	}
	mk, err := r.callMethod(codecs, "getincrementalencoder", r.ioField(st, txEncoding))
	if err != nil {
		return Value{}, err
	}
	enc, err := r.call(mk, []Value{r.ioField(st, txErrors)})
	if err != nil {
		return Value{}, err
	}
	r.ioSetField(st, txEncoder, enc)
	return enc, nil
}

// textEnsureDecoder makes the decoder at the first read.
func (r *Runtime) textEnsureDecoder(st mem.Ref) error {
	if r.ioInt(st, txHasDecoder) != 0 {
		return nil
	}
	readable, err := r.callMethod(r.textBuf(st), "readable")
	if err != nil {
		return err
	}
	if ok, _ := r.truth(readable); !ok {
		return r.unsupported("not readable")
	}
	if r.ioInt(st, txNativeUTF8) == 0 {
		codecs, err := r.importModule("codecs")
		if err != nil {
			return err
		}
		mk, err := r.callMethod(codecs, "getincrementaldecoder", r.ioField(st, txEncoding))
		if err != nil {
			return err
		}
		dec, err := r.call(mk, []Value{r.ioField(st, txErrors)})
		if err != nil {
			return err
		}
		r.ioSetField(st, txDecoder, dec)
	}
	empty, err := r.newBytes("")
	if err != nil {
		return err
	}
	r.ioSetField(st, txDecPending, empty)
	r.ioSetInt(st, txHasDecoder, 1)
	return nil
}

// textDecode decodes input with the stream's decoder, then the newline rules.
func (r *Runtime) textDecode(st mem.Ref, input []byte, final bool) (string, error) {
	var out string
	if r.ioInt(st, txNativeUTF8) != 0 {
		data := r.bytesOf(r.ioField(st, txDecPending)) + string(input)
		s, used, err := r.decodeStr(utf8Decoder, data, r.textStr(st, txErrors), final)
		if err != nil {
			return "", r.uniErr(err)
		}
		rest, err := r.newBytes(data[used:])
		if err != nil {
			return "", err
		}
		r.ioSetField(st, txDecPending, rest)
		out = s
	} else {
		b, err := r.newBytes(string(input))
		if err != nil {
			return "", err
		}
		v, err := r.callKw(r.attrOrNil(r.ioField(st, txDecoder), "decode"), []Value{b}, []string{"final"}, []Value{Bool(final)})
		if err != nil {
			return "", err
		}
		text, ok := r.strValue(v)
		if !ok {
			return "", raise("TypeError", "decoder should return a string result, not '%s'", r.typeName(v))
		}
		out = text
	}
	if r.ioInt(st, txUniversal) != 0 {
		pending, seen := r.ioInt(st, txNLPendingCR) != 0, r.ioInt(st, txNLSeen)
		out = newlineDecode(out, final, r.ioInt(st, txTranslate) != 0, &pending, &seen)
		r.ioSetInt(st, txNLPendingCR, b2i(pending))
		r.ioSetInt(st, txNLSeen, seen)
	}
	return out, nil
}

// textDecGetState is the decoder's getstate(): pending bytes and flags, the newline decoder's \r in
// the flags' low bit when universal.
func (r *Runtime) textDecGetState(st mem.Ref) ([]byte, int64, error) {
	var buf []byte
	var flag int64
	if r.ioInt(st, txNativeUTF8) != 0 {
		buf = []byte(r.bytesOf(r.ioField(st, txDecPending)))
	} else {
		state, err := r.callMethod(r.ioField(st, txDecoder), "getstate")
		if err != nil {
			return nil, 0, err
		}
		if state.Kind != model.KTuple || r.tupleLen(mem.Ref(state.Payload)) != 2 {
			return nil, 0, raise("TypeError", "illegal decoder state")
		}
		bv := r.tupleAt(mem.Ref(state.Payload), 0)
		if bv.Kind != model.KBytes {
			return nil, 0, raise("TypeError", "illegal decoder state: the first item must be a bytes object, not '%s'", r.typeName(bv))
		}
		buf = []byte(r.bytesOf(bv))
		f, err := r.indexValue(r.tupleAt(mem.Ref(state.Payload), 1))
		if err != nil {
			return nil, 0, err
		}
		flag, _ = r.int64Of(f)
	}
	if r.ioInt(st, txUniversal) != 0 {
		flag <<= 1
		if r.ioInt(st, txNLPendingCR) != 0 {
			flag |= 1
		}
	}
	return buf, flag, nil
}

// textDecSetState is setstate((buf, flag)).
func (r *Runtime) textDecSetState(st mem.Ref, buf []byte, flag int64) error {
	if r.ioInt(st, txUniversal) != 0 {
		r.ioSetInt(st, txNLPendingCR, int(flag&1))
		flag >>= 1
	}
	if r.ioInt(st, txNativeUTF8) != 0 {
		b, err := r.newBytes(string(buf))
		if err != nil {
			return err
		}
		r.ioSetField(st, txDecPending, b)
		return nil
	}
	b, err := r.newBytes(string(buf))
	if err != nil {
		return err
	}
	t, err := r.newTuple([]Value{b, Int(flag)})
	if err != nil {
		return err
	}
	_, err = r.callMethod(r.ioField(st, txDecoder), "setstate", t)
	return err
}

func (r *Runtime) textDecReset(st mem.Ref) error {
	r.ioSetInt(st, txNLPendingCR, 0)
	r.ioSetInt(st, txNLSeen, 0)
	if r.ioInt(st, txNativeUTF8) != 0 {
		b, err := r.newBytes("")
		if err != nil {
			return err
		}
		r.ioSetField(st, txDecPending, b)
		return nil
	}
	_, err := r.callMethod(r.ioField(st, txDecoder), "reset")
	return err
}

// The decoded text not yet returned, as runes from the used offset.
func (r *Runtime) textDecodedRest(st mem.Ref) []rune {
	rs := runes(r.textStr(st, txDecoded))
	return rs[min(r.ioInt(st, txDecodedUsed), len(rs)):]
}

func (r *Runtime) textSetDecoded(st mem.Ref, s string) error {
	v, err := r.newStr(s)
	if err != nil {
		return err
	}
	r.ioSetField(st, txDecoded, v)
	r.ioSetInt(st, txDecodedUsed, 0)
	return nil
}

// textTakeDecoded returns at most n (all for n < 0) of the decoded text and advances over them.
func (r *Runtime) textTakeDecoded(st mem.Ref, n int) string {
	rest := r.textDecodedRest(st)
	if n < 0 || n > len(rest) {
		n = len(rest)
	}
	r.ioSetInt(st, txDecodedUsed, r.ioInt(st, txDecodedUsed)+n)
	return runeStr(rest[:n])
}

// textReadChunk reads and decodes the buffer's next chunk, keeping the snapshot tell() needs; false
// at end of file.
func (r *Runtime) textReadChunk(st mem.Ref) (bool, error) {
	var decBuf []byte
	var decFlags int64
	telling := r.ioInt(st, txTelling) != 0
	if telling {
		var err error
		if decBuf, decFlags, err = r.textDecGetState(st); err != nil {
			return false, err
		}
	}
	method := "read"
	if r.ioInt(st, txHasRead1) != 0 {
		method = "read1"
	}
	chunk, err := r.callMethod(r.textBuf(st), method, Int(int64(r.ioInt(st, txChunkSize))))
	if err != nil {
		return false, err
	}
	var input []byte
	if chunk, err = r.bufferOf(chunk); err != nil {
		return false, err
	}
	switch chunk.Kind {
	case model.KNone:
	case model.KBytes, model.KByteArray:
		input = []byte(r.bytesOf(chunk))
	case model.KMemView:
		if input, err = r.mvToBytes(chunk); err != nil {
			return false, err
		}
	default:
		return false, raise("TypeError", "underlying %s() should have returned a bytes-like object, not '%s'", method, r.typeName(chunk))
	}
	eof := len(input) == 0
	decoded, err := r.textDecode(st, input, eof)
	if err != nil {
		return false, err
	}
	if err := r.textSetDecoded(st, decoded); err != nil {
		return false, err
	}
	if n := runeCount(decoded); n > 0 {
		r.ioSetField(st, txB2C, Float(float64(len(input))/float64(n)))
	} else {
		r.ioSetField(st, txB2C, Float(0))
	}
	if telling {
		fed, err := r.newBytes(string(decBuf) + string(input))
		if err != nil {
			return false, err
		}
		snap, err := r.newTuple([]Value{Int(decFlags), fed})
		if err != nil {
			return false, err
		}
		r.ioSetField(st, txSnapshot, snap)
	}
	return !eof, nil
}

// cookie packs a tell() position as _pack_cookie.
func (r *Runtime) packCookie(pos, decFlags, bytesToFeed int64, needEOF bool, charsToSkip int64) (Value, error) {
	c := new(big.Int).SetInt64(pos)
	add := func(v int64, shift uint) {
		c.Or(c, new(big.Int).Lsh(big.NewInt(v), shift))
	}
	add(decFlags, 64)
	add(bytesToFeed, 128)
	add(charsToSkip, 192)
	if needEOF {
		add(1, 256)
	}
	return r.newBig(c)
}

func (r *Runtime) unpackCookie(v Value) (pos, decFlags, bytesToFeed int64, needEOF bool, charsToSkip int64, err error) {
	c := new(big.Int).Set(r.bigOf(v))
	mask := new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 64), big.NewInt(1))
	part := func() int64 {
		p := new(big.Int).And(c, mask)
		c.Rsh(c, 64)
		return p.Int64()
	}
	pos, decFlags, bytesToFeed, charsToSkip = part(), part(), part(), part()
	needEOF = c.Sign() != 0
	return
}

// textTell is tell(): the buffer's position less the bytes the decoder still holds, with the
// decoder state and characters to skip that rebuild a position inside the snapshot.
func (r *Runtime) textTell(self Value, st mem.Ref) (Value, error) {
	if err := r.checkTextClosed(st); err != nil {
		return Value{}, err
	}
	if r.ioInt(st, txSeekable) == 0 {
		return Value{}, r.unsupported("underlying stream is not seekable")
	}
	if r.ioInt(st, txTelling) == 0 {
		return Value{}, raise("OSError", "telling position disabled by next() call")
	}
	if _, err := r.callMethod(self, "flush"); err != nil {
		return Value{}, err
	}
	pv, err := r.callMethod(r.textBuf(st), "tell")
	if err != nil {
		return Value{}, err
	}
	pv, err = r.indexValue(pv)
	if err != nil {
		return Value{}, err
	}
	position, _ := r.int64Of(pv)
	snap := r.ioField(st, txSnapshot)
	if r.ioInt(st, txHasDecoder) == 0 || snap.Kind == model.KNone {
		return pv, nil
	}
	f, _ := r.int64Of(r.tupleAt(mem.Ref(snap.Payload), 0))
	decFlags := f
	nextInput := []byte(r.bytesOf(r.tupleAt(mem.Ref(snap.Payload), 1)))
	position -= int64(len(nextInput))
	charsToSkip := int64(r.ioInt(st, txDecodedUsed))
	if charsToSkip == 0 {
		return r.packCookie(position, decFlags, 0, false, 0)
	}
	savedBuf, savedFlags, err := r.textDecGetState(st)
	if err != nil {
		return Value{}, err
	}
	savedCR, savedSeen := r.ioInt(st, txNLPendingCR), r.ioInt(st, txNLSeen)
	restore := func() error {
		if err := r.textDecSetState(st, savedBuf, savedFlags); err != nil {
			return err
		}
		r.ioSetInt(st, txNLSeen, savedSeen)
		if r.ioInt(st, txUniversal) == 0 {
			r.ioSetInt(st, txNLPendingCR, savedCR)
		}
		return nil
	}
	cookie, err := func() (Value, error) {
		b2c := math.Float64frombits(r.ioField(st, txB2C).Payload)
		skipBytes := int64(b2c * float64(charsToSkip))
		skipBack := int64(1)
		for skipBytes > 0 {
			if err := r.textDecSetState(st, nil, decFlags); err != nil {
				return Value{}, err
			}
			s, err := r.textDecode(st, nextInput[:skipBytes], false)
			if err != nil {
				return Value{}, err
			}
			n := int64(runeCount(s))
			if n <= charsToSkip {
				b, d, err := r.textDecGetState(st)
				if err != nil {
					return Value{}, err
				}
				if len(b) == 0 {
					decFlags = d
					charsToSkip -= n
					break
				}
				skipBytes -= int64(len(b))
				skipBack = 1
			} else {
				skipBytes -= skipBack
				skipBack *= 2
			}
		}
		if skipBytes <= 0 {
			skipBytes = 0
			if err := r.textDecSetState(st, nil, decFlags); err != nil {
				return Value{}, err
			}
		}
		startPos, startFlags := position+skipBytes, decFlags
		if charsToSkip == 0 {
			return r.packCookie(startPos, startFlags, 0, false, 0)
		}
		var bytesFed, charsDecoded int64
		needEOF := false
		i := skipBytes
		for ; i < int64(len(nextInput)); i++ {
			bytesFed++
			s, err := r.textDecode(st, nextInput[i:i+1], false)
			if err != nil {
				return Value{}, err
			}
			charsDecoded += int64(runeCount(s))
			b, d, err := r.textDecGetState(st)
			if err != nil {
				return Value{}, err
			}
			if len(b) == 0 && charsDecoded <= charsToSkip {
				startPos += bytesFed
				charsToSkip -= charsDecoded
				startFlags, bytesFed, charsDecoded = d, 0, 0
			}
			if charsDecoded >= charsToSkip {
				break
			}
		}
		if i >= int64(len(nextInput)) {
			s, err := r.textDecode(st, nil, true)
			if err != nil {
				return Value{}, err
			}
			charsDecoded += int64(runeCount(s))
			needEOF = true
			if charsDecoded < charsToSkip {
				return Value{}, raise("OSError", "can't reconstruct logical file position")
			}
		}
		return r.packCookie(startPos, startFlags, bytesFed, needEOF, charsToSkip)
	}()
	// The decoder's setstate runs code, where the exception, which nothing counts, stays alive. One
	// setstate raises goes up with it as its context, as _PyErr_ChainExceptions1 does.
	pe := r.fly(err)
	rerr := restore()
	if rerr != nil && err != nil {
		r.chainContext(rerr, err)
	}
	r.landed(pe)
	if rerr != nil {
		return Value{}, rerr
	}
	return cookie, err
}

// textResetEncoder resets the encoder for a position: setstate(0) mid-file so no BOM is written
// again, reset() at the start.
func (r *Runtime) textResetEncoder(st mem.Ref, position Value) error {
	if r.ioInt(st, txNativeUTF8) != 0 {
		return nil
	}
	enc := r.ioField(st, txEncoder)
	if enc.Kind == model.KNone {
		var err error
		if enc, err = r.textMakeEncoder(st); err != nil {
			if r.errIs(err, "LookupError") {
				return nil
			}
			return err
		}
	}
	if t, _ := r.truth(position); t {
		_, err := r.callMethod(enc, "setstate", Int(0))
		return err
	}
	_, err := r.callMethod(enc, "reset")
	return err
}

// textReadline reads through the next newline the stream recognizes, at most size code points.
func (r *Runtime) textReadline(st mem.Ref, size int) (string, error) {
	if err := r.checkTextClosed(st); err != nil {
		return "", err
	}
	if err := r.textFlushPending(st); err != nil {
		return "", err
	}
	if err := r.textEnsureDecoder(st); err != nil {
		return "", err
	}
	line := []rune(r.textTakeDecoded(st, -1))
	start := 0
	endpos := -1
	readnl := runes(r.textStr(st, txReadNL))
	for {
		switch {
		case r.ioInt(st, txTranslate) != 0:
			for i := start; i < len(line); i++ {
				if line[i] == '\n' {
					endpos = i + 1
					break
				}
			}
			if endpos < 0 {
				start = len(line)
			}
		case r.ioInt(st, txUniversal) != 0:
			for i := start; i < len(line); i++ {
				if line[i] == '\n' {
					endpos = i + 1
					break
				}
				if line[i] == '\r' {
					if i+1 < len(line) {
						if line[i+1] == '\n' {
							endpos = i + 2
						} else {
							endpos = i + 1
						}
						break
					}
					// A \r at the end may start \r\n: read on unless at end of file.
					start = i
					break
				}
				start = i + 1
			}
		default:
			for i := 0; i+len(readnl) <= len(line); i++ {
				if string(line[i:i+len(readnl)]) == string(readnl) {
					endpos = i + len(readnl)
					break
				}
			}
		}
		if endpos >= 0 {
			break
		}
		if size >= 0 && len(line) >= size {
			endpos = size
			break
		}
		more := false
		for {
			ok, err := r.textReadChunk(st)
			if err != nil {
				return "", err
			}
			if len(r.textDecodedRest(st)) > 0 {
				more = true
				break
			}
			if !ok {
				break
			}
		}
		if !more {
			if r.ioInt(st, txUniversal) != 0 && r.ioInt(st, txTranslate) == 0 && len(line) > 0 && line[len(line)-1] == '\r' {
				endpos = len(line)
				break
			}
			if err := r.textSetDecoded(st, ""); err != nil {
				return "", err
			}
			r.ioSetField(st, txSnapshot, None)
			return runeStr(line), nil
		}
		line = append(line, []rune(r.textTakeDecoded(st, -1))...)
	}
	if size >= 0 && endpos > size {
		endpos = size
	}
	r.ioSetInt(st, txDecodedUsed, r.ioInt(st, txDecodedUsed)-(len(line)-endpos))
	return runeStr(line[:endpos]), nil
}

// textConfigure sets the encoding, error handler, newline and buffering, as _configure does.
func (r *Runtime) textConfigure(self Value, st mem.Ref, encoding, errs, newline Value, lineBuffering, writeThrough bool) error {
	codecs, err := r.importModule("codecs")
	if err != nil {
		return err
	}
	info, err := r.callMethod(codecs, "lookup", encoding)
	if err != nil {
		return err
	}
	if isText, err := r.getAttr(info, "_is_text_encoding"); err == nil {
		if t, _ := r.truth(isText); !t {
			return raise("LookupError", "%s is not a text encoding; use codecs.open() to handle arbitrary codecs", r.repr(encoding))
		}
	}
	name, err := r.getAttr(info, "name")
	if err != nil {
		return err
	}
	native := name.Kind == value.KindString && r.m.ReadString(mem.Ref(name.Payload)) == "utf-8"
	r.ioSetField(st, txEncoding, encoding)
	r.ioSetField(st, txErrors, errs)
	r.ioSetField(st, txEncoder, None)
	r.ioSetField(st, txDecoder, None)
	r.ioSetInt(st, txHasDecoder, 0)
	r.ioSetInt(st, txNativeUTF8, b2i(native))
	nl := ""
	if newline.Kind == value.KindString {
		nl = r.m.ReadString(mem.Ref(newline.Payload))
	}
	r.ioSetField(st, txReadNL, newline)
	r.ioSetInt(st, txUniversal, b2i(newline.Kind == model.KNone || nl == ""))
	r.ioSetInt(st, txTranslate, b2i(newline.Kind == model.KNone))
	r.ioSetInt(st, txWriteTranslate, b2i(!(newline.Kind == value.KindString && nl == "")))
	// Without a newline, writes end lines with the platform's separator (the C type's writenl).
	writeNL := nl
	if writeNL == "" {
		writeNL = "\n"
		if r.platform() == "windows" {
			writeNL = "\r\n"
		}
	}
	wnl, err := r.newStr(writeNL)
	if err != nil {
		return err
	}
	r.ioSetField(st, txWriteNL, wnl)
	r.ioSetInt(st, txLineBuffering, b2i(lineBuffering))
	r.ioSetInt(st, txWriteThrough, b2i(writeThrough))
	r.ioSetInt(st, txNLPendingCR, 0)
	r.ioSetInt(st, txNLSeen, 0)
	if r.ioInt(st, txSeekable) != 0 {
		if w, err := r.callMethod(r.textBuf(st), "writable"); err == nil {
			if t, _ := r.truth(w); t {
				pos, err := r.callMethod(r.textBuf(st), "tell")
				if err != nil {
					return err
				}
				if t, _ := r.truth(pos); t && !native {
					if err := r.textResetEncoder(st, pos); err != nil {
						return err
					}
				}
			}
		}
	}
	return nil
}

// checkNewline is _check_newline.
func (r *Runtime) checkNewline(newline Value) error {
	switch newline.Kind {
	case model.KNone:
		return nil
	case value.KindString:
		switch r.m.ReadString(mem.Ref(newline.Payload)) {
		case "", "\n", "\r", "\r\n":
			return nil
		}
		return raise("ValueError", "illegal newline value: %s", r.repr(newline))
	}
	return raise("TypeError", "illegal newline type: %s", r.typeName(newline))
}

// localeEncoding is what encoding "locale" means: warp runs in a UTF-8 locale.
func (r *Runtime) localeEncoding() (Value, error) { return r.newStr("UTF-8") }

func lazyInit33() {
	ioNewDef("TextIOWrapper", func(r *Runtime, args []Value) (Value, error) {
		if len(args) == 0 {
			return Value{}, raise("TypeError", "TextIOWrapper.__new__(): not enough arguments")
		}
		fields := make([]Value, txEncoderStarted+1)
		for i := range fields {
			fields[i] = None
		}
		for _, i := range []int{txUniversal, txTranslate, txWriteTranslate, txLineBuffering, txWriteThrough, txNativeUTF8,
			txHasDecoder, txNLPendingCR, txNLSeen, txDecodedUsed, txSeekable, txTelling, txHasRead1, txOK, txDetached, txEncoderStarted} {
			fields[i] = rawInt(0)
		}
		fields[txChunkSize] = rawInt(8192)
		fields[txB2C] = Float(0)
		return r.ioNew(args[0], ioText, fields...)
	})
	ioKw("TextIOWrapper", "__init__", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		names := []string{"buffer", "encoding", "errors", "newline", "line_buffering", "write_through"}
		vals := []Value{{}, None, None, None, Bool(false), Bool(false)}
		if len(args) > 7 {
			return Value{}, raise("TypeError", "TextIOWrapper() takes at most 6 arguments (%d given)", len(args)-1)
		}
		copy(vals, args[1:])
		for i, k := range kwn {
			j := indexOf(names, k)
			if j < 0 {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for TextIOWrapper()", k)
			}
			vals[j] = kwv[i]
		}
		if vals[0].Kind == model.KUnbound {
			return Value{}, raise("TypeError", "TextIOWrapper() missing required argument 'buffer' (pos 1)")
		}
		self := args[0]
		st, err := r.ioState(self, ioText, "__init__")
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, txOK, 0)
		r.ioSetInt(st, txDetached, 0)
		buffer, encoding, errs, newline := vals[0], vals[1], vals[2], vals[3]
		if err := r.checkNewline(newline); err != nil {
			return Value{}, err
		}
		if encoding.Kind == model.KNone || encoding.Kind == value.KindString && r.m.ReadString(mem.Ref(encoding.Payload)) == "locale" {
			if encoding, err = r.localeEncoding(); err != nil {
				return Value{}, err
			}
		} else if r.unwrap(encoding).Kind != value.KindString {
			return Value{}, raise("TypeError", "TextIOWrapper() argument 'encoding' must be str or None, not %s", r.typeName(encoding))
		} else {
			encoding = r.unwrap(encoding)
		}
		if errs.Kind == model.KNone {
			if errs, err = r.newStr("strict"); err != nil {
				return Value{}, err
			}
		} else if r.unwrap(errs).Kind != value.KindString {
			return Value{}, raise("TypeError", "TextIOWrapper() argument 'errors' must be str or None, not %s", r.typeName(errs))
		} else {
			errs = r.unwrap(errs)
		}
		lb, err := r.truth(vals[4])
		if err != nil {
			return Value{}, err
		}
		wt, err := r.truth(vals[5])
		if err != nil {
			return Value{}, err
		}
		r.ioSetField(st, txBuffer, buffer)
		if err := r.textSetDecoded(st, ""); err != nil {
			return Value{}, err
		}
		r.ioSetField(st, txSnapshot, None)
		seekable, err := r.callMethod(buffer, "seekable")
		if err != nil {
			return Value{}, err
		}
		sk, err := r.truth(seekable)
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, txSeekable, b2i(sk))
		r.ioSetInt(st, txTelling, b2i(sk))
		_, hasRead1 := r.getAttr(buffer, "read1")
		r.ioSetInt(st, txHasRead1, b2i(hasRead1 == nil))
		pending, err := r.newByteArray("")
		if err != nil {
			return Value{}, err
		}
		r.ioSetField(st, txPending, pending)
		if err := r.textConfigure(self, st, encoding, errs, newline, lb, wt); err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, txOK, 1)
		return None, nil
	})
	ioDef("TextIOWrapper", "write", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("write", args, 2, 2); err != nil {
			return Value{}, err
		}
		self := args[0]
		st, err := r.textState(self, "write")
		if err != nil {
			return Value{}, err
		}
		if err := r.checkTextClosed(st); err != nil {
			return Value{}, err
		}
		s, ok := r.strValue(args[1])
		if !ok {
			return Value{}, raise("TypeError", "write() argument must be str, not %s", r.typeName(args[1]))
		}
		n := runeCount(s)
		translate, lineBuf := r.ioInt(st, txWriteTranslate) != 0, r.ioInt(st, txLineBuffering) != 0
		haslf := (translate || lineBuf) && strings.IndexByte(s, '\n') >= 0
		if wnl := r.textStr(st, txWriteNL); haslf && translate && wnl != "\n" {
			s = strings.ReplaceAll(s, "\n", wnl)
		}
		needFlush := lineBuf && (haslf || strings.IndexByte(s, '\r') >= 0)
		b, err := r.textEncode(st, s)
		if err != nil {
			return Value{}, err
		}
		pb := mem.Ref(r.ioField(st, txPending).Payload)
		if err := r.baWriteAt(pb, r.baLen(pb), b); err != nil {
			return Value{}, err
		}
		if r.baLen(pb) > r.ioInt(st, txChunkSize) || needFlush || r.ioInt(st, txWriteThrough) != 0 {
			if err := r.textFlushPending(st); err != nil {
				return Value{}, err
			}
		}
		if needFlush {
			if _, err := r.callMethod(r.textBuf(st), "flush"); err != nil {
				return Value{}, err
			}
		}
		if r.ioField(st, txSnapshot).Kind != model.KNone {
			if err := r.textSetDecoded(st, ""); err != nil {
				return Value{}, err
			}
			r.ioSetField(st, txSnapshot, None)
		}
		if r.ioInt(st, txHasDecoder) != 0 {
			if err := r.textDecReset(st); err != nil {
				return Value{}, err
			}
		}
		return Int(int64(n)), nil
	})
	ioDef("TextIOWrapper", "read", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("read", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.textState(args[0], "read")
		if err != nil {
			return Value{}, err
		}
		size := -1
		if len(args) == 2 && args[1].Kind != model.KNone {
			v, err := r.indexValue(args[1])
			if err != nil {
				return Value{}, raise("TypeError", "argument should be integer or None, not '%s'", r.typeName(args[1]))
			}
			n, _ := r.int64Of(v)
			size = int(n)
		}
		if err := r.checkTextClosed(st); err != nil {
			return Value{}, err
		}
		if err := r.textFlushPending(st); err != nil {
			return Value{}, err
		}
		if err := r.textEnsureDecoder(st); err != nil {
			return Value{}, err
		}
		if size < 0 {
			all, err := r.callMethod(r.textBuf(st), "read")
			if err != nil {
				return Value{}, err
			}
			var input []byte
			if all.Kind != model.KNone {
				if input, err = r.ioBuffer(all, ""); err != nil {
					return Value{}, err
				}
			}
			head := r.textTakeDecoded(st, -1)
			tail, err := r.textDecode(st, input, true)
			if err != nil {
				return Value{}, err
			}
			if r.ioField(st, txSnapshot).Kind != model.KNone {
				if err := r.textSetDecoded(st, ""); err != nil {
					return Value{}, err
				}
				r.ioSetField(st, txSnapshot, None)
			}
			return r.newStr(head + tail)
		}
		var sb strings.Builder
		got := 0
		part := r.textTakeDecoded(st, size)
		sb.WriteString(part)
		got += runeCount(part)
		for got < size {
			ok, err := r.textReadChunk(st)
			if err != nil {
				return Value{}, err
			}
			part := r.textTakeDecoded(st, size-got)
			sb.WriteString(part)
			got += runeCount(part)
			if !ok {
				break
			}
		}
		return r.newStr(sb.String())
	})
	ioDef("TextIOWrapper", "readline", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("readline", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.textState(args[0], "readline")
		if err != nil {
			return Value{}, err
		}
		size, err := r.sizeArg(args, 1)
		if err != nil {
			return Value{}, err
		}
		line, err := r.textReadline(st, size)
		if err != nil {
			return Value{}, err
		}
		return r.newStr(line)
	})
	ioDef("TextIOWrapper", "__next__", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.textState(args[0], "__next__")
		if err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, txTelling, 0)
		var line string
		if c, cerr := r.ioClass("TextIOWrapper"); cerr == nil && r.classOf(args[0]) == c {
			if line, err = r.textReadline(st, -1); err != nil {
				return Value{}, err
			}
		} else {
			v, err := r.callMethod(args[0], "readline")
			if err != nil {
				return Value{}, err
			}
			text, ok := r.strValue(v)
			if !ok {
				return Value{}, raise("OSError", "readline() should have returned a str object, not '%s'", r.typeName(v))
			}
			line = text
		}
		if line == "" {
			r.ioSetField(st, txSnapshot, None)
			r.ioSetInt(st, txTelling, r.ioInt(st, txSeekable))
			return Value{}, raise("StopIteration", "")
		}
		return r.newStr(line)
	})
	ioDef("TextIOWrapper", "flush", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.textState(args[0], "flush")
		if err != nil {
			return Value{}, err
		}
		if err := r.checkTextClosed(st); err != nil {
			return Value{}, err
		}
		r.ioSetInt(st, txTelling, r.ioInt(st, txSeekable))
		if err := r.textFlushPending(st); err != nil {
			return Value{}, err
		}
		return r.callMethod(r.textBuf(st), "flush")
	})
	ioDef("TextIOWrapper", "close", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		st, err := r.textState(self, "close")
		if err != nil {
			return Value{}, err
		}
		if closed, err := r.textClosed(st); err != nil || closed {
			return None, err
		}
		if fin, err := r.getAttr(self, "_finalizing"); err == nil {
			if t, _ := r.truth(fin); t {
				if _, err := r.callMethod(r.textBuf(st), "_dealloc_warn", self); err != nil && !r.errIs(err, "AttributeError") {
					r.unraisable(self, err)
				}
			}
		}
		_, ferr := r.callMethod(self, "flush")
		pe := r.fly(ferr)
		_, cerr := r.callMethod(r.textBuf(st), "close")
		if ferr != nil && cerr != nil {
			r.chainContext(cerr, ferr)
		}
		r.landed(pe)
		if ferr != nil {
			if cerr != nil {
				return Value{}, cerr
			}
			return Value{}, ferr
		}
		return None, cerr
	})
	ioDef("TextIOWrapper", "detach", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.textState(args[0], "detach")
		if err != nil {
			return Value{}, err
		}
		if _, err := r.callMethod(args[0], "flush"); err != nil {
			return Value{}, err
		}
		buf := r.textBuf(st)
		r.ioSetField(st, txBuffer, None)
		r.ioSetInt(st, txOK, 0)
		r.ioSetInt(st, txDetached, 1)
		return buf, nil
	})
	ioDef("TextIOWrapper", "tell", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.textState(args[0], "tell")
		if err != nil {
			return Value{}, err
		}
		return r.textTell(args[0], st)
	})
	ioDef("TextIOWrapper", "seek", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("seek", args, 2, 3); err != nil {
			return Value{}, err
		}
		self := args[0]
		st, err := r.textState(self, "seek")
		if err != nil {
			return Value{}, err
		}
		cookie := args[1]
		whence := 0
		if len(args) == 3 {
			if whence, err = r.sizeArg(args, 2); err != nil {
				return Value{}, err
			}
		}
		if err := r.checkTextClosed(st); err != nil {
			return Value{}, err
		}
		if r.ioInt(st, txSeekable) == 0 {
			return Value{}, r.unsupported("underlying stream is not seekable")
		}
		cv, err := r.indexValue(cookie)
		if err != nil {
			return Value{}, err
		}
		zero := r.bigOf(cv).Sign() == 0
		switch whence {
		case 1:
			if !zero {
				return Value{}, r.unsupported("can't do nonzero cur-relative seeks")
			}
			if cv, err = r.textTell(self, st); err != nil {
				return Value{}, err
			}
			zero = r.bigOf(cv).Sign() == 0
		case 2:
			if !zero {
				return Value{}, r.unsupported("can't do nonzero end-relative seeks")
			}
			if _, err := r.callMethod(self, "flush"); err != nil {
				return Value{}, err
			}
			pos, err := r.callMethod(r.textBuf(st), "seek", Int(0), Int(2))
			if err != nil {
				return Value{}, err
			}
			if err := r.textSetDecoded(st, ""); err != nil {
				return Value{}, err
			}
			r.ioSetField(st, txSnapshot, None)
			if r.ioInt(st, txHasDecoder) != 0 {
				if err := r.textDecReset(st); err != nil {
					return Value{}, err
				}
			}
			return pos, r.textResetEncoder(st, pos)
		case 0:
		default:
			return Value{}, raise("ValueError", "invalid whence (%d, should be 0, 1 or 2)", whence)
		}
		if r.bigOf(cv).Sign() < 0 {
			return Value{}, raise("ValueError", "negative seek position %s", r.repr(cv))
		}
		if _, err := r.callMethod(self, "flush"); err != nil {
			return Value{}, err
		}
		startPos, decFlags, bytesToFeed, needEOF, charsToSkip, _ := r.unpackCookie(cv)
		if _, err := r.callMethod(r.textBuf(st), "seek", Int(startPos)); err != nil {
			return Value{}, err
		}
		if err := r.textSetDecoded(st, ""); err != nil {
			return Value{}, err
		}
		r.ioSetField(st, txSnapshot, None)
		switch {
		case zero && r.ioInt(st, txHasDecoder) != 0:
			if err := r.textDecReset(st); err != nil {
				return Value{}, err
			}
		case r.ioInt(st, txHasDecoder) != 0 || decFlags != 0 || charsToSkip != 0:
			if err := r.textEnsureDecoder(st); err != nil {
				return Value{}, err
			}
			if err := r.textDecSetState(st, nil, decFlags); err != nil {
				return Value{}, err
			}
			empty, err := r.newBytes("")
			if err != nil {
				return Value{}, err
			}
			snap, err := r.newTuple([]Value{Int(decFlags), empty})
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, txSnapshot, snap)
		}
		if charsToSkip > 0 {
			chunk, err := r.callMethod(r.textBuf(st), "read", Int(bytesToFeed))
			if err != nil {
				return Value{}, err
			}
			input, err := r.ioBuffer(chunk, "")
			if err != nil {
				return Value{}, err
			}
			s, err := r.textDecode(st, input, needEOF)
			if err != nil {
				return Value{}, err
			}
			if err := r.textSetDecoded(st, s); err != nil {
				return Value{}, err
			}
			fed, err := r.newBytes(string(input))
			if err != nil {
				return Value{}, err
			}
			snap, err := r.newTuple([]Value{Int(decFlags), fed})
			if err != nil {
				return Value{}, err
			}
			r.ioSetField(st, txSnapshot, snap)
			if int64(runeCount(s)) < charsToSkip {
				return Value{}, raise("OSError", "can't restore logical file position")
			}
			r.ioSetInt(st, txDecodedUsed, int(charsToSkip))
		}
		return cv, r.textResetEncoder(st, cv)
	})
	ioDef("TextIOWrapper", "truncate", func(r *Runtime, args []Value) (Value, error) {
		if err := arity("truncate", args, 1, 2); err != nil {
			return Value{}, err
		}
		st, err := r.textState(args[0], "truncate")
		if err != nil {
			return Value{}, err
		}
		if _, err := r.callMethod(args[0], "flush"); err != nil {
			return Value{}, err
		}
		pos := None
		if len(args) == 2 {
			pos = args[1]
		}
		if pos.Kind == model.KNone {
			if pos, err = r.callMethod(args[0], "tell"); err != nil {
				return Value{}, err
			}
		}
		return r.callMethod(r.textBuf(st), "truncate", pos)
	})
	ioKw("TextIOWrapper", "reconfigure", func(r *Runtime, args []Value, kwn []string, kwv []Value) (Value, error) {
		if len(args) != 1 {
			return Value{}, raise("TypeError", "reconfigure() takes no positional arguments")
		}
		self := args[0]
		st, err := r.textState(self, "reconfigure")
		if err != nil {
			return Value{}, err
		}
		names := []string{"encoding", "errors", "newline", "line_buffering", "write_through"}
		vals := []Value{None, None, {Kind: model.KEllipsis, Payload: 0}, None, None}
		for i, k := range kwn {
			j := indexOf(names, k)
			if j < 0 {
				return Value{}, raise("TypeError", "'%s' is an invalid keyword argument for reconfigure()", k)
			}
			vals[j] = kwv[i]
		}
		encoding, errs, newline := vals[0], vals[1], vals[2]
		if r.ioInt(st, txHasDecoder) != 0 && (encoding.Kind != model.KNone || errs.Kind != model.KNone || newline.Kind != model.KEllipsis) {
			return Value{}, r.unsupported("It is not possible to set the encoding or newline of stream after the first read")
		}
		if errs.Kind == model.KNone {
			if encoding.Kind == model.KNone {
				errs = r.ioField(st, txErrors)
			} else if errs, err = r.newStr("strict"); err != nil {
				return Value{}, err
			}
		} else if r.unwrap(errs).Kind != value.KindString {
			return Value{}, raise("TypeError", "reconfigure() argument 'errors' must be str or None, not %s", r.typeName(errs))
		} else {
			errs = r.unwrap(errs)
		}
		if encoding.Kind == model.KNone {
			encoding = r.ioField(st, txEncoding)
		} else if r.unwrap(encoding).Kind != value.KindString {
			return Value{}, raise("TypeError", "reconfigure() argument 'encoding' must be str or None, not %s", r.typeName(encoding))
		} else if encoding = r.unwrap(encoding); r.m.ReadString(mem.Ref(encoding.Payload)) == "locale" {
			if encoding, err = r.localeEncoding(); err != nil {
				return Value{}, err
			}
		}
		if newline.Kind == model.KEllipsis {
			newline = r.ioField(st, txReadNL)
		}
		if err := r.checkNewline(newline); err != nil {
			return Value{}, err
		}
		lb := r.ioInt(st, txLineBuffering) != 0
		if vals[3].Kind != model.KNone {
			if lb, err = r.truth(vals[3]); err != nil {
				return Value{}, err
			}
		}
		wt := r.ioInt(st, txWriteThrough) != 0
		if vals[4].Kind != model.KNone {
			if wt, err = r.truth(vals[4]); err != nil {
				return Value{}, err
			}
		}
		if _, err := r.callMethod(self, "flush"); err != nil {
			return Value{}, err
		}
		return None, r.textConfigure(self, st, encoding, errs, newline, lb, wt)
	})
	for _, name := range []string{"readable", "writable", "isatty", "fileno"} {
		ioDef("TextIOWrapper", name, func(r *Runtime, args []Value) (Value, error) {
			st, err := r.textState(args[0], name)
			if err != nil {
				return Value{}, err
			}
			return r.callMethod(r.textBuf(st), name)
		})
	}
	ioDef("TextIOWrapper", "seekable", func(r *Runtime, args []Value) (Value, error) {
		st, err := r.textState(args[0], "seekable")
		if err != nil {
			return Value{}, err
		}
		if err := r.checkTextClosed(st); err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, txSeekable) != 0), nil
	})
	ioDef("TextIOWrapper", "__repr__", func(r *Runtime, args []Value) (Value, error) {
		self := args[0]
		st, err := r.textState(self, "__repr__")
		if err != nil {
			return Value{}, err
		}
		tn := r.qualName(r.classOf(self))
		var sb strings.Builder
		sb.WriteString("<" + tn)
		for _, attr := range []string{"name", "mode"} {
			v, err := r.getAttr(self, attr)
			if err != nil {
				if r.errIs(err, "AttributeError") || r.errIs(err, "ValueError") {
					continue
				}
				return Value{}, err
			}
			s, err := r.reprGuarded(self, v)
			if err != nil {
				return Value{}, err
			}
			sb.WriteString(" " + attr + "=" + s)
		}
		sb.WriteString(" encoding=" + r.repr(r.ioField(st, txEncoding)) + ">")
		return r.newStr(sb.String())
	})
	ioDef("TextIOWrapper", "__getstate__", func(r *Runtime, args []Value) (Value, error) {
		return Value{}, raise("TypeError", "cannot pickle '%s' instances", r.qualName(r.classOf(args[0])))
	})
	field := func(name string, i int, member bool) {
		ioAttr("TextIOWrapper", name, member, func(r *Runtime, self Value) (Value, error) {
			st, err := r.textState(self, name)
			if err != nil {
				return Value{}, err
			}
			return r.ioField(st, i), nil
		}, nil)
	}
	field("encoding", txEncoding, true)
	field("buffer", txBuffer, true)
	ioMember("TextIOWrapper", "line_buffering", func(r *Runtime, self Value) (Value, error) {
		st, err := r.textState(self, "line_buffering")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, txLineBuffering) != 0), nil
	})
	ioMember("TextIOWrapper", "write_through", func(r *Runtime, self Value) (Value, error) {
		st, err := r.textState(self, "write_through")
		if err != nil {
			return Value{}, err
		}
		return Bool(r.ioInt(st, txWriteThrough) != 0), nil
	})
	finalizingMember("TextIOWrapper")
	for _, name := range []string{"name", "closed"} {
		ioProp("TextIOWrapper", name, func(r *Runtime, self Value) (Value, error) {
			st, err := r.textState(self, name)
			if err != nil {
				return Value{}, err
			}
			return r.getAttr(r.textBuf(st), name)
		})
	}
	ioProp("TextIOWrapper", "newlines", func(r *Runtime, self Value) (Value, error) {
		st, err := r.textState(self, "newlines")
		if err != nil {
			return Value{}, err
		}
		if r.ioInt(st, txHasDecoder) == 0 || r.ioInt(st, txUniversal) == 0 {
			if r.ioInt(st, txHasDecoder) != 0 && r.ioInt(st, txNativeUTF8) == 0 {
				if nl, err := r.getAttr(r.ioField(st, txDecoder), "newlines"); err == nil {
					return nl, nil
				}
			}
			return None, nil
		}
		return r.newlinesValue(r.ioInt(st, txNLSeen))
	})
	field("errors", txErrors, false)
	ioPropSet("TextIOWrapper", "_CHUNK_SIZE", func(r *Runtime, self Value) (Value, error) {
		st, err := r.textState(self, "_CHUNK_SIZE")
		if err != nil {
			return Value{}, err
		}
		return Int(int64(r.ioInt(st, txChunkSize))), nil
	}, func(r *Runtime, self, v Value) error {
		st, err := r.textState(self, "_CHUNK_SIZE")
		if err != nil {
			return err
		}
		n, err := r.numberAsSsize(v, "ValueError")
		if err != nil {
			return err
		}
		if n <= 0 {
			return raise("ValueError", "a strictly positive integer is required")
		}
		r.ioSetInt(st, txChunkSize, int(n))
		return nil
	})
}

func init() { lazyInits = append(lazyInits, lazyInit33) }
