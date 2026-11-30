package node_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// runCase writes the program src (and dep.js) to a new directory and runs it, returning what it
// printed.
func runCase(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	for name, s := range map[string]string{"main.js": src, "dep.js": "module.exports = 6 * 7;\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return strings.TrimSpace(nodetest.Run(t, filepath.Join(dir, "main.js"), nil))
}

// TestCompileCache: module.enableCompileCache's statuses, messages and directories as node gives
// them; the user's modules compiled after it are kept in the tag directory, written by
// flushCompileCache, and node's own modules are not; the argument errors.
func TestCompileCache(t *testing.T) {
	t.Setenv("NODE_DISABLE_COMPILE_CACHE", "")
	os.Unsetenv("NODE_DISABLE_COMPILE_CACHE")
	t.Setenv("NODE_COMPILE_CACHE", "")
	got := runCase(t, `
const m = require('module'), fs = require('fs'), path = require('path');
const S = m.constants.compileCacheStatus;
try { m.enableCompileCache(1); } catch (e) { print(e.code, e.message); }
print(m.getCompileCacheDir());
const r = m.enableCompileCache(path.join(__dirname, 'cc'));
print(r.status === S.ENABLED, r.directory === path.join(__dirname, 'cc'), 'message' in r);
const tag = m.getCompileCacheDir();
print(path.dirname(tag) === r.directory, fs.statSync(tag).isDirectory());
const again = m.enableCompileCache('elsewhere');
print(again.status === S.ALREADY_ENABLED, again.directory === tag, 'message' in again);
print(require('./dep.js'));
require('readline');
m.flushCompileCache();
print(fs.readdirSync(tag).filter(f => f.endsWith('.unit')).length);
try { m.flushCompileCache(1); } catch (e) { print(e.code, e.message); }
m.flushCompileCache(true);
`)
	want := `ERR_INVALID_ARG_TYPE cacheDir should be a string
undefined
true true false
true true
true true false
42
1
ERR_INVALID_ARG_TYPE keepDeserializedCache should be a boolean`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}

	got = runCase(t, `
const m = require('module'), fs = require('fs'), path = require('path');
fs.writeFileSync(path.join(__dirname, 'blocker'), '');
const r = m.enableCompileCache(path.join(__dirname, 'blocker', 'cc'));
print(r.status === m.constants.compileCacheStatus.FAILED, r.message.startsWith('Cannot create cache directory: '), 'directory' in r, m.getCompileCacheDir());
`)
	if got != "true true false undefined" {
		t.Errorf("FAILED: %s", got)
	}

	t.Setenv("NODE_COMPILE_CACHE", filepath.Join(t.TempDir(), "envcc"))
	got = runCase(t, `
const m = require('module'), path = require('path');
print(path.basename(path.dirname(m.getCompileCacheDir())));
print(m.enableCompileCache().status === m.constants.compileCacheStatus.ALREADY_ENABLED);
`)
	if got != "envcc\ntrue" {
		t.Errorf("NODE_COMPILE_CACHE: %s", got)
	}

	t.Setenv("NODE_DISABLE_COMPILE_CACHE", "1")
	got = runCase(t, `
const m = require('module');
const r = m.enableCompileCache();
print(r.status === m.constants.compileCacheStatus.DISABLED, r.message, 'directory' in r, m.getCompileCacheDir());
`)
	if got != "true Disabled by NODE_DISABLE_COMPILE_CACHE false undefined" {
		t.Errorf("DISABLED: %s", got)
	}
}
