// Package os is Node.js's "os" core module: node's lib/os.js in Go (os.go), over the os binding
// node's src/node_os.cc provides, written here in Go: the portable parts in this file (hostname,
// home directory, network interfaces, parallelism, endianness) and the rest per platform
// (sys_*.go), from the Go standard library and x/sys, following what libuv reads on each system.
package os

import (
	"encoding/binary"
	"errors"
	"runtime"
	"strings"
	"syscall"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/buffer"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	nodehost "github.com/samyfodil/warp/nodejs/internal/host"
	"github.com/samyfodil/warp/nodejs/require"
)

func init() {
	require.RegisterCoreModule("os", Require)
	builtin.RegisterBinding("os", binding)
	builtin.RegisterBinding("credentials", credentials)
}

// errNoSys is what a query the platform cannot answer reports, libuv's UV_ENOSYS.
var errNoSys = errors.New("function not implemented")

// fail fills ctx as node's CollectUVExceptionInfo does (errno, code, message, syscall), for the
// ERR_SYSTEM_ERROR os.js throws, and returns undefined, which tells os.js the call failed.
func fail(ctx js.Value, err error, syscall string) (js.Value, error) {
	code, errno, msg := "ENOSYS", 0, "function not implemented"
	if !errors.Is(err, errNoSys) {
		code, errno, msg = builtin.UVError(err)
	} else {
		errno, _ = builtin.UVErrno("ENOSYS")
	}
	if ctx.IsObject() {
		for _, p := range []struct {
			key string
			v   any
		}{{"errno", errno}, {"code", code}, {"message", msg}, {"syscall", syscall}} {
			if err := ctx.Set(p.key, p.v); err != nil {
				return js.Value{}, err
			}
		}
	}
	return js.Value{}, nil
}

// lastArg is the ctx object node's binding functions take last.
func lastArg(call js.FunctionCall) js.Value {
	if n := len(call.Arguments); n > 0 {
		return call.Arguments[n-1]
	}
	return js.Value{}
}

// sys is the host's description of its machine (hostos.SysInfo); ENOSYS without one.
func sys(h *hostos.Host) (hostos.SysInfo, error) {
	s, ok := h.Proc.(hostos.SysInfo)
	if !ok {
		return nil, errNoSys
	}
	return s, nil
}

// homedir is uv_os_homedir: $HOME (USERPROFILE on Windows) in the host's environment when set, else
// the passwd database's.
func homedir(h *hostos.Host) (string, error) {
	env := "HOME"
	if runtime.GOOS == "windows" {
		env = "USERPROFILE"
	}
	if d := h.Getenv(env); d != "" {
		return d, nil
	}
	s, err := sys(h)
	if err != nil {
		return "", err
	}
	pw, err := s.UserInfo()
	if err != nil {
		return "", err
	}
	return pw.Homedir, nil
}

func isBigEndian() bool { return binary.NativeEndian.Uint16([]byte{0, 1}) == 1 }

// encodeString is StringBytes::Encode with node's ParseEncoding (default UTF-8): a string in the
// named encoding, a Buffer for 'buffer'.
func encodeString(r *js.Runtime, s string, enc js.Value) (js.Value, error) {
	if enc.IsString() {
		name := strings.ToLower(enc.String())
		if name == "buffer" {
			return buffer.WrapBytes(r, []byte(s))
		}
		if buffer.StringCodecByName(name) != nil {
			return buffer.EncodeBytes(r, []byte(s), enc)
		}
	}
	return r.ToValue(s)
}

