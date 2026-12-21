package ossl

import (
	"bytes"
	"crypto/aes"
	"crypto/md5"
	"slices"
	"strings"
)

// PEM is a PEM block: its name, its header lines and its data decoded.
type PEM struct {
	Name   string
	Header []byte
	Data   []byte
}

// PEMReader reads PEM blocks one after another from a memory BIO as OpenSSL 3.0's PEM_read_bio
// does (PEM_FLAG_EAY_COMPATIBLE). It strips a line's trailing bytes up to a space and from 0x80,
// as sanitize_line's signed char compares them on x86-64, Windows and macOS, where node is
// recorded; Linux on arm64 has char unsigned and keeps bytes from 0x80.
type PEMReader struct{ in []byte }

func NewPEMReader(in []byte) *PEMReader { return &PEMReader{in: in} }

const lineSize = 255

var (
	beginStr = []byte("-----BEGIN ")
	endStr   = []byte("-----END ")
	tailStr  = []byte("-----\n")
)

// gets is BIO_gets(bp, buf, LINESIZE) on a memory BIO: the next line, cut at LINESIZE-1 bytes.
func (r *PEMReader) gets() []byte {
	n := min(len(r.in), lineSize-1)
	if i := bytes.IndexByte(r.in[:n], '\n'); i >= 0 {
		n = i + 1
	}
	line := r.in[:n:n]
	r.in = r.in[n:]
	return line
}

// sanitize is sanitize_line: line without a first line's UTF-8 BOM and its trailing bytes, and a
// newline.
func sanitize(line []byte, first bool) []byte {
	if first && len(line) > 3 && bytes.HasPrefix(line, []byte{0xef, 0xbb, 0xbf}) {
		line = line[3:]
	}
	n := len(line)
	for n > 0 && int8(line[n-1]) <= ' ' {
		n--
	}
	return append(line[:n:n], '\n')
}

// cstr is b as a C string: up to its first NUL.
func cstr(b []byte) []byte {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return b[:i]
	}
	return b
}

// getName is get_name: the name of the next BEGIN line, the lines before it passed over.
func (r *PEMReader) getName() (string, error) {
	for first := true; ; first = false {
		raw := r.gets()
		if len(raw) == 0 {
			return "", libError(LibPEM, "no start line")
		}
		line := sanitize(raw, first)
		if bytes.HasPrefix(line, beginStr) && bytes.HasSuffix(line, tailStr) {
			return string(cstr(line[len(beginStr) : len(line)-len(tailStr)])), nil
		}
	}
}

const (
	maybeHeader = iota
	inHeader
	postHeader
)

// headerAndData is get_header_and_data: the lines up to the END line of the block named name.
// Lines before a blank line are its header, which a line with a colon in it starts; without a blank
// line, a block's lines are its data. After a blank line, data lines are 64 characters but the last.
func (r *PEMReader) headerAndData(name string) (header, data []byte, err error) {
	var bufs [2][]byte
	tmp, got, end, partial := 0, maybeHeader, false, false
	for {
		raw := r.gets()
		if len(raw) == 0 {
			return nil, nil, libError(LibPEM, "bad end line")
		}
		prevPartial := partial
		partial = len(raw) == lineSize-1 && raw[lineSize-2] != '\n'
		if got == maybeHeader && bytes.IndexByte(raw, ':') >= 0 {
			got = inHeader
		}
		line := sanitize(raw, false)
		if line[0] == '\n' {
			if !prevPartial {
				if got == postHeader {
					return nil, nil, libError(LibPEM, "bad end line")
				}
				got, tmp = postHeader, 1
			}
			continue
		}
		if p, ok := bytes.CutPrefix(line, endStr); ok {
			p, ok = bytes.CutPrefix(p, []byte(name))
			if !ok || !bytes.HasPrefix(p, tailStr) {
				return nil, nil, libError(LibPEM, "bad end line")
			}
			if got == maybeHeader {
				return nil, bufs[0], nil
			}
			return bufs[0], bufs[1], nil
		}
		if end {
			return nil, nil, libError(LibPEM, "bad end line")
		}
		bufs[tmp] = append(bufs[tmp], cstr(line)...)
		if got == postHeader {
			if len(line) > 65 {
				return nil, nil, &Error{}
			}
			end = len(line) < 65
		}
	}
}

