package fs_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The program's descriptors number the files it opened through the host (docs/57), the lowest free
// number first after the standard streams, and nothing else: a number it did not open reaches no
// descriptor of the embedding process.
func TestDescriptorsAreTheProgramsOwn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A descriptor of the embedding process that the program never opened.
	inherited, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer inherited.Close()
	vm := newVM(t)
	if err := vm.Set("path", path); err != nil {
		t.Fatal(err)
	}
	if err := vm.Set("inherited", int(inherited.Fd())); err != nil {
		t.Fatal(err)
	}
	v, err := vm.RunString(`var fs = require("fs"), Buffer = require("buffer").Buffer;
		var fd = fs.openSync(path, "r"), fd2 = fs.openSync(path, "r");
		var b = Buffer.alloc(5); fs.readSync(fd, b, 0, 5, 0);
		fs.closeSync(fd);
		var closed; try { fs.readSync(fd, Buffer.alloc(1)); closed = "read"; } catch (e) { closed = e.code; }
		var fd3 = fs.openSync(path, "r");
		var stray; try { fs.readSync(inherited, Buffer.alloc(1)); stray = "read"; } catch (e) { stray = e.code; }
		fs.closeSync(fd2); fs.closeSync(fd3); // Windows removes no file that is open
		[fd, fd2, b.toString(), fd3, inherited > fd2 ? stray : "EBADF", closed].join(" ")`)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := v.String(), "3 4 hello 3 EBADF EBADF"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if !strings.HasPrefix(v.String(), "3 ") {
		t.Fatal("descriptors do not start after the standard streams")
	}
}
