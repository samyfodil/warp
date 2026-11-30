package require

import (
	"encoding/base64"
	"net/url"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-sourcemap/sourcemap"

	"github.com/samyfodil/warp/js"
)

// Source maps: while source maps are enabled (SourceMapsEnabled: node's --enable-source-maps or
// process.setSourceMapsEnabled, off by default), a module whose source ends with a
// `//# sourceMappingURL=` comment gets its stack frames mapped through that map, as node maps them. The URL is an inline
// `data:application/json;base64,` map, or a path resolved against the module's own path and read
// through the Registry's SourceLoader. A map that cannot be loaded or parsed is ignored. The first
// module with a map installs the runtime's stack formatting callback (SetPrepareStackTrace), which
// writes each frame as V8 does and puts the original file, line and column in a mapped frame's place.

// SourceMapsEnabled reports whether r maps stack frames through source maps; the Node.js layer sets it
// to its process's setting. A module loaded while they are off keeps its frames as they are, as in
// node.
var SourceMapsEnabled = func(*js.Runtime) bool { return false }

// sourceMapFor returns the parsed source map of module p (src, its source), or nil; cached per path.
func (r *Registry) sourceMapFor(p, src string, load func(string) ([]byte, error)) *sourcemap.Consumer {
	r.Lock()
	defer r.Unlock()
	if sm, ok := r.sourceMaps[p]; ok {
		return sm
	}
	sm := r.loadSourceMap(p, src, load)
	if r.sourceMaps == nil {
		r.sourceMaps = make(map[string]*sourcemap.Consumer)
	}
	r.sourceMaps[p] = sm
	return sm
}

// mappedSource is the source map of module p, nil without one.
func (r *Registry) mappedSource(p string) *sourcemap.Consumer {
	r.Lock()
	defer r.Unlock()
	return r.sourceMaps[p]
}

// noteSourceMap reads module p's source map, and installs the stack formatting callback for the
// first module that has one.
func (r *RequireModule) noteSourceMap(p, src string) error {
	if filepath.Ext(p) == ".json" || !SourceMapsEnabled(r.runtime) {
		return nil
	}
	if r.r.sourceMapFor(p, src, r.source) == nil || r.stackMapped {
		return nil
	}
	r.stackMapped = true
	fn, err := r.runtime.NewFunction("prepareStackTrace", r.prepareStackTrace)
	if err != nil {
		return err
	}
	r.runtime.SetPrepareStackTrace(fn)
	return nil
}

// prepareStackTrace is the stack formatting callback, fn(global, error, callSites): a user's
// Error.prepareStackTrace when there is one, else V8's own text, "Name: message" then each frame,
// with a frame of a mapped module at its original position.
func (r *RequireModule) prepareStackTrace(call js.FunctionCall) (js.Value, error) {
	global, e, sites := call.Argument(0), call.Argument(1), call.Argument(2)
	if ctor, err := global.Get("Error"); err == nil && ctor.IsObject() {
		if user, err := ctor.Get("prepareStackTrace"); err == nil && user.IsFunction() {
			return user.Call(ctor, e, sites)
		}
	}
	head, err := r.errorToString.Call(e)
	if err != nil {
		return js.Value{}, err
	}
	var b strings.Builder
	b.WriteString(head.String())
	n, err := sites.Get("length")
	if err != nil {
		return js.Value{}, err
	}
	count, err := n.ToInteger()
	if err != nil {
		return js.Value{}, err
	}
	for i := 0; i < int(count); i++ {
		site, err := sites.Get(strconv.Itoa(i))
		if err != nil {
			return js.Value{}, err
		}
		frame, err := r.frameText(site)
		if err != nil {
			return js.Value{}, err
		}
		b.WriteString("\n    at ")
		b.WriteString(frame)
	}
	return r.runtime.ToValue(b.String())
}

// frameText is site as V8 writes a frame, its position the original one when its module is mapped.
func (r *RequireModule) frameText(site js.Value) (string, error) {
	call := func(name string) (js.Value, error) {
		f, err := site.Get(name)
		if err != nil {
			return js.Value{}, err
		}
		return f.Call(site)
	}
	text, err := call("toString")
	if err != nil {
		return "", err
	}
	file, err := call("getFileName")
	if err != nil || !file.IsString() {
		return text.String(), err
	}
	sm := r.r.mappedSource(file.String())
	if sm == nil || !SourceMapsEnabled(r.runtime) {
		return text.String(), nil
	}
	line, err := call("getLineNumber")
	if err != nil {
		return "", err
	}
	col, err := call("getColumnNumber")
	if err != nil {
		return "", err
	}
	l, err := line.ToInteger()
	if err != nil {
		return "", err
	}
	c, err := col.ToInteger()
	if err != nil {
		return "", err
	}
	// The map's generated and original columns are 0-based; frames are 1-based.
	source, _, ol, oc, ok := sm.Source(int(l), int(c)-1)
	if !ok {
		return text.String(), nil
	}
	if u := resolveSourcemapURL(file.String(), source); u != nil {
		source = u.String()
	}
	loc := file.String() + ":" + strconv.FormatInt(l, 10) + ":" + strconv.FormatInt(c, 10)
	s := text.String()
	k := strings.LastIndex(s, loc)
	if k < 0 {
		return s, nil
	}
	return s[:k] + source + ":" + strconv.Itoa(ol) + ":" + strconv.Itoa(oc+1) + s[k+len(loc):], nil
}

func (r *Registry) loadSourceMap(p, src string, load func(string) ([]byte, error)) *sourcemap.Consumer {
	smLine := extractSourceMapLine(src)
	if smLine == "" {
		return nil
	}
	urlStr := smLine[strings.Index(smLine, "=")+1:]
	var data []byte
	var err error
	if strings.HasPrefix(urlStr, "data:application/json") {
		data, err = base64.StdEncoding.DecodeString(urlStr[strings.Index(urlStr, ",")+1:])
	} else if u := resolveSourcemapURL(p, urlStr); u != nil {
		data, err = load(u.String())
	}
	if err != nil || data == nil {
		return nil
	}
	sm, err := sourcemap.Parse(p, data)
	if err != nil {
		return nil
	}
	return sm
}

// extractSourceMapLine returns the source's trailing `//# sourceMappingURL=` comment line, skipping
// blank lines.
func extractSourceMapLine(str string) string {
	for {
		p := strings.LastIndexByte(str, '\n')
		line := str[p+1:]
		if line != "" {
			if strings.HasPrefix(line, "//# sourceMappingURL=") {
				return line
			}
			break
		}
		if p >= 0 {
			str = str[:p]
		} else {
			break
		}
	}
	return ""
}

// resolveSourcemapURL resolves source (a sourceMappingURL, or a source a map names) against basename,
// the module's path, as goja's file.ResolveSourcemapURL does.
func resolveSourcemapURL(basename, source string) *url.URL {
	smURL, err := url.Parse(filepath.ToSlash(strings.TrimSpace(source)))
	if err == nil && !smURL.IsAbs() {
		basename = filepath.ToSlash(strings.TrimSpace(basename))
		baseURL, err1 := url.Parse(basename)
		if err1 == nil && path.IsAbs(baseURL.Path) {
			smURL = baseURL.ResolveReference(smURL)
		} else {
			// Both relative: ResolveReference would make it absolute, so join by hand.
			smURL, _ = url.Parse(path.Join(path.Dir(basename), smURL.Path))
		}
	}
	return smURL
}
