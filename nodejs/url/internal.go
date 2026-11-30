package url

import (
	"runtime"
	"strings"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/blob"
	"github.com/samyfodil/warp/nodejs/errors"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/whatwgurl"
)

// node's lib/internal/url.js: the module node's lib and users of internal/url require.

// installObjectURLMethods gives URL node's createObjectURL and revokeObjectURL, over the blob store.
func (m *mod) installObjectURLMethods() error {
	r := m.r
	create, err := goutil.ScopedFunction(r, "createObjectURL", 1, func(call js.FunctionCall) (js.Value, error) {
		return blob.CreateObjectURL(r, call.Argument(0))
	})
	if err != nil {
		return err
	}
	revoke, err := goutil.ScopedFunction(r, "revokeObjectURL", 1, func(call js.FunctionCall) (js.Value, error) {
		if len(call.Arguments) == 0 {
			return js.Value{}, errors.MissingArgs(r, "url")
		}
		u, err := call.Argument(0).ToString()
		if err != nil {
			return js.Value{}, err
		}
		return js.Value{}, blob.RevokeObjectURL(r, u)
	})
	if err != nil {
		return err
	}
	if err := m.urlCtor.DefineDataProperty("createObjectURL", create, true, true, true); err != nil {
		return err
	}
	return m.urlCtor.DefineDataProperty("revokeObjectURL", revoke, true, true, true)
}

// isURL reports whether v has the shape of a WHATWG URL: an href and a protocol, and no auth or
// path (which a legacy url.parse object has), read as node reads them.
func (m *mod) isURL(v js.Value) (bool, error) {
	if v.IsNullish() {
		return false, nil
	}
	for i, k := range []string{"href", "protocol", "auth", "path"} {
		x, err := goutil.Get(m.r, v, m.val(k))
		if err != nil {
			return false, err
		}
		if i < 2 && !x.ToBoolean() || i >= 2 && !x.IsUndefined() {
			return false, nil
		}
	}
	return true, nil
}

func (m *mod) fileURLToPath(call js.FunctionCall) (js.Value, error) {
	r := m.r
	path, options := call.Argument(0), call.Argument(1)
	var windows js.Value
	if !options.IsNullish() {
		var err error
		if windows, err = options.Get("windows"); err != nil {
			return js.Value{}, err
		}
	}
	if path.IsString() {
		var err error
		if path, err = r.Construct(m.urlCtor, m.urlCtor, path); err != nil {
			return js.Value{}, err
		}
	} else if ok, err := m.isURL(path); err != nil {
		return js.Value{}, err
	} else if !ok {
		return js.Value{}, errors.ArgType(r, "path", []string{"string", "URL"}, path)
	}
	protocol, err := path.Get("protocol")
	if err != nil {
		return js.Value{}, err
	}
	if protocol.String() != "file:" || !protocol.IsString() {
		return js.Value{}, errors.Coded(r, "TypeError", "ERR_INVALID_URL_SCHEME", "The URL must be of scheme file")
	}
	if windows.IsNullish() && runtime.GOOS == "windows" || windows.ToBoolean() {
		return m.pathFromURLWin32(path)
	}
	return m.pathFromURLPosix(path)
}

func (m *mod) urlParts(u js.Value) (hostname, pathname string, err error) {
	h, err := u.Get("hostname")
	if err != nil {
		return "", "", err
	}
	if hostname, err = h.ToString(); err != nil {
		return "", "", err
	}
	p, err := u.Get("pathname")
	if err != nil {
		return "", "", err
	}
	pathname, err = p.ToString()
	return hostname, pathname, err
}

func (m *mod) decodeURIComponent(s string) (string, error) {
	v, err := m.decodeURIComp.Call(js.Value{}, m.val(s))
	if err != nil {
		return "", err
	}
	return v.ToString()
}

func (m *mod) invalidFilePath(reason string) error {
	return errors.Coded(m.r, "TypeError", "ERR_INVALID_FILE_URL_PATH", "File URL path "+reason)
}

