package url

import (
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/samyfodil/warp/internal/wtf8"
	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodeutil"
	"github.com/samyfodil/warp/nodejs/internal/warning"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
	"github.com/samyfodil/warp/nodejs/querystring"
)

// The legacy url API, node's lib/url.js: Url, url.parse, format, resolve and resolveObject. Every
// this.x and relative.x node's code reads or writes is a property access here too, in node's order,
// so an object other than a fresh Url (Url.prototype.parse.call(o, ...), a format(obj) argument, a
// Url parsed again) comes out as in node, and a method node calls on a value (this.parseHost(),
// protocol.charCodeAt(...)) is looked up and called on it unless the value is a string.

var urlFields = []string{"protocol", "slashes", "auth", "host", "port", "hostname", "hash", "search", "query", "pathname", "path", "href"}

var (
	hostlessProtocol = map[string]bool{"javascript": true, "javascript:": true}
	unsafeProtocol   = hostlessProtocol
	slashedProtocol  = map[string]bool{"http": true, "http:": true, "https": true, "https:": true, "ftp": true, "ftp:": true,
		"gopher": true, "gopher:": true, "file": true, "file:": true, "ws": true, "ws:": true, "wss": true, "wss:": true}
)

// noEscapeAuth marks what format leaves as it is in auth: ! - . _ ~ ' ( ) * : digits and letters.
var noEscapeAuth = func() (t [128]bool) {
	for _, c := range "!-._~'()*:0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz" {
		t[c] = true
	}
	return
}()

// escapedCodes is what parse percent-encodes in what follows the host, whatever the URL's escaping.
var escapedCodes = map[byte]string{'\t': "%09", '\n': "%0A", '\r': "%0D", ' ': "%20", '"': "%22", '\'': "%27",
	'<': "%3C", '>': "%3E", '\\': "%5C", '^': "%5E", '`': "%60", '{': "%7B", '|': "%7C", '}': "%7D"}

type legacy struct {
	*mod
	ctor js.Value
	// methods are Url.prototype's functions as made, with impls their Go bodies, which a call
	// reaches directly while the function looked up is still the one made.
	methods            map[string]js.Value
	impls              map[string]js.Func
	null, empty        js.Value
	objectKeys         js.Value
	pendingDeprecation bool
	parseWarned        bool
	portWarned         bool
	// keys are the interned property keys (js.Runtime.Key) set writes under, made once.
	keys map[string]js.Value
}

// run threads the first error through a sequence of property accesses and calls: once one fails,
// the rest do nothing.
type run struct {
	l   *legacy
	err error
}

func (x *run) str(s string) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.l.r.ToValue(s)
	x.err = err
	return v
}

func (x *run) get(o js.Value, k string) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if o.IsNullish() {
		x.err = x.l.r.ThrowTypeError("Cannot read properties of %s (reading '%s')", o.String(), k)
		return js.Value{}
	}
	v, err := o.Get(k)
	x.err = err
	return v
}

func (x *run) set(o js.Value, k string, v js.Value) {
	if x.err != nil {
		return
	}
	switch {
	case o.IsNullish():
		x.err = x.l.r.ThrowTypeError("Cannot set properties of %s (setting '%s')", o.String(), k)
	case !o.IsObject():
		x.err = x.l.r.ThrowTypeError("Cannot create property '%s' on %s '%s'", k, o.TypeOf(), o.String())
	default:
		if key := x.key(k); x.err == nil {
			x.err = o.SetKeyValue(key, v)
		}
	}
}

// key is k's interned property key, made once and kept.
func (x *run) key(k string) js.Value {
	if v, ok := x.l.keys[k]; ok {
		return v
	}
	v, err := x.l.r.Key(k)
	if err != nil {
		x.err = err
		return js.Value{}
	}
	if x.l.keys == nil {
		x.l.keys = map[string]js.Value{}
	}
	v = v.Keep()
	x.l.keys[k] = v
	return v
}

func (x *run) setStr(o js.Value, k, s string) { x.set(o, k, x.str(s)) }

func (x *run) call(f, this js.Value, args ...js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := f.Call(this, args...)
	x.err = err
	return v
}

// invoke is v[name](...args), text being how V8 prints the callee when it is no function.
func (x *run) invoke(v js.Value, name, text string, args ...js.Value) js.Value {
	f := x.get(v, name)
	if x.err != nil {
		return js.Value{}
	}
	if !f.IsFunction() {
		x.err = x.l.r.ThrowTypeError("%s is not a function", text)
		return js.Value{}
	}
	if impl, ok := x.l.impls[name]; ok && f.SameAs(x.l.methods[name]) {
		r, err := impl(js.FunctionCall{This: v, Arguments: args})
		x.err = err
		return r
	}
	return x.call(f, v, args...)
}

func (x *run) add(a, b js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := goutil.Add(x.l.r, a, b)
	x.err = err
	return v
}

func (x *run) toString(v js.Value) string {
	if x.err != nil {
		return ""
	}
	s, err := v.ToString()
	x.err = err
	return s
}

func (x *run) toNumber(v js.Value) float64 {
	if x.err != nil {
		return 0
	}
	p, err := goutil.ToPrimitive(x.l.r, v, "number")
	if err != nil {
		x.err = err
		return 0
	}
	n, err := p.ToNumber()
	x.err = err
	return n
}

func (x *run) newURL() js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.l.r.Construct(x.l.ctor, x.l.ctor)
	x.err = err
	return v
}

func or(a, b js.Value) js.Value {
	if a.ToBoolean() {
		return a
	}
	return b
}

func isStr(v js.Value, s string) bool { return v.IsString() && v.String() == s }

func isCode(v js.Value, c float64) bool {
	if !v.IsNumber() {
		return false
	}
	n, _ := v.ToNumber()
	return n == c
}

// codeAt is v.charCodeAt(i).
func (x *run) codeAt(v js.Value, i float64, text string) js.Value {
	if v.IsString() {
		u, ok := wtf8.UnitAt(v.String(), int(i))
		if !ok || i != float64(int(i)) {
			return x.num(nan())
		}
		return x.num(float64(u))
	}
	return x.invoke(v, "charCodeAt", text, x.num(i))
}

