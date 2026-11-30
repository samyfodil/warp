package main

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/samyfodil/warp/archive"
)

// archiveProject is a small node project: an ES module entry under "type": "module" importing an ES
// module, a CommonJS package from node_modules (which requires a file of its own), a JSON module and
// a text resource it reads through fs; archiveProjectWant is what node v26.8.1 printed for it.
var archiveProject = map[string]string{
	"package.json": `{"name": "app", "type": "module"}`,
	"src/main.js": `import pad from 'pad';
import { twice, total } from './util.js';
import data from './data.json' with { type: 'json' };
import { readFileSync } from 'node:fs';
const tpl = readFileSync(new URL('./tpl.txt', import.meta.url), 'utf8');
console.log(pad('x'), twice(21), data.name, tpl.trim());
let t = 0;
for (let k = 0; k < 2000; k++) t = (t + total(50) + pad.mix(k)) % 1000003;
console.log(t);
`,
	"src/util.js":                   "export const twice = (n) => n * 2;\nexport function total(n) { let s = 0; for (let i = 0; i < n; i++) s += i * 3; return s; }\n",
	"src/data.json":                 `{"name": "warp"}`,
	"src/tpl.txt":                   "hello from a resource\n",
	"node_modules/pad/package.json": `{"name": "pad", "main": "index.js"}`,
	"node_modules/pad/index.js":     "const u = require('./lib/u.js');\nmodule.exports = function (s) { return u.pre + s; };\nmodule.exports.mix = u.mix;\n",
	"node_modules/pad/lib/u.js":     "exports.pre = '>';\nexports.mix = function (k) { let m = 0; for (let j = 0; j < 20; j++) m = (m * 31 + k + j) % 9973; return m; };\n",
}

const archiveProjectWant = ">x 42 warp hello from a resource\n347353\n"

func writeTree(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// TestBuildRunsArchive: warp build packs a project into one archive that runs, with the project
// gone, as node runs the project.
func TestBuildRunsArchive(t *testing.T) {
	if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
		t.Skip("no native backend")
	}
	dir := t.TempDir()
	proj := filepath.Join(dir, "app")
	writeTree(t, proj, archiveProject)
	out := filepath.Join(dir, "app.warp")
	if _, code := warp(t, "build", "-include", "src/*.txt", "-o", out, filepath.Join(proj, "src/main.js")); code != 0 {
		t.Fatalf("warp build exited %d", code)
	}
	if err := os.RemoveAll(proj); err != nil {
		t.Fatal(err)
	}
	got, code := warp(t, out)
	if code != 0 || got != archiveProjectWant {
		t.Fatalf("warp app.warp: exit %d, printed %q, want %q", code, got, archiveProjectWant)
	}
}

// TestSealedArchive: a sealed archive's module request that leaves it fails, and -sealed=false lets
// it load from the host.
func TestSealedArchive(t *testing.T) {
	dir := t.TempDir()
	proj := filepath.Join(dir, "app")
	writeTree(t, proj, map[string]string{
		"package.json": `{"name": "app"}`,
		"main.js":      "const p = process.argv[2];\nconsole.log(require(p).v);\n",
	})
	writeTree(t, dir, map[string]string{"outside.js": "exports.v = 'outside';\n"})
	outside := filepath.Join(dir, "outside.js")
	for _, sealed := range []string{"true", "false"} {
		out := filepath.Join(dir, "app-"+sealed+".warp")
		if _, code := warp(t, "build", "-sealed="+sealed, "-o", out, filepath.Join(proj, "main.js")); code != 0 {
			t.Fatalf("warp build exited %d", code)
		}
		got, code := warp(t, out, outside)
		switch {
		case sealed == "true" && code == 0:
			t.Errorf("a sealed archive loaded %s: %q", outside, got)
		case sealed == "false" && (code != 0 || got != "outside\n"):
			t.Errorf("an unsealed archive: exit %d, %q", code, got)
		}
	}
}

