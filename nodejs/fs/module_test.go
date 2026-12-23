package fs_test

import (
	iofs "io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/eventloop"
	_ "github.com/samyfodil/warp/nodejs/fs"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
	"github.com/samyfodil/warp/nodejs/require"
)

// check runs a case against node's recording, with TMP a fresh t.TempDir() per tier.
func check(t *testing.T, file string) {
	nodetest.Check(t, file, func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		return vm.Set("TMP", dir)
	})
}

// Every sync operation: reads with encodings and Buffers, a 256-byte binary round trip, appends,
// Stats (bigint, throwIfNoEntry, symlinks), recursive mkdir / readdir / rm, rename, copyFile,
// access, chmod, truncate, utimes, link, mkdtemp, fd I/O (positioned, appending, options form),
// file URLs and Buffers as paths; and Node's error for each missing file, directory-for-file mixup
// and bad argument.
func TestSync(t *testing.T) { check(t, "testdata/sync.js") }

// Every callback operation, run one after another (callback arity, Node's errors as the first
// argument, fd reads and writes in all their argument forms), synchronous throws for bad
// arguments, a callback running after the code that started it, and 40 operations in flight at
// once.
func TestCallback(t *testing.T) { check(t, "testdata/callback.js") }

// fs.promises (also require('fs/promises')): each operation resolving or rejecting with Node's
// error, validation errors rejecting, FileHandle (read / write / readFile / writeFile / stat /
// truncate / sync / close, and "file closed" after close), and 32 operations under Promise.all.
func TestPromises(t *testing.T) { check(t, "testdata/promises.js") }

// Each fs.promises function's argument checks in node's order (not always its callback form's),
// and the callback and sync forms of fchown, lutimes, readv, statfs, fdatasync and lchmod.
func TestPromisesArgs(t *testing.T) { check(t, "testdata/promises_args.js") }

// fs.promises' readFile, writeFile and appendFile of paths, FileHandles and iterables, and every
// FileHandle method on a closed handle.
func TestPromisesReadWrite(t *testing.T) { check(t, "testdata/promises_rw.js") }

// FileHandle's shape: own close, symbol-keyed state, prototype, async resource, close.
func TestFileHandleShape(t *testing.T) { check(t, "testdata/filehandle_shape.js") }

func TestDir(t *testing.T) { check(t, "testdata/dir.js") }

func TestOpenAsBlob(t *testing.T) { check(t, "testdata/openasblob.js") }

func TestWatchFile(t *testing.T) { check(t, "testdata/watchfile.js") }

func TestWatch(t *testing.T) { check(t, "testdata/watch.js") }

// BigIntStats hold what node's BigInt64Array does, exactly: an ino past 2**53 (an NTFS file id
// often is) is not rounded through a double. Stats round it, as node's Float64Array does.
func TestBigIntStatsExact(t *testing.T) {
	h := hostos.Real()
	h.FS = bigInoFS{h.FS}
	vm := newVM(t, js.WithHost(h))
	got := run(t, vm, `const fs = require("fs");
		[fs.statSync(".", { bigint: true }).ino, fs.statSync(".").ino].join(" ")`)
	if want := "1152921504606846977 1152921504606847000"; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
}

type bigInoFS struct{ hostos.Fs }

func (f bigInoFS) Stat(name string) (iofs.FileInfo, error) {
	fi, err := f.Fs.Stat(name)
	if err != nil {
		return nil, err
	}
	return bigIno{fi}, nil
}

type bigIno struct{ iofs.FileInfo }

func (bigIno) Sys() any { return hostos.StatSys{Mode: 0o40755, Nlink: 1, Ino: 1<<60 + 1} }

// A FileHandle the program dropped while open closes its descriptor when collected, with node's
// warnings. gc() is node --expose-gc's, recorded so; here it collects once the task that called it
// ends, as ReduceMemory does nothing while JS runs, and after a Go collection, which releases the
// Values Go dropped that still hold the handle.
func TestFileHandleGC(t *testing.T) { checkGC(t, "testdata/filehandle_gc.js") }

// A Dir the program dropped while open closes its directory when collected, with node's warning.
func TestDirGC(t *testing.T) { checkGC(t, "testdata/dir_gc.js") }

func checkGC(t *testing.T, file string) {
	nodetest.Check(t, file, func(vm *js.Runtime) error {
		gc, err := vm.NewFunction("gc", func(js.FunctionCall) (js.Value, error) {
			eventloop.Get(vm).RunOnLoop(func(vm *js.Runtime) {
				runtime.GC()
				vm.ReduceMemory()
			})
			return js.Value{}, nil
		})
		if err != nil {
			return err
		}
		return vm.Set("gc", gc)
	})
}