func (x *run) num(f float64) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	v, err := x.l.r.ToValue(f)
	x.err = err
	return v
}

func nan() float64 {
	var zero float64
	return zero / zero
}

// length is ToNumber(v.length).
func (x *run) length(v js.Value) float64 {
	if v.IsString() {
		return float64(wtf8.CountUnits(v.String()))
	}
	return x.toNumber(x.get(v, "length"))
}

// firstIs is v.charAt(0) === c.
func (x *run) firstIs(v js.Value, c byte, text string) bool {
	if v.IsString() {
		s := v.String()
		return s != "" && s[0] == c
	}
	return isStr(x.invoke(v, "charAt", text, x.num(0)), string(c))
}

// items reads an array's elements.
func (x *run) items(arr js.Value) []js.Value {
	n := x.length(arr)
	var out []js.Value
	for i := 0; float64(i) < n && x.err == nil; i++ {
		out = append(out, x.get(arr, strconv.Itoa(i)))
	}
	return out
}

// split is v.split(sep).
func (x *run) split(v js.Value, sep, text string) []js.Value {
	if v.IsString() {
		parts := strings.Split(v.String(), sep)
		out := make([]js.Value, len(parts))
		for i, p := range parts {
			out[i] = x.str(p)
		}
		return out
	}
	return x.items(x.invoke(v, "split", text, x.str(sep)))
}

// join is list.join('/').
func (x *run) join(list []js.Value) string {
	parts := make([]string, len(list))
	for i, v := range list {
		if !v.IsNullish() {
			parts[i] = x.toString(v)
		}
	}
	return goutil.Concat(strings.Join(parts, "/"))
}

func prepend(v js.Value, list []js.Value) []js.Value { return append([]js.Value{v}, list...) }

func shift(list *[]js.Value) js.Value {
	if len(*list) == 0 {
		return js.Value{}
	}
	v := (*list)[0]
	*list = (*list)[1:]
	return v
}

func isJSSpace(c rune) bool {
	switch c {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return c >= 0x2000 && c <= 0x200A
}

func decodeRune(s string) (rune, int) {
	if s[0] < utf8.RuneSelf {
		return rune(s[0]), 1
	}
	return wtf8.DecodeRuneInString(s)
}

// simplePath matches /^(\/\/?(?!\/)[^?\s]*)(\?[^\s]*)?$/: a path with no host, and its query.
func simplePath(s string) (path, search string, ok bool) {
	if s == "" || s[0] != '/' {
		return "", "", false
	}
	i := 1
	if len(s) > 1 && s[1] == '/' {
		i = 2
	}
	if i < len(s) && s[i] == '/' {
		return "", "", false
	}
	for j := i; j < len(s); {
		c, n := decodeRune(s[j:])
		if c == '?' {
			for k := j; k < len(s); {
				c, n := decodeRune(s[k:])
				if isJSSpace(c) {
					return "", "", false
				}
				k += n
			}
			return s[:j], s[j:], true
		}
		if isJSSpace(c) {
			return "", "", false
		}
		j += n
	}
	return s, "", true
}

// protocolLen is the length of what /^[a-z0-9.+-]+:/i matches, 0 for no match.
func protocolLen(s string) int {
	i := 0
	for i < len(s) {
		c := s[i] | 0x20
		if !(c >= 'a' && c <= 'z' || s[i] >= '0' && s[i] <= '9' || s[i] == '.' || s[i] == '+' || s[i] == '-') {
			break
		}
		i++
	}
	if i == 0 || i == len(s) || s[i] != ':' {
		return 0
	}
	return i + 1
}

// hostPattern is /^\/\/[^@/]+@[^@/]+/.test(s).
func hostPattern(s string) bool {
	if !strings.HasPrefix(s, "//") {
		return false
	}
	i := 2
	for i < len(s) && s[i] != '@' && s[i] != '/' {
		i++
	}
	return i > 2 && i+1 < len(s) && s[i] == '@' && s[i+1] != '@' && s[i+1] != '/'
}

func isIpv6Hostname(h string) bool { return h != "" && h[0] == '[' && h[len(h)-1] == ']' }

func asciiLower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 0x20
		}
	}
	return string(b)
}

func autoEscape(rest string) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(rest); i++ {
		if e, ok := escapedCodes[rest[i]]; ok {
			b.WriteString(rest[last:i])
			b.WriteString(e)
			last = i + 1
		}
	}
	if last == 0 {
		return rest
	}
	b.WriteString(rest[last:])
	return b.String()
}

func (l *legacy) qsParse(x *run, s string) js.Value {
	return x.call(x.get(l.querystring, "parse"), l.querystring, x.str(s))
}

func (l *legacy) nullProtoObject(x *run) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	o, err := l.r.NewObject()
	if err == nil {
		err = o.SetPrototype(l.null)
	}
	x.err = err
	return o
}

// construct is Url(): its twelve fields, all null.
func (l *legacy) construct(call js.FunctionCall) (js.Value, error) {
	x := &run{l: l}
	for _, k := range urlFields {
		x.set(call.This, k, l.null)
	}
	return js.Value{}, x.err
}

