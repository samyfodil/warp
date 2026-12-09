package zlib

import (
	"math/bits"
	"sync"

	"github.com/samyfodil/warp/internal/zlib"
)

// node_zlib_mode.
const (
	modeNone = iota
	modeDeflate
	modeInflate
	modeGzip
	modeGunzip
	modeDeflateRaw
	modeInflateRaw
	modeUnzip
	modeBrotliDecode
	modeBrotliEncode
)

const (
	gzipHeaderID1 = 0x1f
	gzipHeaderID2 = 0x8b
)

// zlibContext is node's ZlibContext over the engine's port of zlib 1.3, deflating as Chromium's zlib
// (node's) does.
type zlibContext struct {
	mode                                  int
	level, windowBits, memLevel, strategy int
	flush, err                            int
	dictionary                            []byte
	gzipIDBytesRead                       int
	initDone                              bool
	def                                   *zlib.Deflater
	inf                                   *zlib.Inflater
	state                                 []byte // def's or inf's state, back to stateBufs at close
	in, out                               []byte
}

// bufPool keeps released byte buffers by length for reuse, at most 64 of each length.
type bufPool struct {
	mu   sync.Mutex
	free map[int][][]byte
}

// get is a buffer of n bytes, holding whatever it last held.
func (p *bufPool) get(n int) []byte {
	p.mu.Lock()
	defer p.mu.Unlock()
	if l := p.free[n]; len(l) > 0 {
		b := l[len(l)-1]
		p.free[n] = l[:len(l)-1]
		return b
	}
	return make([]byte, n)
}

func (p *bufPool) put(b []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.free == nil {
		p.free = map[int][][]byte{}
	}
	if l := p.free[len(b)]; len(l) < 64 {
		p.free[len(b)] = append(l, b)
	}
}

// stateBufs keeps closed streams' state buffers, for the next stream: a response's deflate state is a
// few hundred kilobytes, which a server would otherwise allocate per response.
var stateBufs bufPool

// ioBufs keeps the copies an asynchronous write steps on, by power-of-two length.
var ioBufs bufPool

// ioBuf is a buffer of n bytes from ioBufs (nil for none), for releaseIOBuf.
func ioBuf(n int) []byte {
	if n == 0 {
		return nil
	}
	return ioBufs.get(1 << bits.Len(uint(n-1)))[:n]
}

func releaseIOBuf(b []byte) {
	if b != nil {
		ioBufs.put(b[:cap(b)])
	}
}

func (c *zlibContext) setBuffers(in, out []byte) { c.in, c.out = in, out }
func (c *zlibContext) setFlush(flush int)        { c.flush = flush }
func (c *zlibContext) remaining() (int, int)     { return len(c.in), len(c.out) }

// init is ZlibContext::Init: the settings the stream starts with on its first step.
func (c *zlibContext) init(level, windowBits, memLevel, strategy int, dictionary []byte) {
	c.level, c.windowBits, c.memLevel, c.strategy = level, windowBits, memLevel, strategy
	c.flush, c.err = zlib.NoFlush, zlib.OK
	switch c.mode {
	case modeGzip, modeGunzip:
		c.windowBits += 16
	case modeUnzip:
		c.windowBits += 32
	case modeDeflateRaw, modeInflateRaw:
		c.windowBits = -c.windowBits
	}
	c.dictionary = dictionary
}

// initZlib is deflateInit2 or inflateInit2, once; true when this call did it.
func (c *zlibContext) initZlib() bool {
	if c.initDone {
		return false
	}
	switch c.mode {
	case modeDeflate, modeGzip, modeDeflateRaw:
		size, ret := zlib.ChromiumDeflaterSize(c.level, zlib.Deflated, c.windowBits, c.memLevel, c.strategy)
		c.err = ret
		if ret == zlib.OK {
			c.state = stateBufs.get(size) // the deflater zeroes what it reads
			c.def = zlib.NewChromiumDeflater(c.state, c.level, zlib.Deflated, c.windowBits, c.memLevel, c.strategy)
		}
	case modeInflate, modeGunzip, modeInflateRaw, modeUnzip:
		size, ret := zlib.InflaterSize(c.windowBits)
		c.err = ret
		if ret == zlib.OK {
			c.state = stateBufs.get(size)
			clear(c.state)
			c.inf = zlib.NewInflater(c.state, c.windowBits)
		}
	}
	if c.err != zlib.OK {
		c.dictionary = nil
		c.mode = modeNone
		return true
	}
	c.setDictionary()
	c.initDone = true
	return true
}

func (c *zlibContext) deflate() {
	nin, nout, ret := c.def.Deflate(c.in, c.out, c.flush)
	c.in, c.out, c.err = c.in[nin:], c.out[nout:], ret
}

func (c *zlibContext) inflate() {
	nin, nout, ret := c.inf.Inflate(c.in, c.out, c.flush)
	c.in, c.out, c.err = c.in[nin:], c.out[nout:], ret
}

