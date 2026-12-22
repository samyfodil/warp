package js

import "github.com/samyfodil/warp/internal/unitcache"

// WithCompileCache keeps the units CompileFunction and named scripts compile in dir, and reads
// them back instead of compiling the same source again, in this process or a later one (V8's code
// cache, which node's compile cache keeps on disk). An empty dir is unitcache.DefaultDir: warp/units
// in the user's cache directory. Each build of the program has its own subdirectory, keyed by the
// executable and the bytecode it writes; a unit that does not match its source or this build is
// compiled again.
func WithCompileCache(dir string) Option {
	return func(c *config) {
		c.compileCache = true
		c.compileCacheDir = dir
	}
}

// CompileCacheRoot is the subdirectory of this build's units in the directory WithCompileCache
// named, made if it is missing, where the embedder may keep what it compiles for this build too
// (removed with the units once another build has replaced it); "" without a compile cache, or when
// it cannot be made.
func (r *Runtime) CompileCacheRoot() string {
	if r.unitCache == nil || r.unitCache.MkdirRoot() != nil {
		return ""
	}
	return r.unitCache.Root()
}

// A CompileCache is a store of compiled units over a directory that a compile names in its
// ScriptOrigin, as V8's embedder hands a compile its CachedData (node's compile cache keeps the
// user's modules there, not its own).
type CompileCache struct{ d *unitcache.Dir }

// OpenCompileCache is the compile cache over dir, laid out as WithCompileCache's: it makes the
// subdirectory of this build's units if it is missing. FlushCompileCache writes its units too.
func (r *Runtime) OpenCompileCache(dir string) (*CompileCache, error) {
	d := unitcache.Open(r.Host(), dir)
	if err := d.MkdirRoot(); err != nil {
		return nil, err
	}
	r.compileCaches = append(r.compileCaches, d)
	return &CompileCache{d}, nil
}

// Dir is the subdirectory of this build's units.
func (c *CompileCache) Dir() string { return c.d.Root() }

// FlushCompileCache waits for the units the compile cache has queued to be written.
func (r *Runtime) FlushCompileCache() {
	for _, d := range r.compileCaches {
		d.Flush()
	}
}
