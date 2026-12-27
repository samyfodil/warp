package runtime

import (
	"syscall"

	"github.com/samyfodil/warp/hostos"
)

// What CPython's sysmodule.c has under MS_WINDOWS: getwindowsversion, which a Windows host
// answers, and no dlopen flags.

func lazyInit96() {
	onlyOn("sys", "getwindowsversion", "windows")
	notOn("sys", "getdlopenflags", "windows")
	notOn("sys", "setdlopenflags", "windows")
	modFn("sys", "getwindowsversion", func(r *Runtime, args []Value) (Value, error) {
		return r.windowsVersion()
	})
}

// windowsVersion is sys.getwindowsversion(): the one sys._cached_windows_version holds when that is
// one, else the host's, which it then holds. CPython 3.12.3 fails without an exception when that
// attribute is something else.
func (r *Runtime) windowsVersion() (Value, error) {
	sys := r.modules["sys"]
	cls, err := r.structSeqTypeEx("sys", "getwindowsversion", []string{"major", "minor", "build", "platform", "service_pack"},
		[]string{"service_pack_major", "service_pack_minor", "suite_mask", "product_type", "platform_version"})
	if err != nil {
		return Value{}, err
	}
	switch v, err := r.getAttr(sys, "_cached_windows_version"); {
	case err == nil && r.isSubclass(r.classOf(v), cls):
		return v, nil
	case err == nil:
		return Value{}, raise("SystemError", "<built-in function getwindowsversion> returned NULL without setting an exception")
	case !r.errIs(err, "AttributeError"):
		return Value{}, err
	}
	ws, ok := hostCap[hostos.WindowsSystem](r)
	if !ok {
		return Value{}, r.osErr(syscall.ENOSYS)
	}
	ver, err := ws.WindowsVersion()
	if err != nil {
		return Value{}, r.osErr(err)
	}
	sp, err := r.newStr(ver.ServicePack)
	if err != nil {
		return Value{}, err
	}
	r.hold(sp)
	pv, err := r.newTuple([]Value{Int(int64(ver.PlatformVersion[0])), Int(int64(ver.PlatformVersion[1])), Int(int64(ver.PlatformVersion[2]))})
	if err != nil {
		return Value{}, err
	}
	r.hold(pv)
	v, err := r.newStructSeq(cls, []Value{Int(int64(ver.Major)), Int(int64(ver.Minor)), Int(int64(ver.Build)), Int(int64(ver.Platform)), sp,
		Int(int64(ver.ServicePackMajor)), Int(int64(ver.ServicePackMinor)), Int(int64(ver.SuiteMask)), Int(int64(ver.ProductType)), pv})
	if err != nil {
		return Value{}, err
	}
	r.hold(v)
	if err := r.setAttr(sys, "_cached_windows_version", v); err != nil {
		return Value{}, err
	}
	return v, nil
}

func init() { lazyInits = append(lazyInits, lazyInit96) }
