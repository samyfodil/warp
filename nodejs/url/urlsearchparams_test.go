package url_test

import (
	_ "embed"
	"errors"
	_ "github.com/samyfodil/warp/nodejs/process"
	"github.com/samyfodil/warp/nodejs/url"
	"testing"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/console"
	"github.com/samyfodil/warp/nodejs/require"
)

func createVM(t *testing.T) *js.Runtime {
	t.Helper()
	vm := newVM(t)
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	if err := console.Enable(vm); err != nil {
		t.Fatal(err)
	}
	if err := url.Enable(vm); err != nil {
		t.Fatal(err)
	}
	return vm
}

func TestURLSearchParams(t *testing.T) {
	vm := createVM(t)

	if c, err := vm.Get("URLSearchParams"); err != nil || c.IsUndefined() {
		t.Fatal("URLSearchParams not found", err)
	}

	script := `const params = new URLSearchParams();`

	if _, err := vm.RunString(script); err != nil {
		t.Fatal("Failed to process url script.", err)
	}
}

//go:embed testdata/url_search_params.js
var url_search_params string

func TestURLSearchParameters(t *testing.T) {
	vm := createVM(t)

	if c, err := vm.Get("URLSearchParams"); err != nil || c.IsUndefined() {
		t.Fatal("URLSearchParams not found", err)
	}

	// Script will throw an error on failed validation

	_, err := vm.RunScript("testdata/url_search_params.js", url_search_params)
	if err != nil {
		if ex := (*js.Exception)(nil); errors.As(err, &ex) {
			t.Fatal(ex.Error())
		}
		t.Fatal("Failed to process url script.", err)
	}
}