// parse is Url.prototype.parse(url, parseQueryString, slashesDenoteHost).
func (l *legacy) parse(call js.FunctionCall) (js.Value, error) {
	r := l.r
	this := call.This
	if err := nerrors.ValidateString(r, call.Argument(0), "url"); err != nil {
		return js.Value{}, err
	}
	url := call.Argument(0).String()
	parseQueryString := call.Argument(1).ToBoolean()
	slashesDenoteHost := call.Argument(2).ToBoolean()
	x := &run{l: l}

	// Trim, and turn backslashes before the query or hash into slashes, as browsers do.
	hasHash, hasAt := false, false
	start, end, lastPos := -1, -1, 0
	rest := ""
	inWs, split := false, false
	for i := 0; i < len(url); {
		c, size := decodeRune(url[i:])
		isWs := c < 33 || c == 0xA0 || c == 0xFEFF
		if start == -1 {
			if isWs {
				i += size
				continue
			}
			lastPos, start = i, i
		} else if inWs {
			if !isWs {
				end, inWs = -1, false
			}
		} else if isWs {
			end, inWs = i, true
		}
		if !split {
			switch c {
			case '@':
				hasAt = true
			case '#':
				hasHash, split = true, true
			case '?':
				split = true
			case '\\':
				rest += url[lastPos:i] + "/"
				lastPos = i + 1
			}
		} else if !hasHash && c == '#' {
			hasHash = true
		}
		i += size
	}
	if start != -1 {
		switch {
		case lastPos == start && end == -1:
			rest = url[start:]
		case lastPos == start:
			rest = url[start:end]
		case end == -1 && lastPos < len(url):
			rest += url[lastPos:]
		case end != -1 && lastPos < end:
			rest += url[lastPos:end]
		}
	}

	if !slashesDenoteHost && !hasHash && !hasAt {
		if path, search, ok := simplePath(rest); ok {
			x.setStr(this, "path", rest)
			x.setStr(this, "href", rest)
			x.setStr(this, "pathname", path)
			if search != "" {
				x.setStr(this, "search", search)
				if parseQueryString {
					x.set(this, "query", l.qsParse(x, search[1:]))
				} else {
					x.setStr(this, "query", search[1:])
				}
			} else if parseQueryString {
				x.set(this, "search", l.null)
				x.set(this, "query", l.nullProtoObject(x))
			}
			return this, x.err
		}
	}

	proto, lowerProto := "", ""
	if n := protocolLen(rest); n > 0 {
		proto = rest[:n]
		lowerProto = asciiLower(proto)
		x.setStr(this, "protocol", lowerProto)
		rest = rest[n:]
	}
	hasProto := proto != ""

	// user@server is always a host, and //foo/bar is host foo, path /bar, as a browser resolves
	// it relative to a page.
	slashes := false
	if slashesDenoteHost || hasProto || hostPattern(rest) {
		slashes = strings.HasPrefix(rest, "//")
		if slashes && !(hasProto && hostlessProtocol[lowerProto]) {
			rest = rest[2:]
			x.set(this, "slashes", x.l.val(true))
		}
	}

	if !(hasProto && hostlessProtocol[lowerProto]) && (slashes || (hasProto && !slashedProtocol[proto])) {
		// The first /, ?, ; or # ends the host. Left of the last @, characters no host may have are
		// allowed, unless a host-ending character comes before it: http://a@b@c/ is user a@b on
		// host c, http://a@b?@c user a on host b with path /?@c.
		hostEnd, atSign, nonHost := -1, -1, -1
		for i := 0; i < len(rest); i++ {
			switch rest[i] {
			case '\t', '\n', '\r':
				rest = goutil.Concat(rest[:i], rest[i+1:])
				i--
			case ' ', '"', '%', '\'', ';', '<', '>', '\\', '^', '`', '{', '|', '}':
				if nonHost == -1 {
					nonHost = i
				}
			case '#', '/', '?':
				if nonHost == -1 {
					nonHost = i
				}
				hostEnd = i
			case '@':
				atSign = i
				nonHost = -1
			}
			if hostEnd != -1 {
				break
			}
		}
		start := 0
		if atSign != -1 {
			x.set(this, "auth", x.call(l.decodeURIComp, js.Value{}, x.str(rest[:atSign])))
			start = atSign + 1
		}
		if nonHost == -1 {
			x.setStr(this, "host", rest[start:])
			rest = ""
		} else {
			x.setStr(this, "host", rest[start:nonHost])
			rest = rest[nonHost:]
		}
		x.invoke(this, "parseHost", "this.parseHost")
		if !x.get(this, "hostname").IsString() {
			x.set(this, "hostname", l.empty)
		}
		if x.err != nil {
			return js.Value{}, x.err
		}
		hostname := x.get(this, "hostname").String()
		ipv6 := isIpv6Hostname(hostname)
		if !ipv6 {
			rest = l.getHostname(x, this, rest, hostname, url)
		}
		if h := x.get(this, "hostname").String(); wtf8.CountUnits(h) > 255 {
			x.set(this, "hostname", l.empty)
		} else {
			x.setStr(this, "hostname", l.lower(x, h))
		}
		if x.err != nil {
			return js.Value{}, x.err
		}
		if h := x.get(this, "hostname").String(); h != "" {
			if ipv6 {
				if strings.ContainsAny(h, "\x00\t\n\r #%/<>?@\\^|") {
					return js.Value{}, invalidURL(r, url, nil)
				}
			} else {
				// IDNA: a domain with non-ASCII labels punycoded. A host that comes out empty, or
				// with a character the checks above keep out, can only be toASCII's doing: a
				// spoofing route, so it throws rather than moving the rest into the path.
				a, _ := whatwgurl.DomainToASCII(h)
				x.setStr(this, "hostname", a)
				if a == "" || strings.ContainsAny(a, "\x00\t\n\r #%/:<>?@[\\]^|") {
					if x.err != nil {
						return js.Value{}, x.err
					}
					return js.Value{}, invalidURL(r, url, nil)
				}
			}
		}
		p := l.empty
		if port := x.get(this, "port"); port.ToBoolean() {
			p = x.add(x.str(":"), port)
		}
		x.set(this, "host", x.add(or(x.get(this, "hostname"), l.empty), p))
		if ipv6 {
			h := x.get(this, "hostname").String()
			if len(h) >= 2 {
				h = h[1 : len(h)-1]
			} else {
				h = ""
			}
			x.setStr(this, "hostname", h)
			if !strings.HasPrefix(rest, "/") {
				rest = "/" + rest
			}
		}
	}

	if !(hasProto && unsafeProtocol[lowerProto]) {
		rest = autoEscape(rest)
	}

	questionIdx, hashIdx := -1, -1
	for i := 0; i < len(rest); i++ {
		if rest[i] == '#' {
			x.setStr(this, "hash", rest[i:])
			hashIdx = i
			break
		}
		if rest[i] == '?' && questionIdx == -1 {
			questionIdx = i
		}
	}
	if questionIdx != -1 {
		search, query := rest[questionIdx:], rest[questionIdx+1:]
		if hashIdx != -1 {
			search, query = rest[questionIdx:hashIdx], rest[questionIdx+1:hashIdx]
		}
		x.setStr(this, "search", search)
		x.setStr(this, "query", query)
		if parseQueryString {
			x.set(this, "query", l.qsParse(x, query))
		}
	} else if parseQueryString {
		x.set(this, "search", l.null)
		x.set(this, "query", l.nullProtoObject(x))
	}

	firstIdx := hashIdx
	if questionIdx != -1 && (hashIdx == -1 || questionIdx < hashIdx) {
		firstIdx = questionIdx
	}
	if firstIdx == -1 {
		if rest != "" {
			x.setStr(this, "pathname", rest)
		}
	} else if firstIdx > 0 {
		x.setStr(this, "pathname", rest[:firstIdx])
	}
	if slashedProtocol[lowerProto] && hasProto && x.get(this, "hostname").ToBoolean() && !x.get(this, "pathname").ToBoolean() {
		x.setStr(this, "pathname", "/")
	}

	// path, for http.request.
	if x.get(this, "pathname").ToBoolean() || x.get(this, "search").ToBoolean() {
		p := or(x.get(this, "pathname"), l.empty)
		s := or(x.get(this, "search"), l.empty)
		x.set(this, "path", x.add(p, s))
	}
	x.set(this, "href", x.invoke(this, "format", "this.format"))
	return this, x.err
}

