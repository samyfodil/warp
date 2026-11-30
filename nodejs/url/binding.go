package url

import (
	"strconv"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// internalBinding('url') (src/node_url.cc): parse, update and the rest return a URL's href and
// leave its parts' offsets in urlComponents, as node's do with ada's url_aggregator.

// node's url_update_action.
const (
	kProtocol = iota
	kHost
	kHostname
	kPort
	kUsername
	kPassword
	kPathname
	kSearch
	kHash
	kHref
)

func urlBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	prim, err := builtin.Primordials(r)
	if err != nil {
		return js.Value{}, err
	}
	u32, err := prim.Get("Uint32Array")
	if err != nil {
		return js.Value{}, err
	}
	nine, err := r.ToValue(9)
	if err != nil {
		return js.Value{}, err
	}
	components, err := r.New(u32, nine)
	if err != nil {
		return js.Value{}, err
	}
	if err := o.Set("urlComponents", components); err != nil {
		return js.Value{}, err
	}
	// publish writes rec's components and returns its href.
	publish := func(rec record) (js.Value, error) {
		c := rec.c
		for i, v := range []uint32{c.ProtocolEnd, c.UsernameEnd, c.HostStart, c.HostEnd, c.Port, c.PathnameStart, c.SearchStart, c.HashStart, rec.scheme} {
			if err := components.Set(strconv.Itoa(i), v); err != nil {
				return js.Value{}, err
			}
		}
		return r.ToValue(rec.href)
	}
	base := func(v js.Value) *string {
		if !v.IsString() {
			return nil
		}
		s := v.String()
		return &s
	}
	fns := map[string]js.Func{
		// parse(input, base, raiseException): the href, or undefined (or a throw) for failure.
		"parse": func(call js.FunctionCall) (js.Value, error) {
			input, b := call.Argument(0).String(), base(call.Argument(1))
			rec, ok := parseRecord(input, b)
			if !ok {
				if call.Argument(2).ToBoolean() {
					return js.Value{}, throwInvalidURL(r, input, b)
				}
				return js.Value{}, nil
			}
			return publish(rec)
		},
		"canParse": func(call js.FunctionCall) (js.Value, error) {
			_, ok := parseRecord(call.Argument(0).String(), base(call.Argument(1)))
			return r.ToValue(ok)
		},
		// pathToFileURL(path, windows, hostname).
		"pathToFileURL": func(call js.FunctionCall) (js.Value, error) {
			input := call.Argument(0).String()
			rec, ok := fileRecord(input, call.Argument(1).ToBoolean(), base(call.Argument(2)))
			if !ok {
				return js.Value{}, throwInvalidURL(r, input, nil)
			}
			return publish(rec)
		},
		// update(href, action, value): the new href, or false where the setter refuses it.
		"update": func(call js.FunctionCall) (js.Value, error) {
			action, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			rec, ok := updateRecord(call.Argument(0).String(), int(action), call.Argument(2).String())
			if !ok {
				return r.ToValue(false)
			}
			return publish(rec)
		},
		"getOrigin": func(call js.FunctionCall) (js.Value, error) {
			u, ok := whatwgurl.Parse(call.Argument(0).String(), nil)
			if !ok {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_URL", "Invalid URL"))
			}
			return r.ToValue(u.Origin())
		},
		// format(href, hash, unicode, search, auth).
		"format": func(call js.FunctionCall) (js.Value, error) {
			s, ok := formatHref(call.Argument(0).String(), call.Argument(1).ToBoolean(), call.Argument(2).ToBoolean(),
				call.Argument(3).ToBoolean(), call.Argument(4).ToBoolean())
			if !ok {
				return js.Value{}, nerrors.Throw(nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_URL", "Invalid URL"))
			}
			return r.ToValue(s)
		},
		"domainToASCII": func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(domainTo(call.Argument(0).String(), false))
		},
		"domainToUnicode": func(call js.FunctionCall) (js.Value, error) {
			return r.ToValue(domainTo(call.Argument(0).String(), true))
		},
	}
	for name, f := range fns {
		if err := goutil.SetScopedFunc(r, o, name, f); err != nil {
			return js.Value{}, err
		}
	}
	return o, nil
}

// formatHref is node's binding format(href, hash, unicode, search, auth): href without the
// fragment, query or credentials when those are false, its domain in Unicode when unicode is.
func formatHref(href string, hash, unicode, search, auth bool) (string, bool) {
	u, ok := whatwgurl.Parse(href, nil)
	if !ok {
		return "", false
	}
	if !hash {
		u.Fragment = nil
	}
	if unicode && u.HasHost && !strings.HasPrefix(u.Host, "[") {
		u.Host = whatwgurl.DomainToUnicode(u.Host)
	}
	if !search {
		u.Query = nil
	}
	if !auth {
		u.Username, u.Password = "", ""
	}
	return u.Href(), true
}

// domainTo is node's DomainToASCII / DomainToUnicode: the hostname "ws://x" takes for input, or ""
// when it refuses it; unicode gives its UTS #46 ToUnicode.
func domainTo(input string, unicode bool) string {
	if input == "" {
		return ""
	}
	u, _ := whatwgurl.Parse("ws://x", nil)
	if !u.SetHostname(input) {
		return ""
	}
	if unicode {
		return whatwgurl.DomainToUnicode(u.Host)
	}
	return u.Host
}

// encodePathChars is node's EncodePathChars: "file://" and path, with NUL, tab, LF, CR, space, '"',
// '#', '%', '?', '[', '\\' (on POSIX), ']', '^', '|' and '~' percent-encoded, and on Windows '\\'
// turned to '/'.
func encodePathChars(path string, windows bool) string {
	var b strings.Builder
	b.WriteString("file://")
	for i := 0; i < len(path); i++ {
		c := path[i]
		if windows && c == '\\' {
			b.WriteByte('/')
			continue
		}
		switch c {
		case 0, '\t', '\n', '\r', ' ', '"', '#', '%', '?', '[', '\\', ']', '^', '|', '~':
			const hex = "0123456789ABCDEF"
			b.WriteByte('%')
			b.WriteByte(hex[c>>4])
			b.WriteByte(hex[c&15])
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// invalidURL throws node's ERR_INVALID_URL, carrying the input and, when there was one, the base.
func invalidURL(r *js.Runtime, input string, base *string) error {
	e, err := nerrors.NewTypeError(r, "ERR_INVALID_URL", "Invalid URL")
	return withInput(r, e, err, input, base)
}

// throwInvalidURL is invalidURL as node's binding throws it (ThrowInvalidURL in node_url.cc).
func throwInvalidURL(r *js.Runtime, input string, base *string) error {
	e, err := nerrors.NewNativeError(r, "TypeError", "ERR_INVALID_URL", "Invalid URL")
	return withInput(r, e, err, input, base)
}

func withInput(r *js.Runtime, e js.Value, err error, input string, base *string) error {
	if err != nil {
		return err
	}
	if err := e.Set("input", input); err != nil {
		return err
	}
	if base != nil {
		if err := e.Set("base", *base); err != nil {
			return err
		}
	}
	return r.Throw(e)
}