// The fs streams (node's lib/internal/fs/streams.js): ranged and chunked reads, encodings, the
// open / ready / close events, errors, appending and positioned writes, cork into writev, pipe and
// pipeline copies, the fd option, the FileHandle streams and readLines, fs.writev.
func TestStreams(t *testing.T) { check(t, "testdata/streams.js") }

// Every path of the fs streams: class shape, option validation, the fs override, a patched open(),
// destroying during I/O, flush, autoClose false, signal, positions and FileHandle streams.
func TestStreamPaths(t *testing.T) { check(t, "testdata/streams_paths.js") }

// The fs streams do node's arithmetic on pos, bytesRead and bytesWritten whatever they hold:
// strings concatenate, a BigInt with a Number throws, objects convert with each operator's hint as
// often as node's expressions convert them, and getters run as often as they read the property.
func TestStreamOperators(t *testing.T) { check(t, "testdata/streams_operators.js") }

// fs's option spreads do not go through Object.assign, which a program may replace.
func TestAssignPatched(t *testing.T) { check(t, "testdata/assign_patched.js") }

// Stats.birthtime is the creation time, which a chmod does not move, through every stat call.
func TestBirthtime(t *testing.T) { check(t, "testdata/birthtime.js") }

// readFile, writeFile and appendFile tell an fd from a path as node's isFd does, path === (path | 0),
// with the |'s conversions and throws.
func TestIsFd(t *testing.T) { check(t, "testdata/isfd.js") }

// Which check of readFile's, writeFile's and appendFile's arguments comes first, form by form;
// an fd's skipped flags and mode; the fsync of options.flush; AbortSignal's validation, the sync
// forms ignoring it, and the callback forms' AbortError at once and after their open.
func TestReadWriteOrder(t *testing.T) { check(t, "testdata/readwrite_order.js") }