func (l *legacy) lower(x *run, s string) string {
	if x.err != nil {
		return ""
	}
	if wtf8.IsASCII(s) {
		return asciiLower(s)
	}
	out, err := nodeutil.ToLowerCase(l.r, x.str(s))
	x.err = err
	return out
}

// getHostname ends the hostname at a character no host has, moving the rest of it into the path.
// A colon there is a port no URL parser accepts, which url.parse lets through with a warning, once.
func (l *legacy) getHostname(x *run, self js.Value, rest, hostname, url string) string {
	for i := 0; i < len(hostname); i++ {
		switch c := hostname[i]; c {
		case '/', '\\', '#', '?', ':':
			if !l.portWarned && c == ':' {
				if x.err == nil {
					x.err = warning.Emit(l.r, "The URL "+url+" is invalid. Future versions of Node.js will throw an error.", "DeprecationWarning", "DEP0170")
				}
				l.portWarned = true
			}
			x.setStr(self, "hostname", hostname[:i])
			return goutil.Concat("/", hostname[i:], rest)
		}
	}
	return rest
}

// parseHost is Url.prototype.parseHost: host's trailing :port moved into port and hostname.
func (l *legacy) parseHost(call js.FunctionCall) (js.Value, error) {
	this := call.This
	x := &run{l: l}
	host := x.get(this, "host")
	hs := x.toString(host)
	i := len(hs)
	for i > 0 && hs[i-1] >= '0' && hs[i-1] <= '9' {
		i--
	}
	if i > 0 && hs[i-1] == ':' {
		port := hs[i-1:]
		if port != ":" {
			x.setStr(this, "port", port[1:])
		}
		if host.IsString() {
			host = x.str(hs[:i-1])
		} else {
			host = x.invoke(host, "slice", "host.slice", x.num(0), x.num(x.length(host)-float64(len(port))))
		}
	}
	if host.ToBoolean() {
		x.set(this, "hostname", host)
	}
	return js.Value{}, x.err
}

// encodeAuth is node's encodeStr(auth, noEscapeAuth, hexTable).
func (l *legacy) encodeAuth(x *run, auth js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	noEscape := func(c uint16) bool { return int(c) < len(noEscapeAuth) && noEscapeAuth[c] }
	if auth.IsString() {
		out, err := querystring.EncodeStr(l.r, wtf8.Decode(auth.String()), noEscape, querystring.HexTable)
		if err != nil {
			x.err = err
			return js.Value{}
		}
		return x.str(wtf8.Encode(out))
	}
	lv := x.get(auth, "length")
	if isCode(lv, 0) {
		return l.empty
	}
	n := x.toNumber(lv)
	if !(n > 0) {
		return auth
	}
	units := wtf8.Decode(x.toString(auth))
	k := len(units)
	if n < float64(k) {
		k = int(n)
	}
	lastPos := 0
	for i := k - 1; i >= 0; i-- {
		if !noEscape(units[i]) {
			lastPos = i + 1
			break
		}
	}
	if lastPos == 0 {
		return auth
	}
	out, err := querystring.EncodeStr(l.r, units[:k], noEscape, querystring.HexTable)
	if err != nil {
		x.err = err
		return js.Value{}
	}
	if lastPos < k {
		out = append(out, units[k:]...)
	}
	return x.str(wtf8.Encode(out))
}