// Read is PEM_read_bio_ex: the next block.
func (r *PEMReader) Read() (*PEM, error) {
	name, err := r.getName()
	if err != nil {
		return nil, err
	}
	header, data, err := r.headerAndData(name)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, &Error{}
	}
	der, ok := decodeBase64(data)
	if !ok {
		return nil, libError(LibPEM, "bad base64 decode")
	}
	return &PEM{Name: name, Header: cstr(header), Data: der}, nil
}

// ReadBytes is PEM_bytes_read_bio: the next block named one of names, past blocks of other names,
// its data decrypted with pass as its header says. A nil pass is no password callback, whose
// prompt finds no terminal.
func (r *PEMReader) ReadBytes(pass []byte, names ...string) (*PEM, error) {
	match := func(name string) bool { return slices.Contains(names, name) }
	return r.readBytes(match, pass, errNoPrompt)
}

// errNoPrompt is what PEM_def_callback raises when it finds no terminal to prompt on.
var errNoPrompt = libError(LibPEM, "problems getting password")

// readBytes is PEM_bytes_read_bio with a password callback that gives pass, or fails raising
// passErr when pass is nil.
func (r *PEMReader) readBytes(match func(string) bool, pass []byte, passErr error) (*PEM, error) {
	for {
		b, err := r.Read()
		if err != nil {
			return nil, err
		}
		if !match(b.Name) {
			continue
		}
		if err := b.decrypt(pass, passErr); err != nil {
			return nil, err
		}
		return b, nil
	}
}

// decrypt is PEM_get_EVP_CIPHER_INFO and PEM_do_header: b's data decrypted as its header says, with
// a password callback that gives pass, or fails raising passErr when pass is nil.
func (b *PEM) decrypt(pass []byte, passErr error) error {
	c, iv, err := cipherInfo(b.Header)
	if err != nil || c == nil {
		return err
	}
	if pass == nil {
		return raise(passErr, LibPEM, "bad password read")
	}
	if c.legacy {
		return raise(errUnsupported, LibPEM, "bad decrypt")
	}
	if b.Data, err = c.decrypt(bytesToKey(pass, iv[:8], c.keyLen), iv, b.Data); err != nil {
		return raise(err, LibPEM, "bad decrypt")
	}
	return nil
}

// ReadCertificate is PEM_read_bio_X509, or PEM_read_bio_X509_AUX when aux, with node's
// NoPasswordCallback: the encoding of the next certificate.
func (r *PEMReader) ReadCertificate(aux bool) ([]byte, error) {
	names := []string{"CERTIFICATE", "X509 CERTIFICATE"}
	if aux {
		names = append(names, "TRUSTED CERTIFICATE")
	}
	b, err := r.ReadBytes([]byte{}, names...)
	if err != nil {
		return nil, err
	}
	der, err := Certificate(b.Data, aux)
	if err != nil {
		return nil, ASN1Lib(err)
	}
	return der, nil
}

// ASN1Lib is err and PEM_R_ASN1_LIB, which PEM_ASN1_read_bio raises after its d2i failed.
func ASN1Lib(err error) error { return raise(err, LibPEM, "ASN1 lib") }

type pemCipher struct {
	cbcCipher
	// legacy is a cipher of OpenSSL's legacy provider, whose name OpenSSL knows but node cannot
	// decrypt with.
	legacy bool
}

func pemAES(keyLen int) pemCipher { return pemCipher{cbcCipher: cbcCipher{keyLen, 16, aes.NewCipher}} }

