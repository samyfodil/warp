package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/samyfodil/warp/archive"
	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	"github.com/samyfodil/warp/nodejs/node"
	"github.com/samyfodil/warp/nodejs/require"
)

// stringList is a flag that may repeat.
type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// globFiles is the files under root that pattern matches, a slash-separated path relative to root
// whose segments are path.Match patterns, and where a ** segment matches any number of directories.
func globFiles(root, pattern string) ([]string, error) {
	pat := strings.Split(path.Clean(pattern), "/")
	for _, seg := range pat {
		if _, err := path.Match(seg, ""); err != nil {
			return nil, fmt.Errorf("-include %q: %w", pattern, err)
		}
	}
	base := root // the walk starts below the pattern's literal directories
	for _, seg := range pat[:len(pat)-1] {
		if strings.ContainsAny(seg, `*?[\`) {
			break
		}
		base = filepath.Join(base, seg)
	}
	var out []string
	err := filepath.WalkDir(base, func(p string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && p == base {
			return nil
		}
		if err != nil || d.IsDir() {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err == nil && globMatch(pat, strings.Split(filepath.ToSlash(rel), "/")) {
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// globMatch reports whether the path segments name match the pattern segments pat.
func globMatch(pat, name []string) bool {
	for len(pat) > 0 {
		if pat[0] == "**" {
			for i := range len(name) + 1 {
				if globMatch(pat[1:], name[i:]) {
					return true
				}
			}
			return false
		}
		if len(name) == 0 {
			return false
		}
		if ok, _ := path.Match(pat[0], name[0]); !ok {
			return false
		}
		pat, name = pat[1:], name[1:]
	}
	return len(name) == 0
}

// buildMain is `warp build [-o app.warp] [-include glob]... [-sealed=false] [-skip-build] [entry | dir]`:
// it compiles the entry and every module it reaches into one archive (docs/61), and returns the exit
// status. Given a directory, or nothing (the current one), it builds the project as its package.json
// says: the build script, with the project's package manager, then the archive of what the start
// script runs.
func buildMain(args []string) int {
	fs := flag.NewFlagSet("warp build", flag.ExitOnError)
	out := fs.String("o", "", "the archive to write (default: <package name>.warp in the project directory, else <entry name>.warp beside the entry's package)")
	sealed := fs.Bool("sealed", true, "a module request that leaves the archive fails, unless false")
	skipBuild := fs.Bool("skip-build", false, "do not run package.json's build script")
	var include stringList
	fs.Var(&include, "include", "also compile the JavaScript this glob matches, relative to the project root; ** matches any number of directories (repeatable)")
	fs.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: warp build [-o app.warp] [-include glob]... [-sealed=false] [-skip-build] [entry | dir]\n\n")
		fs.PrintDefaults()
	}
	fs.Parse(args)
	if fs.NArg() > 1 {
		fs.Usage()
		return exitUsage
	}
	entry := "."
	if fs.NArg() == 1 {
		entry = fs.Arg(0)
	}
	if st, err := os.Stat(entry); err == nil && st.IsDir() {
		dir := entry
		pkg, err := readPackageJSON(dir)
		if err != nil {
			fmt.Fprintln(os.Stderr, "warp build:", err)
			return exitUsage
		}
		if pkg.Scripts["build"] != "" && !*skipBuild {
			if err := runScript(dir, pkg, "build"); err != nil {
				fmt.Fprintln(os.Stderr, "warp build:", err)
				return exitUsage
			}
		}
		if entry, err = startEntry(dir, pkg); err != nil {
			fmt.Fprintln(os.Stderr, "warp build:", err)
			return exitUsage
		}
		if *out == "" && pkg.Name != "" {
			*out = filepath.Join(dir, archiveName(pkg.Name))
		}
	}
	b, err := newBuild(entry)
	if err != nil {
		fmt.Fprintln(os.Stderr, "warp build:", err)
		return exitUsage
	}
	if err := b.run(include); err != nil {
		fmt.Fprintln(os.Stderr, "warp build:", err)
		return exitUsage
	}
	if *out == "" {
		*out = filepath.Join(filepath.Dir(b.root), strings.TrimSuffix(filepath.Base(b.entry), filepath.Ext(b.entry))+".warp")
	}
	if err := b.packTree(filepath.Dir(b.entry), *out); err != nil {
		fmt.Fprintln(os.Stderr, "warp build:", err)
		return exitUsage
	}
	if err := b.write(*out, *sealed); err != nil {
		fmt.Fprintln(os.Stderr, "warp build:", err)
		return exitUsage
	}
	for _, f := range b.dynamic {
		fmt.Fprintf(os.Stderr, "warp build: %s has an import() or require() whose argument is not a literal; what it loads is compiled when it runs, or ahead with -include\n", f)
	}
	for _, u := range b.unresolved {
		fmt.Fprintf(os.Stderr, "warp build: %s; it fails if it runs\n", u)
	}
	if len(b.addons) > 0 {
		fmt.Fprintf(os.Stderr, "warp build: left out %d native addons (.node), which warp cannot load: %s\n", len(b.addons), strings.Join(b.addons, ", "))
	}
	fmt.Fprintf(os.Stderr, "warp build: %s: %d modules, %d resources\n", *out, len(b.units), len(b.resources))
	return 0
}

// packageJSON is what the build reads of a project's package.json.
type packageJSON struct {
	Name           string            `json:"name"`
	Main           string            `json:"main"`
	Scripts        map[string]string `json:"scripts"`
	PackageManager string            `json:"packageManager"` // corepack's "pnpm@9.1.0"
}

func readPackageJSON(dir string) (packageJSON, error) {
	var p packageJSON
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("%s: %w", filepath.Join(dir, "package.json"), err)
	}
	return p, nil
}

// archiveName is the archive file of the package named name, as npm pack names a tarball: a scope's
// @ dropped and its slash a hyphen.
func archiveName(name string) string {
	return strings.ReplaceAll(strings.TrimPrefix(name, "@"), "/", "-") + ".warp"
}

// packageManager is the project's package manager: package.json's packageManager, else the one whose
// lockfile the project has, else npm.
func packageManager(dir string, p packageJSON) string {
	if name, _, _ := strings.Cut(p.PackageManager, "@"); name != "" {
		return name
	}
	for _, l := range []struct{ file, pm string }{{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"}} {
		if _, err := os.Stat(filepath.Join(dir, l.file)); err == nil {
			return l.pm
		}
	}
	return "npm"
}

// runScript runs the project's script name as its package manager does (`npm run build`), on warp's
// own standard streams.
func runScript(dir string, p packageJSON, name string) error {
	pm := packageManager(dir, p)
	cmd := exec.Command(pm, "run", name)
	cmd.Dir = dir
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s run %s: %w", pm, name, err)
	}
	return nil
}

// startEntry is the module the project starts with: the file its start script runs with node, else
// server.js when there is one (npm start's default), else main.
func startEntry(dir string, p packageJSON) (string, error) {
	if s, ok := p.Scripts["start"]; ok {
		f, err := nodeScriptFile(s)
		if err != nil {
			return "", fmt.Errorf("package.json's start script %q: %w", s, err)
		}
		return filepath.Join(dir, filepath.FromSlash(f)), nil
	}
	if _, err := os.Stat(filepath.Join(dir, "server.js")); err == nil {
		return filepath.Join(dir, "server.js"), nil
	}
	if p.Main != "" {
		return filepath.Join(dir, filepath.FromSlash(p.Main)), nil
	}
	return "", fmt.Errorf("%s has no start script, server.js or main: name the entry", filepath.Join(dir, "package.json"))
}

// nodeValueFlags are node's options that take their value as the next word.
var nodeValueFlags = map[string]bool{
	"-r": true, "--require": true, "--import": true, "--loader": true, "--experimental-loader": true,
	"-C": true, "--conditions": true, "--env-file": true, "--input-type": true, "--title": true,
}

// nodeScriptFile is the file a script runs with node: `node [options] file [args]`, after any
// VAR=value assignments.
func nodeScriptFile(script string) (string, error) {
	words := strings.Fields(script)
	for len(words) > 0 && strings.Contains(words[0], "=") && !strings.HasPrefix(words[0], "-") {
		words = words[1:]
	}
	if len(words) == 0 || (words[0] != "node" && !strings.HasSuffix(words[0], "/node")) {
		return "", errors.New("it does not run a file with node")
	}
	for i := 1; i < len(words); i++ {
		w := words[i]
		switch {
		case w == "-e" || w == "--eval" || w == "-p" || w == "--print":
			return "", errors.New("it evaluates a string, not a file")
		case nodeValueFlags[w]:
			i++
		case strings.HasPrefix(w, "-"):
		case strings.ContainsAny(w, "&|;<>"):
			return "", errors.New("it is not one node command")
		default:
			return w, nil
		}
	}
	return "", errors.New("it names no file")
}

// project is one archive being made: the modules the entry reaches, compiled, and the files they read.
type project struct {
	root, entry string
	rt          *js.Runtime
	req         *require.RequireModule
	units       map[string]unit   // by path relative to root
	resources   map[string][]byte // likewise
	dynamic     []string
	unresolved  []string // the requests that resolve to no file, as node resolves them when they run
	addons      []string // the native addons of the distribution, left out

	mu      sync.Mutex
	pending sync.WaitGroup
	slots   chan struct{} // bounds the compiles running at once
	errs    []error
}

type unit struct {
	info archive.UnitInfo
	data []byte
}

// newBuild starts a build of entry. The project root is the nearest directory above entry with a
// package.json, else entry's own.
func newBuild(entry string) (*project, error) {
	abs, err := filepath.Abs(entry)
	if err != nil {
		return nil, err
	}
	// The resolver answers with real paths, as node's does, so the project is read through the
	// entry's real path too (macOS's temporary directories live behind /var -> /private/var).
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return nil, err
	}
	root := filepath.Dir(abs)
	for d := root; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "package.json")); err == nil {
			root = d
			break
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	// The build resolves with the resolver the archive's runtime runs (nodejs/require).
	rt, err := js.New(js.WithHost(hostos.Real()), js.WithInterpreterOnly())
	if err != nil {
		return nil, err
	}
	req, err := require.NewRegistry().Enable(rt)
	if err != nil {
		return nil, err
	}
	return &project{root: root, entry: abs, rt: rt, req: req, units: map[string]unit{}, resources: map[string][]byte{},
		slots: make(chan struct{}, runtime.GOMAXPROCS(0))}, nil
}

// rel is path relative to the project root, refused outside it.
func (b *project) rel(path string) (string, error) {
	r, err := filepath.Rel(b.root, path)
	if err != nil || r == ".." || strings.HasPrefix(r, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%s is outside the project root %s", path, b.root)
	}
	return filepath.ToSlash(r), nil
}

func (b *project) run(include []string) error {
	format, err := b.req.Format(b.entry)
	if err != nil {
		return err
	}
	type item struct{ path, format string }
	queue := []item{{b.entry, format}}
	for _, g := range include {
		matches, err := globFiles(b.root, g)
		if err != nil {
			return err
		}
		for _, m := range matches {
			if st, err := os.Stat(m); err != nil || st.IsDir() {
				continue
			}
			if r, err := b.rel(m); err == nil && r == archive.ManifestName {
				continue // the name is the manifest's
			}
			switch filepath.Ext(m) {
			case ".js", ".mjs", ".cjs":
				f, err := b.req.Format(m)
				if err != nil {
					return err
				}
				queue = append(queue, item{m, f})
			default:
				if err := b.resource(m); err != nil {
					return err
				}
			}
		}
	}
	seen := map[string]bool{}
	for len(queue) > 0 {
		it := queue[0]
		queue = queue[1:]
		if seen[it.path] {
			continue
		}
		seen[it.path] = true
		if err := b.packageFiles(it.path); err != nil {
			return err
		}
		if strings.EqualFold(filepath.Ext(it.path), ".node") {
			return fmt.Errorf("%s is a native addon, which warp cannot run", it.path)
		}
		if it.format == "json" {
			if err := b.resource(it.path); err != nil {
				return err
			}
			continue
		}
		reqs, err := b.compile(it.path, it.format == "module")
		if err != nil {
			b.pending.Wait()
			return err
		}
		for _, q := range reqs {
			p, f, err := b.req.Resolve(q.Spec, it.path, q.Import)
			if err != nil {
				b.unresolved = append(b.unresolved, fmt.Sprintf("%s: %q: %v", it.path, q.Spec, err))
				continue
			}
			if f == "builtin" {
				continue
			}
			if _, err := b.rel(p); err != nil {
				// Found by the resolver's walk up past the distribution (a node_modules of the source
				// tree around it): the distribution deployed alone does not have it.
				b.unresolved = append(b.unresolved, fmt.Sprintf("%s: %q: resolves to %s, outside the distribution", it.path, q.Spec, p))
				continue
			}
			queue = append(queue, item{p, f})
		}
	}
	b.pending.Wait()
	return errors.Join(b.errs...)
}

// compile returns the requests of the module at path and compiles it into a unit meanwhile, on a
// goroutine of its own: the walk needs only the requests, and the compiles, the lowering most of
// all, take every core.
func (b *project) compile(path string, module bool) ([]require.Request, error) {
	r, err := b.rel(path)
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	reqs, dynamic, err := require.Requests(r, string(src), module)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if dynamic > 0 {
		b.dynamic = append(b.dynamic, r)
	}
	b.pending.Add(1)
	b.slots <- struct{}{}
	go func() {
		defer b.pending.Done()
		defer func() { <-b.slots }()
		u, err := compileUnit(r, string(src), module)
		b.mu.Lock()
		defer b.mu.Unlock()
		if err != nil {
			b.errs = append(b.errs, fmt.Errorf("%s: %w", path, err))
			return
		}
		b.units[r] = u
	}()
	return reqs, nil
}

// compileUnit compiles the source of the module named r, and lowers it ahead (Marshal).
func compileUnit(r, src string, module bool) (unit, error) {
	var err error
	info := archive.UnitInfo{Lang: "js", Kind: "script"}
	var p *js.Program
	if module {
		info.Kind = "module"
		p, err = js.CompileModule(r, src)
	} else {
		if info.Exports, info.Reexports, err = require.LexCommonJS(src); err != nil {
			info.Exports, info.Reexports = nil, nil
		}
		p, err = js.CompileFunctionProgram(r, src, require.CJSParams)
	}
	if err != nil {
		return unit{}, err
	}
	data, err := p.Marshal()
	if err != nil {
		return unit{}, err
	}
	return unit{info, data}, nil
}

// resource packs the file at path as it is.
func (b *project) resource(path string) error {
	r, err := b.rel(path)
	if err != nil {
		return err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	b.resources[r] = data
	return nil
}

// packTree packs the distribution the archive is made of, whole: every file of dir (the entry's
// directory) and of each package a unit belongs to, that is not a unit already, as it is: a browser
// bundle, an asset, a manifest, a package's data, a module only a computed require loads (which the
// archive compiles when one does). A node_modules directory is packed a package at a time, and only
// the packages the program reaches, so neither an unused package nor a development dependency is.
// A symlink packs what it names, a directory once; a .git directory, a native addon (warp cannot
// load one) and skip's files (the archive being written) are left out.
func (b *project) packTree(dir string, skip ...string) error {
	left := map[string]bool{}
	for _, s := range skip {
		if a, err := filepath.Abs(s); err == nil {
			left[a] = true
		}
	}
	seen := map[string]bool{}
	var walk func(dir string) error
	walk = func(dir string) error {
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return err
		}
		if seen[real] {
			return nil
		}
		seen[real] = true
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			st, err := os.Stat(path) // through a symlink
			switch {
			case err != nil || left[path]:
				continue
			case st.IsDir():
				if e.Name() == "node_modules" || e.Name() == ".git" {
					continue
				}
				if err := walk(path); err != nil {
					return err
				}
				continue
			case !st.Mode().IsRegular():
				continue
			}
			r, err := b.rel(path)
			if err != nil {
				return err
			}
			if _, ok := b.units[r]; ok || r == archive.ManifestName {
				continue
			}
			if strings.EqualFold(filepath.Ext(path), ".node") {
				b.addons = append(b.addons, r)
				continue
			}
			if _, ok := b.resources[r]; !ok {
				if err := b.resource(path); err != nil {
					return err
				}
			}
		}
		return nil
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	if err := walk(abs); err != nil {
		return err
	}
	pkgs := map[string]bool{}
	for u := range b.units {
		if p := packageDir(u); p != "" {
			pkgs[p] = true
		}
	}
	for _, p := range slices.Sorted(maps.Keys(pkgs)) {
		if err := walk(filepath.Join(b.root, filepath.FromSlash(p))); err != nil {
			return err
		}
	}
	return nil
}

// packageDir is the node_modules package directory the archive name r is in ("node_modules/a",
// "node_modules/@s/b", the innermost when packages nest), or "" for none.
func packageDir(r string) string {
	parts := strings.Split(r, "/")
	k := -1
	for i, p := range parts[:len(parts)-1] {
		if p == "node_modules" {
			k = i
		}
	}
	switch {
	case k < 0 || k+1 >= len(parts)-1:
		return ""
	case strings.HasPrefix(parts[k+1], "@"):
		if k+2 >= len(parts)-1 {
			return ""
		}
		return strings.Join(parts[:k+3], "/")
	}
	return strings.Join(parts[:k+2], "/")
}

// packageFiles packs every package.json from path's directory up to the project root: the
// resolver reads them for "type", "exports", "imports" and "main".
func (b *project) packageFiles(path string) error {
	for d := filepath.Dir(path); ; d = filepath.Dir(d) {
		if _, err := b.rel(d); err != nil {
			return nil
		}
		pj := filepath.Join(d, "package.json")
		if _, err := os.Stat(pj); err == nil {
			r, _ := b.rel(pj)
			if _, done := b.resources[r]; !done {
				if err := b.resource(pj); err != nil {
					return err
				}
			}
		}
		if d == b.root || filepath.Dir(d) == d {
			return nil
		}
	}
}

func (b *project) write(out string, sealed bool) error {
	entry, err := b.rel(b.entry)
	if err != nil {
		return err
	}
	var buf bytes.Buffer
	w := archive.NewWriter(&buf, entry, sealed)
	names := make([]string, 0, len(b.units))
	for n := range b.units {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		if err := w.AddUnit(n, b.units[n].info, b.units[n].data); err != nil {
			return err
		}
	}
	for n, data := range b.resources {
		if _, isUnit := b.units[n]; isUnit {
			continue
		}
		if err := w.AddResource(n, data); err != nil {
			return err
		}
	}
	if err := w.Close(); err != nil {
		return err
	}
	return os.WriteFile(out, buf.Bytes(), 0o644)
}

// runArchive runs the archive at path: its entry, a JavaScript unit, as node runs a main module, with
// the archive mounted read-only at its own real path (node resolves the main module's symbolic links)
// and its units' stored code.
func runArchive(path string, args []string, memMiB int, opts []js.Option) (int, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return exitUsage, err
	}
	if abs, err = filepath.EvalSymlinks(abs); err != nil {
		return exitUsage, err
	}
	a, err := archive.Open(abs, archive.Options{})
	if err != nil {
		return exitUsage, err
	}
	defer a.Close()
	m := a.Manifest()
	if u := m.Units[m.Entry]; u.Lang != "js" {
		return exitUsage, fmt.Errorf("%s: the entry %s is %s; only JavaScript archives run yet", path, m.Entry, u.Lang)
	}
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	files := require.ArchiveCompiled(a, abs)
	host := *hostos.Real()
	host.FS = hostos.Mount(host.FS, abs, files.SourceFS())
	main := filepath.Join(abs, filepath.FromSlash(m.Entry))
	reg := require.NewRegistry(require.WithCompiled(files, m.Sealed))
	opts = append(opts, nodeEngine(memMiB, &host, nil)...)
	opts = append(opts, nodeInvocation(main, exe, args))
	loop, err := eventloop.NewEventLoop(eventloop.WithEngineOptions(opts...), eventloop.WithRegistry(reg))
	if err != nil {
		return exitUsage, err
	}
	raiseFileLimit()
	defer forwardNodeSignals(loop)()
	var rt *js.Runtime
	runErr := loop.Run(func(vm *js.Runtime) {
		rt = vm
		if err := node.Enable(vm); err != nil {
			loop.HandleError(err)
			return
		}
		loop.RunMain(main)
	})
	nodeOutOfMemory(rt, runErr)
	var ee *eventloop.ExitError
	if runErr != nil && !errors.As(runErr, &ee) {
		return exitUsage, fmt.Errorf("%s: %w", path, runErr)
	}
	nodeSignaled(loop)
	return loop.ExitCode(), nil
}
