package require

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
)

// jsonValue is a decoded JSON value that keeps an object's keys in source order, which package.json's
// "exports" and "imports" depend on: the first condition that matches wins.
type jsonValue struct {
	kind  jsonKind
	str   string
	keys  []string
	obj   map[string]*jsonValue
	items []*jsonValue
}

type jsonKind uint8

const (
	jsonNull jsonKind = iota
	jsonBool
	jsonNumber
	jsonString
	jsonArray
	jsonObject
)

func (v *jsonValue) get(key string) *jsonValue {
	if v == nil || v.kind != jsonObject {
		return nil
	}
	return v.obj[key]
}

func (v *jsonValue) isNull() bool { return v == nil || v.kind == jsonNull }

func decodeOrdered(data []byte) (*jsonValue, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("unexpected data after the top-level value")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (*jsonValue, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			v := &jsonValue{kind: jsonObject, obj: map[string]*jsonValue{}}
			for dec.More() {
				kt, err := dec.Token()
				if err != nil {
					return nil, err
				}
				k := kt.(string)
				item, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				if _, dup := v.obj[k]; !dup {
					v.keys = append(v.keys, k)
				}
				v.obj[k] = item // JSON.parse keeps the last duplicate, in the first one's position
			}
			_, err := dec.Token()
			return v, err
		case '[':
			v := &jsonValue{kind: jsonArray}
			for dec.More() {
				item, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				v.items = append(v.items, item)
			}
			_, err := dec.Token()
			return v, err
		}
	case string:
		return &jsonValue{kind: jsonString, str: t}, nil
	case json.Number:
		return &jsonValue{kind: jsonNumber, str: t.String()}, nil
	case bool:
		return &jsonValue{kind: jsonBool, str: fmt.Sprint(t)}, nil
	case nil:
		return &jsonValue{kind: jsonNull}, nil
	}
	return nil, fmt.Errorf("unexpected token %v", tok)
}

// packageConfig is what the resolvers read from one package.json (node's PackageConfig).
type packageConfig struct {
	path    string // the package.json file
	exists  bool
	name    string
	main    string
	typ     string // "module", "commonjs" or "" (none)
	exports *jsonValue
	imports *jsonValue
	invalid error // the file does not parse
}

// readPackage reads the package.json at path, memoized per Registry (node reads each once).
func (r *RequireModule) readPackage(path string) *packageConfig {
	if pc, ok := r.pkgCache[path]; ok {
		return pc
	}
	pc := &packageConfig{path: path}
	r.pkgCache[path] = pc
	buf, err := r.source(path)
	if err != nil {
		return pc
	}
	pc.exists = true
	v, err := decodeOrdered(buf)
	if err != nil {
		pc.invalid = err
		return pc
	}
	if v.kind != jsonObject {
		return pc
	}
	if n := v.get("name"); n != nil && n.kind == jsonString {
		pc.name = n.str
	}
	if m := v.get("main"); m != nil && m.kind == jsonString {
		pc.main = m.str
	}
	if t := v.get("type"); t != nil && t.kind == jsonString && (t.str == "module" || t.str == "commonjs") {
		pc.typ = t.str
	}
	if e, ok := v.obj["exports"]; ok {
		pc.exports = e
	}
	if i := v.get("imports"); i != nil && i.kind == jsonObject {
		pc.imports = i
	}
	return pc
}

// packageScope is node's getPackageScopeConfig: the nearest package.json at or above file's
// directory, stopping at a node_modules directory (a package boundary). nil when there is none.
func (r *RequireModule) packageScope(file string) *packageConfig {
	dir := filepath.Dir(file)
	for {
		if filepath.Base(dir) == "node_modules" {
			return nil
		}
		if pc := r.readPackage(filepath.Join(dir, "package.json")); pc.exists {
			return pc
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

// packageType is the "type" of file's package scope ("" when none says).
func (r *RequireModule) packageType(file string) string {
	if pc := r.packageScope(file); pc != nil {
		return pc.typ
	}
	return ""
}

// parsePackageName splits a bare specifier into the package name and the subpath after it ("." for
// none), node's parsePackageName. ok is false for an invalid name.
func parsePackageName(spec string) (name, subpath string, ok bool) {
	sep := strings.IndexByte(spec, '/')
	if strings.HasPrefix(spec, "@") {
		if sep < 0 {
			return "", "", false
		}
		if j := strings.IndexByte(spec[sep+1:], '/'); j >= 0 {
			sep += 1 + j
		} else {
			sep = -1
		}
	}
	name = spec
	if sep >= 0 {
		name = spec[:sep]
	}
	if name == "" || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "\\%") {
		return "", "", false
	}
	return name, "." + spec[len(name):], true
}