func pemLegacy(keyLen, ivLen int) pemCipher {
	return pemCipher{cbcCipher: cbcCipher{keyLen: keyLen, ivLen: ivLen}, legacy: true}
}

// pemCiphers are the DEK-Info ciphers by the names EVP_get_cipherbyname knows, without case. The
// default provider's other ciphers (Camellia, ARIA, SM4, and modes other than CBC) are not here:
// a block encrypted with one fails with "unsupported encryption" where node reads it.
var pemCiphers = map[string]pemCipher{
	"aes-128-cbc":  pemAES(16),
	"aes128":       pemAES(16),
	"aes-192-cbc":  pemAES(24),
	"aes192":       pemAES(24),
	"aes-256-cbc":  pemAES(32),
	"aes256":       pemAES(32),
	"des-ede3-cbc": {cbcCipher: desEDE3},
	"des3":         {cbcCipher: desEDE3},
	"des-ede-cbc":  {cbcCipher: desEDE},
	"des-cbc":      pemLegacy(8, 8),
	"des":          pemLegacy(8, 8),
	"desx-cbc":     pemLegacy(24, 8),
	"desx":         pemLegacy(24, 8),
	"bf-cbc":       pemLegacy(16, 8),
	"bf":           pemLegacy(16, 8),
	"blowfish":     pemLegacy(16, 8),
	"cast5-cbc":    pemLegacy(16, 8),
	"cast-cbc":     pemLegacy(16, 8),
	"cast":         pemLegacy(16, 8),
	"idea-cbc":     pemLegacy(16, 8),
	"idea":         pemLegacy(16, 8),
	"rc2-cbc":      pemLegacy(16, 8),
	"rc2":          pemLegacy(16, 8),
	"rc2-40-cbc":   pemLegacy(5, 8),
	"rc2-64-cbc":   pemLegacy(8, 8),
	"seed-cbc":     pemLegacy(16, 16),
	"seed":         pemLegacy(16, 16),
}

// cipherInfo is PEM_get_EVP_CIPHER_INFO: the cipher and IV the header's Proc-Type and DEK-Info
// lines name, a nil cipher for an empty header.
func cipherInfo(h []byte) (*pemCipher, []byte, error) {
	if len(h) == 0 || h[0] == '\n' {
		return nil, nil, nil
	}
	skip := func(b []byte, set string) []byte {
		return bytes.TrimLeft(b, set)
	}
	h, ok := bytes.CutPrefix(h, []byte("Proc-Type:"))
	if !ok {
		return nil, nil, libError(LibPEM, "not proc type")
	}
	h = skip(h, " \t")
	if len(h) < 2 || h[0] != '4' || h[1] != ',' {
		return nil, nil, &Error{}
	}
	h = skip(h[2:], " \t")
	if h, ok = bytes.CutPrefix(h, []byte("ENCRYPTED")); !ok || len(h) == 0 || !strings.ContainsRune(" \t\r\n", rune(h[0])) {
		return nil, nil, libError(LibPEM, "not encrypted")
	}
	h = skip(h, " \t\r")
	if len(h) == 0 || h[0] != '\n' {
		return nil, nil, libError(LibPEM, "short header")
	}
	if h, ok = bytes.CutPrefix(h[1:], []byte("DEK-Info:")); !ok {
		return nil, nil, libError(LibPEM, "not dek info")
	}
	h = skip(h, " \t")
	n := bytes.IndexAny(h, " \t,")
	if n < 0 {
		n = len(h)
	}
	c, ok := pemCiphers[strings.ToLower(string(h[:n]))]
	if !ok {
		return nil, nil, libError(LibPEM, "unsupported encryption")
	}
	h = skip(h[n:], " \t")
	if len(h) == 0 || h[0] != ',' {
		return nil, nil, libError(LibPEM, "missing dek iv")
	}
	h = h[1:]
	iv := make([]byte, c.ivLen)
	for i := range 2 * c.ivLen {
		if i >= len(h) {
			return nil, nil, libError(LibPEM, "bad iv chars")
		}
		v := hexValue(h[i])
		if v < 0 {
			return nil, nil, libError(LibPEM, "bad iv chars")
		}
		iv[i/2] |= byte(v) << (4 * (1 - i%2))
	}
	return &c, iv, nil
}