func binding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	h := nodehost.Of(r).Host

	fns := []struct {
		name string
		f    js.Func
	}{
		{"getHostname", func(call js.FunctionCall) (js.Value, error) {
			name, err := h.Proc.Hostname()
			if err != nil {
				return fail(lastArg(call), err, "uv_os_gethostname")
			}
			return r.ToValue(name)
		}},
		{"getHomeDirectory", func(call js.FunctionCall) (js.Value, error) {
			d, err := homedir(h)
			if err != nil {
				return fail(lastArg(call), err, "uv_os_homedir")
			}
			return r.ToValue(d)
		}},
		{"getUptime", func(call js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return fail(lastArg(call), err, "uv_uptime")
			}
			u, err := s.Uptime()
			if err != nil {
				return fail(lastArg(call), err, "uv_uptime")
			}
			return r.ToValue(u)
		}},
		// Without the host's description, the memory is 0 and one processor is available, as libuv
		// answers where it cannot read them.
		{"getTotalMem", func(js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return r.ToValue(0)
			}
			return r.ToValue(float64(s.TotalMem()))
		}},
		{"getFreeMem", func(js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return r.ToValue(0)
			}
			return r.ToValue(float64(s.FreeMem()))
		}},
		{"getAvailableParallelism", func(js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return r.ToValue(1)
			}
			return r.ToValue(s.AvailableParallelism())
		}},
		{"getOSInformation", func(call js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return fail(lastArg(call), err, "uv_os_uname")
			}
			info, err := s.OSInfo()
			if err != nil {
				return fail(lastArg(call), err, "uv_os_uname")
			}
			return r.ToValue([]string{info.Sysname, info.Version, info.Release, info.Machine})
		}},
		{"getCPUs", func(js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return js.Value{}, nil // os.cpus() is [] then, as node's is when uv_cpu_info fails
			}
			cpus, err := s.CPUs()
			if err != nil {
				return js.Value{}, nil
			}
			vals := make([]any, 0, 7*len(cpus))
			for _, c := range cpus {
				vals = append(vals, c.Model, c.Speed, c.User, c.Nice, c.Sys, c.Idle, c.Irq)
			}
			return r.ToValue(vals)
		}},
		{"getLoadAvg", func(call js.FunctionCall) (js.Value, error) {
			var avg [3]float64
			if s, err := sys(h); err == nil {
				avg = s.LoadAvg()
			}
			arr := call.Argument(0)
			for i, v := range avg {
				key, err := r.ToValue(i)
				if err != nil {
					return js.Value{}, err
				}
				if err := arr.SetKey(key, v); err != nil {
					return js.Value{}, err
				}
			}
			return js.Value{}, nil
		}},
		{"getInterfaceAddresses", func(call js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return fail(lastArg(call), err, "uv_interface_addresses")
			}
			addrs, err := s.InterfaceAddrs()
			if err != nil {
				return fail(lastArg(call), err, "uv_interface_addresses")
			}
			vals := make([]any, 0, 7*len(addrs))
			for _, e := range addrs {
				vals = append(vals, e.Name, e.Addr, e.Mask, e.Family, e.MAC, e.Internal, e.Scope)
			}
			return r.ToValue(vals)
		}},
		{"getUserInfo", func(call js.FunctionCall) (js.Value, error) {
			s, err := sys(h)
			if err != nil {
				return fail(lastArg(call), err, "uv_os_get_passwd")
			}
			pw, err := s.UserInfo()
			if err != nil {
				return fail(lastArg(call), err, "uv_os_get_passwd")
			}
			var enc js.Value
			if opts := call.Argument(0); opts.IsObject() {
				if enc, err = opts.Get("encoding"); err != nil {
					return js.Value{}, err
				}
			}
			u, err := r.NewObject()
			if err != nil {
				return js.Value{}, err
			}
			if err := u.Set("uid", pw.UID); err != nil {
				return js.Value{}, err
			}
			if err := u.Set("gid", pw.GID); err != nil {
				return js.Value{}, err
			}
			for _, f := range []struct{ name, val string }{{"username", pw.Username}, {"homedir", pw.Homedir}} {
				v, err := encodeString(r, f.val, enc)
				if err != nil {
					return js.Value{}, err
				}
				if err := u.Set(f.name, v); err != nil {
					return js.Value{}, err
				}
			}
			shell := js.Value{}
			if pw.Shell == nil {
				shell, err = r.ToValue(nil)
			} else {
				shell, err = encodeString(r, *pw.Shell, enc)
			}
			if err != nil {
				return js.Value{}, err
			}
			return u, u.Set("shell", shell)
		}},
		{"getPriority", func(call js.FunctionCall) (js.Value, error) {
			pid, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			s, err := sys(h)
			if err != nil {
				return fail(lastArg(call), err, "uv_os_getpriority")
			}
			p, err := s.ProcessPriority(int(pid))
			if err != nil {
				return fail(lastArg(call), priorityErr(err), "uv_os_getpriority")
			}
			return r.ToValue(p)
		}},
		{"setPriority", func(call js.FunctionCall) (js.Value, error) {
			pid, err := call.Argument(0).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			prio, err := call.Argument(1).ToInteger()
			if err != nil {
				return js.Value{}, err
			}
			s, err := sys(h)
			if err == nil {
				err = priorityErr(s.SetProcessPriority(int(pid), int(prio)))
			}
			if err != nil {
				if _, ferr := fail(lastArg(call), err, "uv_os_setpriority"); ferr != nil {
					return js.Value{}, ferr
				}
				code, _, _ := builtin.UVError(err)
				n, _ := builtin.UVErrno(code)
				return r.ToValue(n)
			}
			return r.ToValue(0)
		}},
	}
	for _, e := range fns {
		f, err := r.NewMethod(e.name, 0, e.f)
		if err != nil {
			return js.Value{}, err
		}
		if err := o.Set(e.name, f); err != nil {
			return js.Value{}, err
		}
	}
	return o, o.Set("isBigEndian", isBigEndian())
}

// credentials is the part of internalBinding('credentials') os.js uses: getTempDir, node's
// TMPDIR / TMP / TEMP lookup with a trailing slash dropped (undefined when none is set).
func credentials(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	h := nodehost.Of(r).Host
	err = goutil.SetFunc(r, o, "getTempDir", func(js.FunctionCall) (js.Value, error) {
		for _, k := range []string{"TMPDIR", "TMP", "TEMP"} {
			if d := h.Getenv(k); d != "" {
				if len(d) > 1 && strings.HasSuffix(d, "/") {
					d = d[:len(d)-1]
				}
				return r.ToValue(d)
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	err = goutil.SetFunc(r, o, "safeGetenv", func(call js.FunctionCall) (js.Value, error) {
		key := call.Argument(0).String()
		for _, kv := range h.Env.Environ() {
			if v, ok := strings.CutPrefix(kv, key+"="); ok {
				return r.ToValue(v)
			}
		}
		return js.Value{}, nil
	})
	return o, err
}

// priorityErr is uv__get_handle's translation: Windows' OpenProcess refuses a pid no process has
// with ERROR_INVALID_PARAMETER, which libuv reports as ESRCH.
func priorityErr(err error) error {
	if code, ok := hostos.WinError(err); ok && code == errorInvalidParameter {
		return syscall.ESRCH
	}
	return err
}

const errorInvalidParameter = 87