// format is Url.prototype.format.
func (l *legacy) format(call js.FunctionCall) (js.Value, error) {
	this := call.This
	x := &run{l: l}
	auth := or(x.get(this, "auth"), l.empty)
	if auth.ToBoolean() {
		auth = x.add(l.encodeAuth(x, auth), x.str("@"))
	}
	protocol := or(x.get(this, "protocol"), l.empty)
	pathname := or(x.get(this, "pathname"), l.empty)
	hash := or(x.get(this, "hash"), l.empty)
	host := l.empty
	query := l.empty

	if h := x.get(this, "host"); h.ToBoolean() {
		host = x.add(auth, h)
	} else if hn := x.get(this, "hostname"); hn.ToBoolean() {
		var hv js.Value
		if l.hasColon(x, hn) && !isIpv6Hostname(x.toString(hn)) {
			hv = x.add(x.add(x.str("["), hn), x.str("]"))
		} else {
			hv = hn
		}
		host = x.add(auth, hv)
		if port := x.get(this, "port"); port.ToBoolean() {
			host = x.add(host, x.add(x.str(":"), port))
		}
	}

	if q := x.get(this, "query"); q.IsObject() && !q.IsFunction() {
		query = x.call(x.get(l.querystring, "stringify"), l.querystring, q)
	}
	search := x.get(this, "search")
	if !search.ToBoolean() {
		search = l.empty
		if query.ToBoolean() {
			search = x.add(x.str("?"), query)
		}
	}

	if protocol.ToBoolean() && !isCode(x.codeAt(protocol, x.length(protocol)-1, "protocol.charCodeAt"), ':') {
		protocol = x.add(protocol, x.str(":"))
	}

	pathname = l.escapePathname(x, pathname)

	// Only the slashed protocols get //, not mailto:, xmpp: and the like, unless they had it.
	if x.get(this, "slashes").ToBoolean() || protocol.IsString() && slashedProtocol[protocol.String()] {
		if x.get(this, "slashes").ToBoolean() || host.ToBoolean() {
			if pathname.ToBoolean() && !isCode(x.codeAt(pathname, 0, "pathname.charCodeAt"), '/') {
				pathname = x.add(x.str("/"), pathname)
			}
			host = x.add(x.str("//"), host)
		} else if p := protocol.String(); len(p) >= 4 && p[:4] == "file" {
			host = x.str("//")
		}
	}

	if search.IsString() {
		search = x.str(strings.ReplaceAll(search.String(), "#", "%23"))
	} else {
		search = x.invoke(search, "replaceAll", "search.replaceAll", x.str("#"), x.str("%23"))
	}
	if hash.ToBoolean() && !isCode(x.codeAt(hash, 0, "hash.charCodeAt"), '#') {
		hash = x.add(x.str("#"), hash)
	}
	if search.ToBoolean() && !isCode(x.codeAt(search, 0, "search.charCodeAt"), '?') {
		search = x.add(x.str("?"), search)
	}
	out := x.add(x.add(x.add(x.add(protocol, host), pathname), search), hash)
	return out, x.err
}

func (l *legacy) hasColon(x *run, hn js.Value) bool {
	if hn.IsString() {
		return strings.Contains(hn.String(), ":")
	}
	return x.invoke(hn, "includes", "this.hostname.includes", x.str(":")).ToBoolean()
}

// escapePathname is pathname with # and ? percent-encoded.
func (l *legacy) escapePathname(x *run, pathname js.Value) js.Value {
	if pathname.IsString() {
		s := pathname.String()
		if !strings.ContainsAny(s, "#?") {
			return pathname
		}
		return x.str(strings.NewReplacer("#", "%23", "?", "%3F").Replace(s))
	}
	out := l.empty
	lastPos := 0
	slice := func(args ...float64) js.Value {
		vals := make([]js.Value, len(args))
		for i, a := range args {
			vals[i] = x.num(a)
		}
		return x.invoke(pathname, "slice", "pathname.slice", vals...)
	}
	for i := 0; float64(i) < x.length(pathname) && x.err == nil; i++ {
		c := x.codeAt(pathname, float64(i), "pathname.charCodeAt")
		var e string
		switch {
		case isCode(c, '#'):
			e = "%23"
		case isCode(c, '?'):
			e = "%3F"
		default:
			continue
		}
		if i-lastPos > 0 {
			out = x.add(out, slice(float64(lastPos), float64(i)))
		}
		out = x.add(out, x.str(e))
		lastPos = i + 1
	}
	if lastPos > 0 {
		if float64(lastPos) != x.length(pathname) {
			return x.add(out, slice(float64(lastPos)))
		}
		return out
	}
	return pathname
}

func (l *legacy) href(x *run, result js.Value) (js.Value, error) {
	x.set(result, "href", x.invoke(result, "format", "result.format"))
	if x.err != nil {
		return js.Value{}, x.err
	}
	return result, nil
}

func slashedHas(v js.Value) bool  { return v.IsString() && slashedProtocol[v.String()] }
func hostlessHas(v js.Value) bool { return v.IsString() && hostlessProtocol[v.String()] }

// authInHost moves a user@ that ended up in result.host into result.auth.
func (l *legacy) authInHost(x *run, result js.Value) {
	if !x.get(result, "host").ToBoolean() {
		return
	}
	h := x.get(result, "host")
	var at float64
	if h.IsString() {
		at = float64(strings.IndexByte(h.String(), '@'))
	} else {
		at = x.toNumber(x.invoke(h, "indexOf", "result.host.indexOf", x.str("@")))
	}
	if !(at > 0) || x.err != nil {
		return
	}
	parts := x.split(x.get(result, "host"), "@", "result.host.split")
	x.set(result, "auth", shift(&parts))
	v := shift(&parts)
	x.set(result, "hostname", v)
	x.set(result, "host", v)
}