func newVM(t *testing.T, opts ...js.Option) *js.Runtime {
	t.Helper()
	vm, err := js.New(append([]js.Option{js.WithHost(hostos.Real())}, opts...)...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(vm.Close)
	if _, err := new(require.Registry).Enable(vm); err != nil {
		t.Fatal(err)
	}
	return vm
}

func run(t *testing.T, vm *js.Runtime, src string) string {
	t.Helper()
	v, err := vm.RunString(src)
	if err != nil {
		t.Fatal(err)
	}
	return v.String()
}

// Without an event loop the callback API still works: the operation runs in place and the
// callback runs from a promise job, after the script that started it. fs.promises settles the
// same way.
func TestCallbackWithoutLoop(t *testing.T) {
	for _, tier := range nodetest.Tiers {
		t.Run(tier.Name, func(t *testing.T) {
			vm := newVM(t, tier.Opts...)
			if err := vm.Set("TMP", t.TempDir()); err != nil {
				t.Fatal(err)
			}
			if n := run(t, vm, `
				const fs = require("fs");
				const path = require("path");
				var log = [];
				fs.writeFile(path.join(TMP, "f"), "data", (err) => {
					log.push("write:" + err);
					fs.readFile(path.join(TMP, "f"), "utf8", (err, s) => log.push("read:" + err + ":" + s));
				});
				fs.promises.stat(TMP).then((s) => log.push("stat:" + s.isDirectory()));
				fs.readFile(path.join(TMP, "missing"), (err) => log.push("missing:" + err.code));
				log.push("sync");
				log.length`); n != "1" {
				t.Fatalf("callbacks ran synchronously: %s entries before the script ended", n)
			}
			got := run(t, vm, `log[0] + "|" + log.slice(1).sort().join(",")`)
			if want := "sync|missing:ENOENT,read:null:data,stat:true,write:null"; got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		})
	}
}

// A recursive mkdir under /proc, which takes no directories, fails with ENOENT, sync and async,
// where node's MKDirpSync and MKDirpAsync try the parent again forever.
//
// Ablate: drop builtin.MKDirp's retried check; the test hangs.
func TestMkdirRecursiveUnderProc(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("/proc is Linux's")
	}
	vm := newVM(t)
	run(t, vm, `
		const fs = require("fs");
		var out = [];
		try { fs.mkdirSync("/proc/nope/deeper", { recursive: true }); out.push("made"); } catch (e) { out.push(e.code + " " + e.message); }
		fs.mkdir("/proc/nope/deeper", { recursive: true }, (e) => out.push(e ? e.code + " " + e.message : "made"));
		fs.promises.mkdir("/proc/nope", { recursive: true }).then(() => out.push("made"), (e) => out.push(e.code + " " + e.message));`)
	got := run(t, vm, `out.join("\n")`)
	want := "ENOENT ENOENT: no such file or directory, mkdir '/proc/nope/deeper'\n" +
		"ENOENT ENOENT: no such file or directory, mkdir '/proc/nope'\n" +
		"ENOENT ENOENT: no such file or directory, mkdir '/proc/nope'"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

func TestCp(t *testing.T) { check(t, "testdata/cp.js") }

// fs's and fs.promises' keys in node's order, each property's attributes and each function's
// shape; the constants' keys; the stream accessors; the exported classes' prototypes.
func TestExportsShape(t *testing.T) { check(t, "testdata/exports_shape.js") }

// The node frames of the errors the sync, callback and promise functions throw or pass on, of a
// callback and of a stream's events.
func TestFrames(t *testing.T) { check(t, "testdata/frames.js") }

// The node frames of what every sync function throws, from its checks, its binding's or one of the
// calls a compound function makes; and of what the callback functions throw at once or pass at
// once to their callback.
func TestFramesSync(t *testing.T) { check(t, "testdata/frames_sync.js") }

// The node frames each callback function's callback runs under, on success and on failure, and the
// frames of the error it gets.
func TestFramesCallback(t *testing.T) { check(t, "testdata/frames_callback.js") }

// The node frames, sync and async, of what fs/promises' functions and FileHandle's methods reject
// with: their checks, their binding's failures, and the steps of readFile and writeFile.
func TestFramesPromises(t *testing.T) { check(t, "testdata/frames_promises.js") }

func TestFramesStreams(t *testing.T) { check(t, "testdata/frames_streams.js") }

func TestFramesDir(t *testing.T) { check(t, "testdata/frames_dir.js") }

func TestFramesCp(t *testing.T) { check(t, "testdata/frames_cp.js") }

func TestFramesGlob(t *testing.T) { check(t, "testdata/frames_glob.js") }

func TestFramesWatch(t *testing.T) { check(t, "testdata/frames_watch.js") }

// glob, globSync and promises.glob: patterns, exclude patterns and functions, withFileTypes,
// symbolic links, cwd, node's own throws, and the generator protocol.
func TestGlob(t *testing.T) { check(t, "testdata/glob.js") }

// internal/fs/sync_write_stream, process.stdout's class on a file. Node records it with
// --expose-internals; here the test hands the module over.
func TestSyncWriteStream(t *testing.T) {
	nodetest.Check(t, "testdata/sync_write_stream.js", func(vm *js.Runtime) error {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		if err != nil {
			return err
		}
		if err := vm.Set("TMP", dir); err != nil {
			return err
		}
		m, err := builtin.Require(vm, "internal/fs/sync_write_stream")
		if err != nil {
			return err
		}
		return vm.Set("SyncWriteStream", m)
	})
}

// EACCES, which the recorded cases cannot produce portably: a file with no permissions (not
// meaningful as root, which bypasses them).
func TestPermissionDenied(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs unix permissions enforced")
	}
	f := filepath.Join(t.TempDir(), "locked")
	if err := os.WriteFile(f, []byte("x"), 0); err != nil {
		t.Fatal(err)
	}
	vm := newVM(t)
	if err := vm.Set("F", f); err != nil {
		t.Fatal(err)
	}
	got := run(t, vm, `
		const fs = require("fs");
		const out = [];
		for (const op of [() => fs.readFileSync(F), () => fs.accessSync(F, fs.constants.R_OK), () => fs.openSync(F, "r+")]) {
			try { op(); out.push("ok"); } catch (e) { out.push([e.code, e.errno, e.syscall, e.message.replace(F, "<f>")].join(" ")); }
		}
		out.join("\n")`)
	want := `EACCES -13 open EACCES: permission denied, open '<f>'
EACCES -13 access EACCES: permission denied, access '<f>'
EACCES -13 open EACCES: permission denied, open '<f>'`
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
}

// FileHandle.readableWebStream: the file as a byte stream, the handle's states, the options check,
// a close or a cancel while streaming, and a read the program replaced.
func TestReadableWebStream(t *testing.T) { check(t, "testdata/webstream.js") }

// An async trace past readFile's and writeFile's last await goes on to what awaits them. It fails a
// write on /dev/full and an fsync on /dev/null, which only Linux has as it needs them.
func TestFramesFdClose(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("needs /dev/full, and an fsync of /dev/null that fails")
	}
	check(t, "testdata/frames_fdclose.js")
}