// encodedSeparator reports whether pathname has a percent-encoded "/" (or, on Windows, "\").
func encodedSeparator(pathname string, windows bool) bool {
	for n := 0; n < len(pathname); n++ {
		if pathname[n] != '%' || n+1 >= len(pathname) {
			continue
		}
		third := byte(0x20)
		if n+2 < len(pathname) {
			third = pathname[n+2] | 0x20
		}
		if pathname[n+1] == '2' && third == 'f' || windows && pathname[n+1] == '5' && third == 'c' {
			return true
		}
	}
	return false
}

func (m *mod) pathFromURLWin32(u js.Value) (js.Value, error) {
	hostname, pathname, err := m.urlParts(u)
	if err != nil {
		return js.Value{}, err
	}
	if encodedSeparator(pathname, true) {
		return js.Value{}, m.invalidFilePath("must not include encoded \\ or / characters")
	}
	if pathname, err = m.decodeURIComponent(strings.ReplaceAll(pathname, "/", "\\")); err != nil {
		return js.Value{}, err
	}
	if hostname != "" {
		// A UNC path; the host is shown as Unicode, a punycoded IDN decoded.
		return m.val(`\\` + domainTo(hostname, true) + pathname), nil
	}
	if len(pathname) < 3 || pathname[1]|0x20 < 'a' || pathname[1]|0x20 > 'z' || pathname[2] != ':' {
		return js.Value{}, m.invalidFilePath("must be absolute")
	}
	return m.val(pathname[1:]), nil
}

func (m *mod) pathFromURLPosix(u js.Value) (js.Value, error) {
	hostname, pathname, err := m.urlParts(u)
	if err != nil {
		return js.Value{}, err
	}
	if hostname != "" {
		return js.Value{}, errors.Coded(m.r, "TypeError", "ERR_INVALID_FILE_URL_HOST", `File URL host must be "localhost" or empty on `+runtime.GOOS)
	}
	if encodedSeparator(pathname, false) {
		return js.Value{}, m.invalidFilePath("must not include encoded / characters")
	}
	s, err := m.decodeURIComponent(pathname)
	if err != nil {
		return js.Value{}, err
	}
	return m.val(s), nil
}