func hexValue(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return int(c - '0')
	case 'a' <= c && c <= 'f':
		return int(c-'a') + 10
	case 'A' <= c && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// bytesToKey is EVP_BytesToKey with MD5 and one iteration: a key of n bytes from pass and salt.
func bytesToKey(pass, salt []byte, n int) []byte {
	var key, d []byte
	for len(key) < n {
		h := md5.New()
		h.Write(d)
		h.Write(pass)
		h.Write(salt)
		d = h.Sum(nil)
		key = append(key, d...)
	}
	return key[:n]
}

// The values data_ascii2bin gives what is not base64.
const (
	b64WS    = 0xe0
	b64EOLN  = 0xf0
	b64CR    = 0xf1
	b64EOF   = 0xf2
	b64Error = 0xff
)

// ascii2bin is conv_ascii2bin: c's base64 value ('=' is 0), or what else c is.
func ascii2bin(c byte) byte {
	switch {
	case 'A' <= c && c <= 'Z':
		return c - 'A'
	case 'a' <= c && c <= 'z':
		return c - 'a' + 26
	case '0' <= c && c <= '9':
		return c - '0' + 52
	}
	switch c {
	case '+':
		return 62
	case '/':
		return 63
	case '=':
		return 0
	case '\t', ' ':
		return b64WS
	case '\n':
		return b64EOLN
	case '\r':
		return b64CR
	case '-':
		return b64EOF
	}
	return b64Error
}

func isBase64(v byte) bool { return v|0x13 != 0xf3 }

// decodeBase64 is EVP_DecodeUpdate over all of in, then EVP_DecodeFinal. White space and line ends
// are skipped, '-' ends the data, and the characters are decoded 64 at a time.
func decodeBase64(in []byte) ([]byte, bool) {
	var out, d []byte
	eof, seof := 0, false
	flush := func() bool {
		b, ok := decodeBlock(d)
		if !ok || eof > len(b) {
			return false
		}
		out, d = append(out, b[:len(b)-eof]...), d[:0]
		return true
	}
	for _, c := range in {
		v := ascii2bin(c)
		if v == b64Error {
			return nil, false
		}
		if c == '=' {
			eof++
		} else if eof > 0 && isBase64(v) {
			return nil, false
		}
		if eof > 2 {
			return nil, false
		}
		if v == b64EOF {
			seof = true
			break
		}
		if isBase64(v) {
			d = append(d, c)
		}
		if len(d) == 64 && !flush() {
			return nil, false
		}
	}
	if len(d) > 0 {
		if len(d)%4 == 0 {
			if !flush() {
				return nil, false
			}
		} else if seof {
			return nil, false
		}
	}
	if len(d) > 0 {
		b, ok := decodeBlock(d)
		if !ok {
			return nil, false
		}
		out = append(out, b...)
	}
	return out, true
}

// decodeBlock is evp_decodeblock_int over base64 characters and '='.
func decodeBlock(f []byte) ([]byte, bool) {
	if len(f)%4 != 0 {
		return nil, false
	}
	out := make([]byte, 0, len(f)/4*3)
	for i := 0; i < len(f); i += 4 {
		l := uint32(ascii2bin(f[i]))<<18 | uint32(ascii2bin(f[i+1]))<<12 | uint32(ascii2bin(f[i+2]))<<6 | uint32(ascii2bin(f[i+3]))
		out = append(out, byte(l>>16), byte(l>>8), byte(l))
	}
	return out, true
}
