// Package stdlib holds the standard library warp ships: CPython 3.12's Lib files, mounted read-only
// as sys._stdlib_dir, of which the modules CPython freezes are frozen (docs/56 §7.25, §7.94).
package stdlib

import (
	"embed"
	"io/fs"
	"runtime"
	"strings"
)

//go:embed *.py all:unittest all:logging all:encodings all:urllib all:importlib all:re all:json all:html all:collections all:asyncio all:concurrent all:email all:http all:wsgiref all:tomllib all:zipfile all:__phello__ all:pydoc_data all:zoneinfo all:xml all:xmlrpc all:dbm all:multiprocessing all:ctypes all:curses all:sqlite3
var files embed.FS

// Source is the source of the frozen module name: a flat file (os.path.py), or one in a package
// directory (unittest/case.py for unittest.case, unittest/__init__.py for unittest.__init__).
func Source(name string) (string, bool) {
	if b, err := files.ReadFile(name + ".py"); err == nil {
		return string(b), true
	}
	b, err := files.ReadFile(FilePath(name))
	return string(b), err == nil
}

// FilePath is the file a module name is looked up in, relative to a source root: a.b is a/b.py,
// a.__init__ a/__init__.py.
func FilePath(name string) string { return strings.ReplaceAll(name, ".", "/") + ".py" }

// FS is the standard library as files, the tree mounted at sys._stdlib_dir.
func FS() fs.FS { return files }

type frozenEntry struct {
	orig string // the module whose source it is: "<p" is package p's __init__, "" frozen-only code
	pkg  bool
}

// frozen is CPython 3.12's table of frozen modules (Python/frozen.c, made by
// Tools/build/freeze_modules.py): importlib's bootstrap, the modules start-up and -m import, and
// the ones its tests import.
var frozen = map[string]frozenEntry{
	"_frozen_importlib":          {"importlib._bootstrap", false},
	"_frozen_importlib_external": {"importlib._bootstrap_external", false},
	"zipimport":                  {"zipimport", false},
	"abc":                        {"abc", false},
	"codecs":                     {"codecs", false},
	"io":                         {"io", false},
	"_collections_abc":           {"_collections_abc", false},
	"_sitebuiltins":              {"_sitebuiltins", false},
	"genericpath":                {"genericpath", false},
	"ntpath":                     {"ntpath", false},
	"posixpath":                  {"posixpath", false},
	"os.path":                    {osPath(), false},
	"os":                         {"os", false},
	"site":                       {"site", false},
	"stat":                       {"stat", false},
	"importlib.util":             {"importlib.util", false},
	"importlib.machinery":        {"importlib.machinery", false},
	"runpy":                      {"runpy", false},
	"__hello__":                  {"__hello__", false},
	"__hello_alias__":            {"__hello__", false},
	"__phello_alias__":           {"__hello__", true},
	"__phello_alias__.spam":      {"__hello__", false},
	"__phello__":                 {"__phello__", true},
	"__phello__.__init__":        {"<__phello__", false},
	"__phello__.ham":             {"__phello__.ham", true},
	"__phello__.ham.__init__":    {"<__phello__.ham", false},
	"__phello__.ham.eggs":        {"__phello__.ham.eggs", false},
	"__phello__.spam":            {"__phello__.spam", false},
	"__hello_only__":             {"", false},
}

// frozenOnly is the source of __hello_only__, which has no file: Tools/freeze/flag.py.
const frozenOnly = "initialized = True\nprint(\"Hello world!\")\n"

func osPath() string {
	if runtime.GOOS == "windows" {
		return "ntpath"
	}
	return "posixpath"
}

// Frozen reports whether CPython freezes module name: orig is the module whose source it is
// ("<p" for package p's __init__, "" for code that has no file), pkg whether it is a package.
func Frozen(name string) (orig string, pkg, ok bool) {
	e, ok := frozen[name]
	return e.orig, e.pkg, ok
}

// FrozenNames are the frozen modules' names.
func FrozenNames() []string {
	names := make([]string, 0, len(frozen))
	for n := range frozen {
		names = append(names, n)
	}
	return names
}

// FrozenSource is the source frozen module name runs.
func FrozenSource(name string) (string, bool) {
	e, ok := frozen[name]
	switch {
	case !ok:
		return "", false
	case e.orig == "":
		return frozenOnly, true
	case strings.HasPrefix(e.orig, "<"):
		return Source(e.orig[1:] + ".__init__")
	case e.pkg && e.orig == name:
		return Source(name + ".__init__")
	}
	return Source(e.orig)
}