// resolveObject is Url.prototype.resolveObject(relative).
func (l *legacy) resolveObject(call js.FunctionCall) (js.Value, error) {
	this := call.This
	relative := call.Argument(0)
	x := &run{l: l}
	if relative.IsString() {
		rel := x.newURL()
		x.invoke(rel, "parse", "rel.parse", relative, l.val(false), l.val(true))
		relative = rel
	}
	result := x.newURL()
	x.call(l.objectAssign, js.Value{}, result, this)

	// The hash always comes from relative; an empty href leaves the rest as it was.
	x.set(result, "hash", x.get(relative, "hash"))
	if isStr(x.get(relative, "href"), "") {
		return l.href(x, result)
	}

	// //foo/bar keeps only the protocol.
	if x.get(relative, "slashes").ToBoolean() && !x.get(relative, "protocol").ToBoolean() {
		keys := x.items(x.call(l.objectKeys, js.Value{}, relative))
		if x.err != nil {
			return js.Value{}, x.err
		}
		acc, err := l.r.NewObject()
		if err != nil {
			return js.Value{}, err
		}
		for _, k := range keys {
			if !isStr(k, "protocol") {
				x.set(acc, k.String(), x.get(relative, k.String()))
			}
		}
		x.call(l.objectAssign, js.Value{}, result, acc)
		if slashedHas(x.get(result, "protocol")) && x.get(result, "hostname").ToBoolean() && !x.get(result, "pathname").ToBoolean() {
			x.setStr(result, "pathname", "/")
			x.setStr(result, "path", "/")
		}
		return l.href(x, result)
	}

	if x.get(relative, "protocol").ToBoolean() && !x.get(relative, "protocol").StrictEquals(x.get(result, "protocol")) {
		// A protocol other than a slashed one is taken whole. A slashed one other than file:
		// must have a host, and a path when there was one; file: drops the host.
		if !slashedHas(x.get(relative, "protocol")) {
			x.call(l.objectAssign, js.Value{}, result, relative)
			return l.href(x, result)
		}
		x.set(result, "protocol", x.get(relative, "protocol"))
		if !x.get(relative, "host").ToBoolean() && !isFileProtocol(x.toString(x.get(relative, "protocol"))) && !hostlessHas(x.get(relative, "protocol")) {
			relPath := x.split(or(x.get(relative, "pathname"), l.empty), "/", "(relative.pathname || \"\").split")
			for len(relPath) > 0 && x.err == nil {
				v := shift(&relPath)
				x.set(relative, "host", v)
				if v.ToBoolean() {
					break
				}
			}
			if !x.get(relative, "host").ToBoolean() {
				x.set(relative, "host", l.empty)
			}
			if !x.get(relative, "hostname").ToBoolean() {
				x.set(relative, "hostname", l.empty)
			}
			if len(relPath) == 0 || !isStr(relPath[0], "") {
				relPath = prepend(l.empty, relPath)
			}
			if len(relPath) < 2 {
				relPath = prepend(l.empty, relPath)
			}
			x.setStr(result, "pathname", x.join(relPath))
		} else {
			x.set(result, "pathname", x.get(relative, "pathname"))
		}
		x.set(result, "search", x.get(relative, "search"))
		x.set(result, "query", x.get(relative, "query"))
		x.set(result, "host", or(x.get(relative, "host"), l.empty))
		x.set(result, "auth", x.get(relative, "auth"))
		if hn := x.get(relative, "hostname"); hn.ToBoolean() {
			x.set(result, "hostname", hn)
		} else {
			x.set(result, "hostname", x.get(relative, "host"))
		}
		x.set(result, "port", x.get(relative, "port"))
		l.setPath(x, result)
		if !x.get(result, "slashes").ToBoolean() {
			x.set(result, "slashes", x.get(relative, "slashes"))
		}
		return l.href(x, result)
	}

	isSourceAbs := x.get(result, "pathname").ToBoolean() && x.firstIs(x.get(result, "pathname"), '/', "result.pathname.charAt")
	isRelAbs := x.get(relative, "host").ToBoolean() ||
		x.get(relative, "pathname").ToBoolean() && x.firstIs(x.get(relative, "pathname"), '/', "relative.pathname.charAt")
	mustEndAbs := isRelAbs || isSourceAbs || x.get(result, "host").ToBoolean() && x.get(relative, "pathname").ToBoolean()
	removeAllDots := mustEndAbs
	var srcPath, relPath []js.Value
	if x.get(result, "pathname").ToBoolean() {
		srcPath = x.split(x.get(result, "pathname"), "/", "result.pathname.split")
	}
	if x.get(relative, "pathname").ToBoolean() {
		relPath = x.split(x.get(relative, "pathname"), "/", "relative.pathname.split")
	}
	noLeadingSlashes := x.get(result, "protocol").ToBoolean() && !slashedHas(x.get(result, "protocol"))

	// A URL that is not slashed lets ../.. climb up to the host too, so the host goes into the
	// path while dots are resolved, and comes back after.
	if noLeadingSlashes {
		x.set(result, "hostname", l.empty)
		x.set(result, "port", l.null)
		if x.get(result, "host").ToBoolean() {
			if len(srcPath) > 0 && isStr(srcPath[0], "") {
				srcPath[0] = x.get(result, "host")
			} else {
				srcPath = prepend(x.get(result, "host"), srcPath)
			}
		}
		x.set(result, "host", l.empty)
		if x.get(relative, "protocol").ToBoolean() {
			x.set(relative, "hostname", l.null)
			x.set(relative, "port", l.null)
			x.set(result, "auth", l.null)
			if x.get(relative, "host").ToBoolean() {
				if len(relPath) > 0 && isStr(relPath[0], "") {
					relPath[0] = x.get(relative, "host")
				} else {
					relPath = prepend(x.get(relative, "host"), relPath)
				}
			}
			x.set(relative, "host", l.null)
		}
		mustEndAbs = mustEndAbs && (len(relPath) > 0 && isStr(relPath[0], "") || len(srcPath) > 0 && isStr(srcPath[0], ""))
	}

	switch {
	case isRelAbs:
		if x.get(relative, "host").ToBoolean() || isStr(x.get(relative, "host"), "") {
			if !x.get(result, "host").StrictEquals(x.get(relative, "host")) {
				x.set(result, "auth", l.null)
			}
			x.set(result, "host", x.get(relative, "host"))
			x.set(result, "port", x.get(relative, "port"))
		}
		if x.get(relative, "hostname").ToBoolean() || isStr(x.get(relative, "hostname"), "") {
			if !x.get(result, "hostname").StrictEquals(x.get(relative, "hostname")) {
				x.set(result, "auth", l.null)
			}
			x.set(result, "hostname", x.get(relative, "hostname"))
		}
		x.set(result, "search", x.get(relative, "search"))
		x.set(result, "query", x.get(relative, "query"))
		srcPath = relPath
	case len(relPath) > 0:
		// Relative: the last segment goes, the new path takes its place.
		if len(srcPath) > 0 {
			srcPath = srcPath[:len(srcPath)-1]
		}
		srcPath = append(append([]js.Value(nil), srcPath...), relPath...)
		x.set(result, "search", x.get(relative, "search"))
		x.set(result, "query", x.get(relative, "query"))
	case !x.get(relative, "search").IsNullish():
		// Only a search, like href='?foo'.
		if noLeadingSlashes {
			v := shift(&srcPath)
			x.set(result, "host", v)
			x.set(result, "hostname", v)
			l.authInHost(x, result)
		}
		x.set(result, "search", x.get(relative, "search"))
		x.set(result, "query", x.get(relative, "query"))
		l.setPathOrNull(x, result)
		return l.href(x, result)
	}
	if x.err != nil {
		return js.Value{}, x.err
	}

	if len(srcPath) == 0 {
		x.set(result, "pathname", l.null)
		if s := x.get(result, "search"); s.ToBoolean() {
			x.set(result, "path", x.add(x.str("/"), x.get(result, "search")))
		} else {
			x.set(result, "path", l.null)
		}
		return l.href(x, result)
	}

	// A path ending in . or .. gets a trailing slash; one ending in anything else does not.
	last := srcPath[len(srcPath)-1]
	hasTrailingSlash := (x.get(result, "host").ToBoolean() || x.get(relative, "host").ToBoolean() || len(srcPath) > 1) &&
		(isStr(last, ".") || isStr(last, "..")) || isStr(last, "")

	// Drop single dots and resolve double ones; up counts those climbing above the root.
	up := 0
	for i := len(srcPath) - 1; i >= 0; i-- {
		last = srcPath[i]
		switch {
		case isStr(last, "."):
			srcPath = append(srcPath[:i], srcPath[i+1:]...)
		case isStr(last, ".."):
			srcPath = append(srcPath[:i], srcPath[i+1:]...)
			up++
		case up > 0:
			srcPath = append(srcPath[:i], srcPath[i+1:]...)
			up--
		}
	}
	if !mustEndAbs && !removeAllDots {
		for ; up > 0; up-- {
			srcPath = prepend(x.str(".."), srcPath)
		}
	}
	if mustEndAbs && !(len(srcPath) > 0 && isStr(srcPath[0], "")) &&
		(len(srcPath) == 0 || !srcPath[0].ToBoolean() || !x.firstIs(srcPath[0], '/', "srcPath[0].charAt")) {
		srcPath = prepend(l.empty, srcPath)
	}
	if hasTrailingSlash && !strings.HasSuffix(x.join(srcPath), "/") {
		srcPath = append(srcPath, l.empty)
	}
	isAbsolute := len(srcPath) > 0 && (isStr(srcPath[0], "") || srcPath[0].ToBoolean() && x.firstIs(srcPath[0], '/', "srcPath[0].charAt"))

	if noLeadingSlashes {
		v := l.empty
		if !isAbsolute && len(srcPath) > 0 {
			v = shift(&srcPath)
		}
		x.set(result, "host", v)
		x.set(result, "hostname", v)
		l.authInHost(x, result)
	}
	mustEndAbs = mustEndAbs || x.get(result, "host").ToBoolean() && len(srcPath) > 0
	if mustEndAbs && !isAbsolute {
		srcPath = prepend(l.empty, srcPath)
	}
	if len(srcPath) == 0 {
		x.set(result, "pathname", l.null)
		x.set(result, "path", l.null)
	} else {
		x.setStr(result, "pathname", x.join(srcPath))
	}
	l.setPathOrNull(x, result)
	if a := x.get(relative, "auth"); a.ToBoolean() {
		x.set(result, "auth", a)
	} else {
		x.set(result, "auth", x.get(result, "auth"))
	}
	if !x.get(result, "slashes").ToBoolean() {
		x.set(result, "slashes", x.get(relative, "slashes"))
	}
	return l.href(x, result)
}