func (m *mod) pathToFileURL(call js.FunctionCall) (js.Value, error) {
	r := m.r
	filepath, options := call.Argument(0), call.Argument(1)
	windows := runtime.GOOS == "windows"
	if !options.IsNullish() {
		w, err := options.Get("windows")
		if err != nil {
			return js.Value{}, err
		}
		if !w.IsNullish() {
			windows = w.ToBoolean()
		}
	}
	fp := filepath.String()
	isUNC := windows && filepath.IsString() && strings.HasPrefix(fp, `\\`)
	resolved := fp
	if !isUNC {
		flavor := "posix"
		if windows {
			flavor = "win32"
		}
		impl, err := m.path.Get(flavor)
		if err != nil {
			return js.Value{}, err
		}
		resolve, err := impl.Get("resolve")
		if err != nil {
			return js.Value{}, err
		}
		v, err := resolve.Call(impl, filepath)
		if err != nil {
			return js.Value{}, err
		}
		resolved = v.String()
	}
	if isUNC || windows && strings.HasPrefix(resolved, `\\`) {
		// \\server\share\resource; an extended \\?\UNC\ prefix is skipped.
		prefix := 2
		if strings.HasPrefix(resolved, `\\?\UNC\`) {
			prefix = 8
		}
		end := strings.IndexByte(resolved[min(prefix, len(resolved)):], '\\')
		if end >= 0 {
			end += prefix
		}
		switch end {
		case -1:
			return js.Value{}, errors.ArgValue(r, "path", m.val(resolved), "Missing UNC resource path")
		case 2:
			return js.Value{}, errors.ArgValue(r, "path", m.val(resolved), "Empty UNC servername")
		}
		host := resolved[prefix:end]
		rec, ok := fileRecord(resolved[end:], true, &host)
		if !ok {
			return js.Value{}, throwInvalidURL(r, resolved[end:], nil)
		}
		return m.newURL(rec)
	}
	// path.resolve drops a trailing separator; the URL keeps it.
	if last := lastByte(fp); last == '/' || windows && last == '\\' {
		sep, err := m.path.Get("sep")
		if err != nil {
			return js.Value{}, err
		}
		if string(lastByte(resolved)) != sep.String() {
			resolved += "/"
		}
	}
	rec, ok := fileRecord(resolved, windows, nil)
	if !ok {
		return js.Value{}, throwInvalidURL(r, resolved, nil)
	}
	return m.newURL(rec)
}

func lastByte(s string) byte {
	if s == "" {
		return 0
	}
	return s[len(s)-1]
}

// urlToHttpOptions is the options object http.request takes for a URL: the URL's own enumerable
// properties, then its parts.
func (m *mod) urlToHttpOptions(call js.FunctionCall) (js.Value, error) {
	r := m.r
	url := call.Argument(0)
	parts := map[string]js.Value{}
	for _, k := range []string{"hostname", "pathname", "port", "username", "password", "search"} {
		v, err := goutil.Get(r, url, m.val(k))
		if err != nil {
			return js.Value{}, err
		}
		parts[k] = v
	}
	options, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	if err := options.SetPrototype(m.val(nil)); err != nil {
		return js.Value{}, err
	}
	if _, err := m.objectAssign.Call(js.Value{}, options, url); err != nil {
		return js.Value{}, err
	}
	protocol, err := url.Get("protocol")
	if err != nil {
		return js.Value{}, err
	}
	hostname := parts["hostname"]
	if h := hostname.String(); hostname.IsString() && strings.HasPrefix(h, "[") {
		hostname = m.val(h[1 : len(h)-1])
	}
	hash, err := url.Get("hash")
	if err != nil {
		return js.Value{}, err
	}
	path := ""
	for _, k := range []string{"pathname", "search"} {
		if v := parts[k]; v.ToBoolean() {
			s, err := v.ToString()
			if err != nil {
				return js.Value{}, err
			}
			path += s
		}
	}
	href, err := url.Get("href")
	if err != nil {
		return js.Value{}, err
	}
	for _, kv := range []struct {
		k string
		v js.Value
	}{{"protocol", protocol}, {"hostname", hostname}, {"hash", hash}, {"search", parts["search"]}, {"pathname", parts["pathname"]}, {"path", m.val(path)}, {"href", href}} {
		if err := options.Set(kv.k, kv.v); err != nil {
			return js.Value{}, err
		}
	}
	if port := parts["port"]; !(port.IsString() && port.String() == "") {
		n, err := port.ToNumber()
		if err != nil {
			return js.Value{}, err
		}
		if err := options.Set("port", n); err != nil {
			return js.Value{}, err
		}
	}
	if user, pass := parts["username"], parts["password"]; user.ToBoolean() || pass.ToBoolean() {
		var auth [2]string
		for i, v := range []js.Value{user, pass} {
			s, err := v.ToString()
			if err != nil {
				return js.Value{}, err
			}
			if auth[i], err = m.decodeURIComponent(s); err != nil {
				return js.Value{}, err
			}
		}
		if err := options.Set("auth", auth[0]+":"+auth[1]); err != nil {
			return js.Value{}, err
		}
	}
	return options, nil
}

func (m *mod) domainTo(unicode bool) js.Func {
	return func(call js.FunctionCall) (js.Value, error) {
		if len(call.Arguments) < 1 {
			return js.Value{}, errors.MissingArgs(m.r, "domain")
		}
		s, err := call.Argument(0).ToString()
		if err != nil {
			return js.Value{}, err
		}
		return m.val(domainTo(s, unicode)), nil
	}
}

func loadInternalURL(r *js.Runtime, module js.Value) error {
	m, err := modOf(r)
	if err != nil {
		return err
	}
	exports, err := r.NewObject()
	if err != nil {
		return err
	}
	fn := func(name string, length int, f js.Func) js.Value {
		v, ferr := goutil.ScopedFunction(r, name, length, f)
		if ferr != nil && err == nil {
			err = ferr
		}
		return v
	}
	toPath := fn("toPathIfFileURL", 1, func(call js.FunctionCall) (js.Value, error) {
		v := call.Argument(0)
		if ok, err := m.isURL(v); err != nil || !ok {
			return v, err
		}
		return m.fileURLToPath(js.FunctionCall{This: js.Value{}, Arguments: []js.Value{v}})
	})
	install := fn("installObjectURLMethods", 0, func(js.FunctionCall) (js.Value, error) {
		return js.Value{}, m.installObjectURLMethods()
	})
	urlParse, perr := m.urlCtor.Get("parse")
	if perr != nil {
		return perr
	}
	qsInternal, qerr := builtin.Require(r, "internal/querystring")
	if qerr != nil {
		return qerr
	}
	encodeStr, eerr := qsInternal.Get("encodeStr")
	if eerr != nil {
		return eerr
	}
	pattern, berr := builtin.Binding(r, "url_pattern")
	if berr != nil {
		return berr
	}
	urlPattern, berr := pattern.Get("URLPattern")
	if berr != nil {
		return berr
	}
	actions, aerr := r.NewObject()
	if aerr != nil {
		return aerr
	}
	for i, k := range []string{"kProtocol", "kHost", "kHostname", "kPort", "kUsername", "kPassword", "kPathname", "kSearch", "kHash", "kHref"} {
		if err := actions.Set(k, i); err != nil {
			return err
		}
	}
	prim, perr := builtin.Primordials(r)
	if perr != nil {
		return perr
	}
	safeSet, serr := prim.Get("SafeSet")
	if serr != nil {
		return serr
	}
	set := func(items ...string) js.Value {
		vals := make([]js.Value, len(items))
		for i, s := range items {
			vals[i] = m.val(s)
		}
		arr, aerr := r.NewArray(vals...)
		if aerr != nil && err == nil {
			err = aerr
			return js.Value{}
		}
		s, cerr := r.Construct(safeSet, safeSet, arr)
		if cerr != nil && err == nil {
			err = cerr
		}
		return s
	}
	unsafe := set("javascript", "javascript:")
	hostless := set("javascript", "javascript:")
	slashed := set("http", "http:", "https", "https:", "ftp", "ftp:", "gopher", "gopher:", "file", "file:", "ws", "ws:", "wss", "wss:")
	getOrigin := fn("getURLOrigin", 1, func(call js.FunctionCall) (js.Value, error) {
		s, err := call.Argument(0).ToString()
		if err != nil {
			return js.Value{}, err
		}
		u, ok := whatwgurl.Parse(s, nil)
		if !ok {
			return js.Value{}, errors.Throw(errors.NewNativeError(r, "TypeError", "ERR_INVALID_URL", "Invalid URL"))
		}
		return m.val(u.Origin()), nil
	})
	for _, kv := range []struct {
		k string
		v js.Value
	}{
		{"fileURLToPath", fn("fileURLToPath", 1, m.fileURLToPath)},
		{"pathToFileURL", fn("pathToFileURL", 1, m.pathToFileURL)},
		{"toPathIfFileURL", toPath},
		{"installObjectURLMethods", install},
		{"URL", m.urlCtor},
		{"URLPattern", urlPattern},
		{"URLSearchParams", m.paramsCtor},
		{"URLParse", urlParse},
		{"domainToASCII", fn("domainToASCII", 1, m.domainTo(false))},
		{"domainToUnicode", fn("domainToUnicode", 1, m.domainTo(true))},
		{"urlToHttpOptions", fn("urlToHttpOptions", 1, m.urlToHttpOptions)},
		{"encodeStr", encodeStr},
		{"isURL", fn("isURL", 1, func(call js.FunctionCall) (js.Value, error) {
			ok, err := m.isURL(call.Argument(0))
			return m.val(ok), err
		})},
		{"urlUpdateActions", actions},
		{"getURLOrigin", getOrigin},
		{"unsafeProtocol", unsafe},
		{"hostlessProtocol", hostless},
		{"slashedProtocol", slashed},
	} {
		if err != nil {
			return err
		}
		if err := exports.Set(kv.k, kv.v); err != nil {
			return err
		}
	}
	if err != nil {
		return err
	}
	return module.Set("exports", exports)
}