// TestBuildFromPackageJSON: `warp build <dir>` runs the project's build script with its package
// manager (the lockfile's, else npm: here stand-ins that record how they were run and write dist/),
// then packs what the start script runs; -skip-build runs no script.
//
// Ablate: drop the runScript call and dist/server.js does not exist.
func TestBuildFromPackageJSON(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the stand-in package managers are shell scripts")
	}
	for _, c := range []struct{ lock, pm string }{{"", "npm"}, {"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}} {
		proj, bin := t.TempDir(), t.TempDir()
		files := map[string]string{
			"package.json":  `{"name": "app", "scripts": {"build": "tsc", "start": "NODE_ENV=production node --enable-source-maps dist/server.js --port 3"}}`,
			"src/server.ts": "console.log('built')\n",
		}
		if c.lock != "" {
			files[c.lock] = ""
		}
		writeTree(t, proj, files)
		stub := "#!/bin/sh\necho \"$0 $*\" > ran.txt\nmkdir -p dist && printf \"console.log('built');\\n\" > dist/server.js\n"
		for _, pm := range []string{"npm", "pnpm", "yarn"} {
			if err := os.WriteFile(filepath.Join(bin, pm), []byte(stub), 0o755); err != nil {
				t.Fatal(err)
			}
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if _, code := warp(t, "build", proj); code != 0 {
			t.Fatalf("%s: warp build exited %d", c.pm, code)
		}
		ran, err := os.ReadFile(filepath.Join(proj, "ran.txt"))
		if err != nil || string(ran) != filepath.Join(bin, c.pm)+" run build\n" {
			t.Fatalf("%s: the build ran as %q (%v)", c.pm, ran, err)
		}
		out := filepath.Join(proj, "app.warp")
		if got, code := warp(t, out); code != 0 || got != "built\n" {
			t.Fatalf("%s: warp server.warp: exit %d, printed %q", c.pm, code, got)
		}
		os.Remove(filepath.Join(proj, "ran.txt"))
		if _, code := warp(t, "build", "-skip-build", proj); code != 0 {
			t.Fatalf("%s: warp build -skip-build exited %d", c.pm, code)
		}
		if _, err := os.Stat(filepath.Join(proj, "ran.txt")); err == nil {
			t.Fatalf("%s: -skip-build ran the build script", c.pm)
		}
	}
}

// TestNodeScriptFile: the entry a start script runs is the first word after node and its options.
func TestNodeScriptFile(t *testing.T) {
	for script, want := range map[string]string{
		"node server.js":                  "server.js",
		"node .next/standalone/server.js": ".next/standalone/server.js",
		"NODE_ENV=production PORT=3 node -r dotenv/config dist/main.js --x": "dist/main.js",
		"/usr/bin/node --enable-source-maps --env-file .env app.mjs":        "app.mjs",
		"next start":             "",
		"node -e 'run()'":        "",
		"node && node server.js": "",
	} {
		got, err := nodeScriptFile(script)
		if got != want || (want == "") != (err != nil) {
			t.Errorf("%q: %q, %v; want %q", script, got, err, want)
		}
	}
}

// TestBuildPacksTheDist: what the start script runs is packed whole. Its directory is: the entry and
// every module it reaches are units, every other file is packed as it is (a browser script and a
// public asset byte for byte, never compiled; a module only a computed require loads, which the
// archive compiles when it runs). So is every package a unit belongs to, its data files included,
// and a native addon of one is left out; an unused package, a development dependency and the sources
// outside the distribution are not packed. The archive runs with the project gone, and a packed file
// reads by position as on disk (a deflated entry too: node's fs.read and a ranged stream do).
//
// Ablate: drop the package walk in packTree and node_modules/pkg/data.txt is missing.
func TestBuildPacksTheDist(t *testing.T) {
	proj := t.TempDir()
	browser := "window.addEventListener('load', () => { document.body.textContent = 'hi'; });\n"
	writeTree(t, proj, map[string]string{
		"package.json":                  `{"name": "app", "scripts": {"start": "node dist/server.js"}, "devDependencies": {"devtool": "1"}}`,
		"src/server.ts":                 "source, not part of the distribution\n",
		"dist/server.js":                "const fs = require('fs'), path = require('path');\nconst lib = require('./lib.js');\nconst dyn = require('./dyn/' + ['x'][0] + '.js');\nconst page = fs.readFileSync(path.join(__dirname, 'static/app.js'), 'utf8');\nconst logo = fs.readFileSync(path.join(__dirname, 'public/logo.txt'), 'utf8');\nconst fd = fs.openSync(path.join(__dirname, 'static/app.js'), 'r'), b = Buffer.alloc(16);\nfs.readSync(fd, b, 0, 16, 7);\nconsole.log(lib.v, dyn.v, page.length, logo.trim(), require('pkg').v, b.toString());\n",
		"dist/lib.js":                   "exports.v = 'lib';\n",
		"dist/dyn/x.js":                 "exports.v = 'dyn';\n",
		"dist/static/app.js":            browser,
		"dist/public/logo.txt":          "logo\n",
		"node_modules/pkg/package.json": `{"name": "pkg", "main": "index.js"}`,
		"node_modules/pkg/index.js":     "exports.v = require('fs').readFileSync(require('path').join(__dirname, 'data.txt'), 'utf8').trim();\n",
		"node_modules/pkg/data.txt":     "pkg\n",
		"node_modules/pkg/build/x.node": "\x7fELF",
		"node_modules/unused/index.js":  "exports.v = 'unused';\n",
		"node_modules/devtool/index.js": "exports.v = 'dev';\n",
	})
	if _, code := warp(t, "build", proj); code != 0 {
		t.Fatalf("warp build exited %d", code)
	}
	out := filepath.Join(t.TempDir(), "app.warp")
	if err := os.Rename(filepath.Join(proj, "app.warp"), out); err != nil {
		t.Fatal(err)
	}
	a, err := archive.Open(out, archive.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var units []string
	for u := range a.Manifest().Units {
		units = append(units, u)
	}
	slices.Sort(units)
	if want := []string{"dist/lib.js", "dist/server.js", "node_modules/pkg/index.js"}; !slices.Equal(units, want) {
		t.Errorf("units %v, want %v", units, want)
	}
	for name, want := range map[string]string{"dist/static/app.js": browser, "dist/public/logo.txt": "logo\n", "dist/dyn/x.js": "exports.v = 'dyn';\n", "node_modules/pkg/data.txt": "pkg\n"} {
		if got, err := fs.ReadFile(a.FS(), name); err != nil || string(got) != want {
			t.Errorf("%s: %q, %v; want it as it is", name, got, err)
		}
	}
	for _, name := range []string{"node_modules/pkg/build/x.node", "node_modules/unused/index.js", "node_modules/devtool/index.js", "src/server.ts"} {
		if _, err := fs.Stat(a.FS(), name); err == nil {
			t.Errorf("%s was packed", name)
		}
	}
	a.Close()
	if err := os.RemoveAll(proj); err != nil {
		t.Fatal(err)
	}
	want := fmt.Sprintf("lib dyn %d logo pkg %s\n", len(browser), browser[7:23])
	if got, code := warp(t, out); code != 0 || got != want {
		t.Fatalf("warp app.warp: exit %d, printed %q, want %q", code, got, want)
	}
}

// TestPackageDir: the node_modules package an archive name is in.
func TestPackageDir(t *testing.T) {
	for r, want := range map[string]string{
		"node_modules/a/index.js":                      "node_modules/a",
		"node_modules/@s/b/lib/x.js":                   "node_modules/@s/b",
		"node_modules/a/node_modules/c/i.js":           "node_modules/a/node_modules/c",
		".next/standalone/node_modules/next/dist/x.js": ".next/standalone/node_modules/next",
		"dist/server.js":                               "",
		"node_modules/x.js":                            "",
		"node_modules/@s/x.js":                         "",
	} {
		if got := packageDir(r); got != want {
			t.Errorf("%s: %q, want %q", r, got, want)
		}
	}
}

// TestBuildLeavesOutWhatResolvesPastTheDist: a request the distribution cannot answer, which the
// resolver's walk up finds in the source tree's node_modules around it, is not packed: deployed
// alone the distribution does not have it, and neither does the archive, so the request fails if
// it runs. The build reports it and still writes the archive.
//
// Ablate: drop the outside-the-distribution test in run and the build fails ("outside the project
// root").
func TestBuildLeavesOutWhatResolvesPastTheDist(t *testing.T) {
	proj := t.TempDir()
	writeTree(t, proj, map[string]string{
		"package.json":                  `{"name": "src", "scripts": {"start": "node out/server.js"}}`,
		"node_modules/devonly/index.js": "exports.v = 'dev';\n",
		"out/package.json":              `{"name": "dist"}`,
		"out/server.js":                 "let v = 'prod';\nif (process.env.WARP_TEST_DEV) v = require('devonly').v;\nconsole.log(v);\n",
	})
	if _, code := warp(t, "build", proj); code != 0 {
		t.Fatalf("warp build exited %d", code)
	}
	out := filepath.Join(proj, "src.warp")
	a, err := archive.Open(out, archive.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := a.Manifest().Units["../node_modules/devonly/index.js"]; ok || len(a.Manifest().Units) != 1 {
		t.Errorf("units %v, want server.js alone", a.Manifest().Units)
	}
	a.Close()
	if got, code := warp(t, out); code != 0 || got != "prod\n" {
		t.Fatalf("warp src.warp: exit %d, printed %q", code, got)
	}
}

// TestArchiveName: a package's archive is named as npm pack names its tarball.
func TestArchiveName(t *testing.T) {
	for name, want := range map[string]string{"app": "app.warp", "@acme/web": "acme-web.warp"} {
		if got := archiveName(name); got != want {
			t.Errorf("%s: %s, want %s", name, got, want)
		}
	}
}