// work is ZlibContext::DoThreadPoolWork: one deflate or inflate step, an unzip stream deciding from
// the gzip magic whether it is gzip, and a gunzip stream going on into a next member.
func (c *zlibContext) work() {
	if c.initZlib() && c.err != zlib.OK {
		return
	}
	switch c.mode {
	case modeDeflate, modeGzip, modeDeflateRaw:
		c.deflate()
		return
	case modeUnzip:
		next := 0
		if len(c.in) > 0 {
			next = 1
		}
		if c.gzipIDBytesRead == 0 && next != 0 {
			if c.in[0] == gzipHeaderID1 {
				c.gzipIDBytesRead = 1
				if len(c.in) == 1 {
					next = 0
				} else {
					next = 2
				}
			} else {
				c.mode = modeInflate
				next = 0
			}
		}
		if c.gzipIDBytesRead == 1 && next != 0 {
			if c.in[next-1] == gzipHeaderID2 {
				c.gzipIDBytesRead = 2
				c.mode = modeGunzip
			} else {
				c.mode = modeInflate
			}
		}
	case modeInflate, modeGunzip, modeInflateRaw:
	default:
		return
	}
	c.inflate()
	if c.mode != modeInflateRaw && c.err == zlib.NeedDict && len(c.dictionary) > 0 {
		c.err = c.inf.SetDictionary(c.dictionary)
		if c.err == zlib.OK {
			c.inflate()
		} else if c.err == zlib.DataError {
			c.err = zlib.NeedDict
		}
	}
	for len(c.in) > 0 && c.mode == modeGunzip && c.err == zlib.StreamEnd && c.in[0] != 0 {
		c.reset()
		c.inflate()
	}
}

func (c *zlibContext) msg() string {
	switch {
	case c.def != nil:
		return c.def.Msg()
	case c.inf != nil:
		return c.inf.Msg()
	}
	return ""
}

func (c *zlibContext) errorFor(message string) *compressionError {
	if m := c.msg(); m != "" {
		message = m
	}
	return &compressionError{message: message, code: zlibStrerror(c.err), err: c.err}
}

// errorInfo is ZlibContext::GetErrorInfo.
func (c *zlibContext) errorInfo() *compressionError {
	switch c.err {
	case zlib.OK, zlib.BufError:
		if len(c.out) != 0 && c.flush == zlib.Finish {
			return c.errorFor("unexpected end of file")
		}
	case zlib.StreamEnd:
	case zlib.NeedDict:
		if len(c.dictionary) == 0 {
			return c.errorFor("Missing dictionary")
		}
		return c.errorFor("Bad dictionary")
	default:
		return c.errorFor("Zlib error")
	}
	return nil
}

// reset is ZlibContext::ResetStream.
func (c *zlibContext) reset() *compressionError {
	if c.initZlib() && c.err != zlib.OK {
		return c.errorFor("Failed to init stream before reset")
	}
	c.err = zlib.OK
	switch c.mode {
	case modeDeflate, modeDeflateRaw, modeGzip:
		c.def.Reset()
	case modeInflate, modeInflateRaw, modeGunzip:
		c.err = c.inf.Reset()
	}
	if c.err != zlib.OK {
		return c.errorFor("Failed to reset stream")
	}
	return c.setDictionary()
}

// setDictionary is ZlibContext::SetDictionary.
func (c *zlibContext) setDictionary() *compressionError {
	if len(c.dictionary) == 0 {
		return nil
	}
	c.err = zlib.OK
	switch c.mode {
	case modeDeflate, modeDeflateRaw:
		c.err = c.def.SetDictionary(c.dictionary)
	case modeInflateRaw:
		c.err = c.inf.SetDictionary(c.dictionary)
	}
	if c.err != zlib.OK {
		return c.errorFor("Failed to set dictionary")
	}
	return nil
}

// setParams is ZlibContext::SetParams.
func (c *zlibContext) setParams(level, strategy int) *compressionError {
	if c.initZlib() && c.err != zlib.OK {
		return c.errorFor("Failed to init stream before set parameters")
	}
	c.err = zlib.OK
	switch c.mode {
	case modeDeflate, modeDeflateRaw:
		c.err = c.def.Params(level, strategy)
	}
	if c.err != zlib.OK && c.err != zlib.BufError {
		return c.errorFor("Failed to set parameters")
	}
	return nil
}

func (c *zlibContext) close() {
	if c.state != nil {
		stateBufs.put(c.state)
		c.state = nil
	}
	c.def, c.inf = nil, nil
	c.initDone = false
	c.mode = modeNone
	c.dictionary = nil
}

// zlibStrerror is node's ZlibStrerror.
func zlibStrerror(err int) string {
	switch err {
	case zlib.OK:
		return "Z_OK"
	case zlib.StreamEnd:
		return "Z_STREAM_END"
	case zlib.NeedDict:
		return "Z_NEED_DICT"
	case -1: // Z_ERRNO
		return "Z_ERRNO"
	case zlib.StreamError:
		return "Z_STREAM_ERROR"
	case zlib.DataError:
		return "Z_DATA_ERROR"
	case zlib.MemError:
		return "Z_MEM_ERROR"
	case zlib.BufError:
		return "Z_BUF_ERROR"
	case zlib.VersionError:
		return "Z_VERSION_ERROR"
	}
	return "Z_UNKNOWN_ERROR"
}
