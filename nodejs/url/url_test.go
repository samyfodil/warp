package url_test

import (
	_ "embed"
	"errors"
	_ "github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/url"
	"runtime"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/require"
)

func TestURL(t *testing.T) {
	vm := newVM(t)
	enableURL(t, vm)

	if c, err := vm.Get("URL"); err != nil || c.IsUndefined() {
		t.Fatal("URL not found", err)
	}

	script := `const url = new URL("https://user:pass@sub.example.com:8080/p/a/t/h?query=string#hash");`

	if _, err := vm.RunString(script); err != nil {
		t.Fatal("Failed to process url script.", err)
	}
}

func TestGetters(t *testing.T) {
	vm := newVM(t)
	enableURL(t, vm)

	if c, err := vm.Get("URL"); err != nil || c.IsUndefined() {
		t.Fatal("URL not found", err)
	}

	script := `
		new URL("https://user:pass@sub.example.com:8080/p/a/t/h?query=string#hashed");
	`

	v, err := vm.RunString(script)
	if err != nil {
		t.Fatal("Failed to process url script.", err)
	}

	url := v

	tests := []struct {
		prop     string
		expected string
	}{
		{
			prop:     "hash",
			expected: "#hashed",
		},
		{
			prop:     "host",
			expected: "sub.example.com:8080",
		},
		{
			prop:     "hostname",
			expected: "sub.example.com",
		},
		{
			prop:     "href",
			expected: "https://user:pass@sub.example.com:8080/p/a/t/h?query=string#hashed",
		},
		{
			prop:     "origin",
			expected: "https://sub.example.com:8080",
		},
		{
			prop:     "password",
			expected: "pass",
		},
		{
			prop:     "username",
			expected: "user",
		},
		{
			prop:     "port",
			expected: "8080",
		},
		{
			prop:     "protocol",
			expected: "https:",
		},
		{
			prop:     "search",
			expected: "?query=string",
		},
	}

	for _, test := range tests {
		prop, err := url.Get(test.prop)
		if err != nil {
			t.Fatal(err)
		}
		v := prop.String()
		if v != test.expected {
			t.Fatal("failed to match " + test.prop + " property. got: " + v + ", expected: " + test.expected)
		}
	}
}

//go:embed testdata/url_test.js
var urlTest string

func TestJs(t *testing.T) {
	vm := newVM(t)
	enableURL(t, vm)

	if c, err := vm.Get("URL"); err != nil || c.IsUndefined() {
		t.Fatal("URL not found", err)
	}

	// Script will throw an error on failed validation

	_, err := vm.RunScript("testdata/url_test.js", urlTest)
	if err != nil {
		if ex := (*js.Exception)(nil); errors.As(err, &ex) {
			t.Fatal(ex.Error())
		}
		t.Fatal("Failed to process url script.", err)
	}
}

func enableURL(t *testing.T, vm *js.Runtime) {
	t.Helper()
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	if err := url.Enable(vm); err != nil {
		t.Fatal(err)
	}
}

func newVM(t *testing.T) *js.Runtime {
	t.Helper()
	vm, err := js.New(js.WithHost(hostos.Real()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	return vm
}

// URL objects keep their Go state in engine host data, which the engine drops when the object is
// collected. Under a small heap that collects many times, the dropped ones must not take a live
// object's state with them. (Each round is its own script: a Value a host function receives stays
// pinned until Go collects it, and the pins Go dropped are released when the next script starts.)
func TestURLStateSurvivesCollection(t *testing.T) {
	vm, err := js.New(js.WithHost(hostos.Real()), js.WithMemoryLimit(16<<20), js.WithStackLimit(1<<20))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	enableURL(t, vm)
	if _, err := vm.RunString(`var kept = new URL("https://example.com/a?x=1"); var keptParams = kept.searchParams; var n = 0`); err != nil {
		t.Fatal(err)
	}
	for round := 0; round < 20; round++ {
		if _, err := vm.RunString(`for (let i = 0; i < 1000; i++) {
			const u = new URL("https://h" + i + ".example/p?q=" + i);
			n += u.searchParams.get("q") === String(i) ? 1 : 0;
		}`); err != nil {
			t.Fatal(err)
		}
		runtime.GC()
	}
	v, err := vm.RunString(`keptParams.append("y", "2"); [n, kept.search, keptParams.get("x"), kept.searchParams === keptParams, new URL("/b", kept).href].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if want := "20000 ?x=1&y=2 1 true https://example.com/b"; v.String() != want {
		t.Fatalf("got %q, want %q", v.String(), want)
	}
}

// fileURLToPath / pathToFileURL (absent from goja_nodejs), and href after a searchParams edit.
func TestURLExtras(t *testing.T) {
	vm := newVM(t)
	enableURL(t, vm)
	v, err := vm.RunString(`
	const url = require("node:url");
	function codeOf(f) { try { f(); return "none"; } catch (e) { return e.code; } }
	const k = new URL("https://example.com/a?x=1");
	k.searchParams.append("y", "2");
	[
		k.href,
		url.fileURLToPath("file:///tmp/a%20b/c.txt"),
		url.fileURLToPath(new URL("file:///x/y")),
		url.pathToFileURL("/tmp/a b#c").href,
		url.pathToFileURL("/tmp/dir/").href,
		url.pathToFileURL("/tmp") instanceof URL,
		codeOf(() => url.fileURLToPath("https://example.com/x")),
		codeOf(() => url.fileURLToPath("file:///a%2Fb")),
		codeOf(() => url.fileURLToPath(42)),
		URL.canParse("https://a/b"), URL.canParse("nope"), URL.parse("/c", "https://a/b").href, URL.parse("nope"),
	].join(" | ")`)
	if err != nil {
		t.Fatal(err)
	}
	want := "https://example.com/a?x=1&y=2 | /tmp/a b/c.txt | /x/y | file:///tmp/a%20b%23c | file:///tmp/dir/ | true | " +
		"ERR_INVALID_URL_SCHEME | ERR_INVALID_FILE_URL_PATH | ERR_INVALID_ARG_TYPE | true | false | https://a/c | "
	if runtime.GOOS == "windows" {
		t.Skip("POSIX paths")
	}
	if v.String() != want {
		t.Fatalf("got  %q\nwant %q", v.String(), want)
	}
}