func isFileProtocol(s string) bool { return s == "file" || s == "file:" }

// setPath is `if (result.pathname || result.search) result.path = (pathname || ”) + (search || ”)`.
func (l *legacy) setPath(x *run, result js.Value) {
	if x.get(result, "pathname").ToBoolean() || x.get(result, "search").ToBoolean() {
		p := or(x.get(result, "pathname"), l.empty)
		s := or(x.get(result, "search"), l.empty)
		x.set(result, "path", x.add(p, s))
	}
}

// setPathOrNull is setPath where the test is pathname or search not being null.
func (l *legacy) setPathOrNull(x *run, result js.Value) {
	if !x.get(result, "pathname").IsNull() || !x.get(result, "search").IsNull() {
		p, s := l.empty, l.empty
		if x.get(result, "pathname").ToBoolean() {
			p = x.get(result, "pathname")
		}
		if x.get(result, "search").ToBoolean() {
			s = x.get(result, "search")
		}
		x.set(result, "path", x.add(p, s))
	}
}

// resolve is Url.prototype.resolve(relative).
func (l *legacy) resolve(call js.FunctionCall) (js.Value, error) {
	x := &run{l: l}
	rel := l.urlParse(x, call.Argument(0), l.val(false), l.val(true))
	obj := x.invoke(call.This, "resolveObject", "this.resolveObject", rel)
	out := x.invoke(obj, "format", "this.resolveObject(...).format")
	return out, x.err
}

// urlParse is url.parse(url, parseQueryString, slashesDenoteHost).
func (l *legacy) urlParse(x *run, u, parseQueryString, slashesDenoteHost js.Value) js.Value {
	if x.err != nil {
		return js.Value{}
	}
	if !l.parseWarned && l.pendingDeprecation {
		l.parseWarned = true
		if x.err = warning.Emit(l.r, "`url.parse()` behavior is not standardized and prone to errors that have security implications. "+
			"Use the WHATWG URL API instead. CVEs are not issued for `url.parse()` vulnerabilities.", "DeprecationWarning", "DEP0169"); x.err != nil {
			return js.Value{}
		}
	}
	if ok, err := l.r.InstanceOf(u, l.ctor); err != nil || ok {
		x.err = err
		return u
	}
	obj := x.newURL()
	x.invoke(obj, "parse", "urlObject.parse", u, parseQueryString, slashesDenoteHost)
	return obj
}

