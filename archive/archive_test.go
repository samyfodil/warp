package archive

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func sample(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	w := NewWriter(&buf, "src/main.js", true)
	must := func(err error) {
		if err != nil {
			t.Fatal(err)
		}
	}
	must(w.AddUnit("src/main.js", UnitInfo{Lang: "js", Kind: "module"}, []byte("main unit")))
	must(w.AddUnit("node_modules/pad/index.js", UnitInfo{Lang: "js", Kind: "script"}, []byte("pad unit")))
	must(w.AddUnit("lib/report.py", UnitInfo{Lang: "py"}, []byte("report unit")))
	must(w.AddResource("node_modules/pad/package.json", []byte(`{"main":"index.js"}`)))
	must(w.AddResource("lib/templates/page.html", []byte("<p>hi</p>")))
	must(w.Close())
	return buf.Bytes()
}

func open(t *testing.T, b []byte) (*Archive, error) {
	t.Helper()
	return OpenReader(bytes.NewReader(b), int64(len(b)), Options{})
}

func TestRoundTrip(t *testing.T) {
	b := sample(t)
	if again := sample(t); !bytes.Equal(b, again) {
		t.Error("two builds of the same tree differ")
	}
	a, err := open(t, b)
	if err != nil {
		t.Fatal(err)
	}
	m := a.Manifest()
	if m.Entry != "src/main.js" || !m.Sealed || len(m.Units) != 3 || m.Units["lib/report.py"].Lang != "py" {
		t.Errorf("manifest %+v", m)
	}
	data, info, err := a.Unit("node_modules/pad/index.js")
	if err != nil || string(data) != "pad unit" || info.Kind != "script" {
		t.Errorf("unit: %q %+v %v", data, info, err)
	}
	if _, _, err := a.Unit("nope.js"); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("a missing unit: %v", err)
	}
	if err := fstest.TestFS(a.FS(), "src/main.js", "node_modules/pad/index.js", "node_modules/pad/package.json",
		"lib/report.py", "lib/templates/page.html"); err != nil {
		t.Error(err)
	}
	for _, hidden := range []string{"src/main.js.wjs", "warp.json"} {
		if _, err := fs.Stat(a.FS(), hidden); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s shows in the tree: %v", hidden, err)
		}
	}
	page, err := fs.ReadFile(a.FS(), "lib/templates/page.html")
	if err != nil || string(page) != "<p>hi</p>" {
		t.Errorf("resource: %q %v", page, err)
	}
}

// rewrite returns sample's archive with its entries passed through edit, which may change, add or
// drop them; the manifest is re-encoded after manifest edits it.
func rewrite(t *testing.T, edit func(name string, h *zip.FileHeader, data []byte) (keep bool, out []byte), manifest func(*Manifest), extra ...func(*zip.Writer)) []byte {
	t.Helper()
	src := sample(t)
	zr, err := zip.NewReader(bytes.NewReader(src), int64(len(src)))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, f := range zr.File {
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		h := f.FileHeader
		if f.Name == ManifestName && manifest != nil {
			var m Manifest
			json.Unmarshal(data, &m)
			manifest(&m)
			data, _ = json.Marshal(m)
		}
		keep := true
		if edit != nil {
			keep, data = edit(f.Name, &h, data)
		}
		if !keep {
			continue
		}
		h.CompressedSize64, h.UncompressedSize64, h.CRC32 = 0, 0, 0
		fw, err := zw.CreateHeader(&h)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write(data)
	}
	for _, x := range extra {
		x(zw)
	}
	zw.Close()
	return buf.Bytes()
}

func addFile(name string, data []byte, method uint16) func(*zip.Writer) {
	return func(zw *zip.Writer) {
		fw, _ := zw.CreateHeader(&zip.FileHeader{Name: name, Method: method})
		fw.Write(data)
	}
}

func roomy(m *Manifest) { m.Limits = Limits{Files: 100, Bytes: 1 << 20} }

func TestOpenRefuses(t *testing.T) {
	for _, c := range []struct {
		name string
		data []byte
		want error
	}{
		{"not a zip", []byte("hello"), ErrFormat},
		{"no manifest", rewrite(t, func(n string, _ *zip.FileHeader, d []byte) (bool, []byte) { return n != ManifestName, d }, nil), ErrFormat},
		{"parent component", rewrite(t, nil, roomy, addFile("../x", []byte("x"), zip.Deflate)), ErrName},
		{"absolute name", rewrite(t, nil, roomy, addFile("/etc/x", []byte("x"), zip.Deflate)), ErrName},
		{"backslash", rewrite(t, nil, roomy, addFile(`a\b`, []byte("x"), zip.Deflate)), ErrName},
		{"dot component", rewrite(t, nil, roomy, addFile("a/./b", []byte("x"), zip.Deflate)), ErrName},
		{"directory entry", rewrite(t, nil, roomy, addFile("dir/", nil, zip.Store)), ErrName},
		{"duplicate", rewrite(t, nil, roomy, addFile("lib/templates/page.html", []byte("y"), zip.Deflate)), ErrName},
		{"compressed unit", rewrite(t, func(n string, h *zip.FileHeader, d []byte) (bool, []byte) {
			if n == "src/main.js.wjs" {
				h.Method = zip.Deflate
			}
			return true, d
		}, nil), ErrFormat},
		{"stale fingerprint", rewrite(t, nil, func(m *Manifest) { m.Fingerprint = "0000000000000000-0000000000000000" }), ErrVersion},
		{"another format", rewrite(t, nil, func(m *Manifest) { m.Warp = 2 }), ErrVersion},
		{"over the manifest's limits", rewrite(t, nil, func(m *Manifest) { m.Limits.Bytes = 10 }), ErrLimit},
		{"unit missing", rewrite(t, func(n string, _ *zip.FileHeader, d []byte) (bool, []byte) { return n != "lib/report.py.wpy", d }, nil), ErrFormat},
		{"unit not in the manifest", rewrite(t, nil, roomy, addFile("extra.js.wjs", []byte("x"), zip.Store)), ErrFormat},
		{"entry not a unit", rewrite(t, nil, func(m *Manifest) { m.Entry = "lib/templates/page.html" }), ErrFormat},
	} {
		_, err := open(t, c.data)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	b := sample(t)
	if _, err := OpenReader(bytes.NewReader(b), int64(len(b)), Options{MaxFiles: 3}); !errors.Is(err, ErrLimit) {
		t.Errorf("over Options.MaxFiles: %v", err)
	}
	if _, err := OpenReader(bytes.NewReader(b), int64(len(b)), Options{MaxBytes: 16}); !errors.Is(err, ErrLimit) {
		t.Errorf("over Options.MaxBytes: %v", err)
	}
}

// A resource that inflates past the size its directory entry claims is refused while it is read.
func TestReadStopsAtDirectorySize(t *testing.T) {
	big := []byte(strings.Repeat("A", 1<<16))
	b := rewrite(t, nil, roomy, addFile("bomb.txt", big, zip.Deflate))
	// Shrink bomb.txt's uncompressed size in the central directory (and its local header) to 10.
	idx := bytes.LastIndex(b, []byte("bomb.txt"))
	cd := idx - 46 // central directory header for the last-added file
	if b[cd] != 'P' || b[cd+1] != 'K' || b[cd+2] != 1 || b[cd+3] != 2 {
		t.Fatal("did not find the central directory header")
	}
	b[cd+24], b[cd+25], b[cd+26], b[cd+27] = 10, 0, 0, 0
	a, err := open(t, b)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fs.ReadFile(a.FS(), "bomb.txt"); err == nil {
		t.Error("read past the directory's size")
	}
}