// urlFormat is url.format(urlObject, options).
func (l *legacy) urlFormat(call js.FunctionCall) (js.Value, error) {
	r := l.r
	o := call.Argument(0)
	x := &run{l: l}
	switch {
	case o.IsString():
		o = l.urlParse(x, o, js.Value{}, js.Value{})
	case !o.IsObject() || o.IsFunction():
		return js.Value{}, nerrors.ArgType(r, "urlObject", []string{"Object", "string"}, o)
	default:
		isURL, err := r.InstanceOf(o, l.urlCtor)
		if err != nil {
			return js.Value{}, err
		}
		if isURL {
			return l.formatURL(x, o, call.Argument(1))
		}
	}
	format := x.get(x.get(l.ctor, "prototype"), "format")
	if x.err != nil {
		return js.Value{}, x.err
	}
	switch {
	case format.SameAs(l.methods["format"]):
		return l.format(js.FunctionCall{This: o})
	case format.IsNullish():
		return js.Value{}, r.ThrowTypeError("Cannot read properties of %s (reading 'call')", format.String())
	case !format.IsFunction():
		return js.Value{}, r.ThrowTypeError("Url.prototype.format.call is not a function")
	}
	return format.Call(o)
}

// formatURL is url.format of a WHATWG URL: its href with the parts options leave out removed.
func (l *legacy) formatURL(x *run, u, options js.Value) (js.Value, error) {
	flags := []struct {
		name string
		v    bool
	}{{"fragment", true}, {"unicode", false}, {"search", true}, {"auth", true}}
	if options.ToBoolean() {
		if err := nerrors.ValidateObject(l.r, options, "options", 0); err != nil {
			return js.Value{}, err
		}
		for i := range flags {
			if v := x.get(options, flags[i].name); !v.IsNullish() {
				flags[i].v = v.ToBoolean()
			}
		}
	}
	href := x.toString(x.get(u, "href"))
	if x.err != nil {
		return js.Value{}, x.err
	}
	s, ok := formatHref(href, flags[0].v, flags[1].v, flags[2].v, flags[3].v)
	if !ok {
		return js.Value{}, nerrors.Throw(nerrors.NewNativeError(l.r, "TypeError", "ERR_INVALID_URL", "Invalid URL"))
	}
	return l.r.ToValue(s)
}

// requireURL is the url module: node's lib/url.js exports.
func requireURL(r *js.Runtime, module js.Value) error {
	m, err := modOf(r)
	if err != nil {
		return err
	}
	internal, err := builtin.Require(r, "internal/url")
	if err != nil {
		return err
	}
	l := &legacy{mod: m, methods: map[string]js.Value{}}
	l.impls = map[string]js.Func{"parse": l.parse, "format": l.format, "resolve": l.resolve, "resolveObject": l.resolveObject, "parseHost": l.parseHost}
	l.null, l.empty = m.val(nil), m.val("")
	prim, err := builtin.Primordials(r)
	if err != nil {
		return err
	}
	if l.objectKeys, err = prim.Get("ObjectKeys"); err != nil {
		return err
	}
	opts, err := builtin.Require(r, "internal/options")
	if err != nil {
		return err
	}
	getOption, err := opts.Get("getOptionValue")
	if err != nil {
		return err
	}
	pending, err := getOption.Call(js.Value{}, m.val("--pending-deprecation"))
	if err != nil {
		return err
	}
	l.pendingDeprecation = pending.ToBoolean()

	if l.ctor, err = r.NewScopedConstructor("Url", l.construct); err != nil {
		return err
	}
	proto, err := l.ctor.Get("prototype")
	if err != nil {
		return err
	}
	for _, md := range []struct {
		name   string
		length int
	}{{"parse", 3}, {"format", 0}, {"resolve", 1}, {"resolveObject", 1}, {"parseHost", 0}} {
		f, err := goutil.ScopedFunction(r, md.name, md.length, l.impls[md.name])
		if err != nil {
			return err
		}
		l.methods[md.name] = f
		if err := proto.Set(md.name, f); err != nil {
			return err
		}
	}

	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	fn := func(name string, length int, f js.Func) error {
		v, err := goutil.ScopedFunction(r, name, length, f)
		if err != nil {
			return err
		}
		return exports.Set(name, v)
	}
	if err := exports.Set("Url", l.ctor); err != nil {
		return err
	}
	parse := func(call js.FunctionCall) (js.Value, error) {
		x := &run{l: l}
		v := l.urlParse(x, call.Argument(0), call.Argument(1), call.Argument(2))
		return v, x.err
	}
	resolve := func(call js.FunctionCall) (js.Value, error) {
		x := &run{l: l}
		u := l.urlParse(x, call.Argument(0), l.val(false), l.val(true))
		v := x.invoke(u, "resolve", "urlParse(...).resolve", call.Argument(1))
		return v, x.err
	}
	resolveObject := func(call js.FunctionCall) (js.Value, error) {
		if !call.Argument(0).ToBoolean() {
			return call.Argument(1), nil
		}
		x := &run{l: l}
		u := l.urlParse(x, call.Argument(0), l.val(false), l.val(true))
		v := x.invoke(u, "resolveObject", "urlParse(...).resolveObject", call.Argument(1))
		return v, x.err
	}
	for _, e := range []struct {
		key, name string
		length    int
		f         js.Func
	}{{"parse", "urlParse", 3, parse}, {"resolve", "urlResolve", 2, resolve}, {"resolveObject", "urlResolveObject", 2, resolveObject},
		{"format", "urlFormat", 2, l.urlFormat}} {
		v, err := goutil.ScopedFunction(r, e.name, e.length, e.f)
		if err != nil {
			return err
		}
		if err := exports.Set(e.key, v); err != nil {
			return err
		}
	}
	for _, name := range []string{"URL", "URLPattern", "URLSearchParams", "domainToASCII", "domainToUnicode"} {
		v, err := internal.Get(name)
		if err != nil {
			return err
		}
		if err := exports.Set(name, v); err != nil {
			return err
		}
	}
	if err := fn("pathToFileURL", 2, func(call js.FunctionCall) (js.Value, error) {
		if err := nerrors.ValidateString(r, call.Argument(0), "path"); err != nil {
			return js.Value{}, err
		}
		return m.pathToFileURL(js.FunctionCall{Arguments: []js.Value{call.Argument(0), call.Argument(1)}})
	}); err != nil {
		return err
	}
	for _, name := range []string{"fileURLToPath", "urlToHttpOptions"} {
		v, err := internal.Get(name)
		if err != nil {
			return err
		}
		if err := exports.Set(name, v); err != nil {
			return err
		}
	}
	return module.Set("exports", exports)
}
