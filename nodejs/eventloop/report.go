package eventloop

import (
	"fmt"
	"math"
	"net/netip"
	"unsafe"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/internal/jsonw"
)

// The loop's handles as a diagnostic report lists them (node's uv_walk with WalkHandle,
// src/node_report_utils.cc): the handles node's Environment and platform make, then each handle
// wrap, in the order they were made, and last the loop itself.

// UVHandle is a handle wrap's libuv handle, as a report shows it.
type UVHandle interface {
	// UVType is uv_handle_type_name of the handle's type ("tcp", "pipe", "timer").
	UVType() string
	// UVActive is uv_is_active.
	UVActive() bool
	// UVReport writes what WalkHandle writes of the handle after its address.
	UVReport(w *jsonw.Writer, excludeNetwork bool)
}

// Address is how a report names the handle at p: its address, as ValueToHexString writes it.
func Address(p unsafe.Pointer) string { return fmt.Sprintf("0x%016x", uintptr(p)) }

// WriteHandles writes the report's libuv section's entries: the loop's handles, then the loop.
func (loop *EventLoop) WriteHandles(w *jsonw.Writer, excludeNetwork bool) {
	// NodePlatform's per-isolate flush_tasks_, made with the isolate, before the Environment.
	loop.envHandle(w, "async", true, false, unsafe.Pointer(&loop.pending))
	w.End()
	wraps := func(early bool) {
		loop.handleWraps.each(func(res *resource) error {
			if res.uv == nil || res.early != early {
				return nil
			}
			loop.envHandle(w, res.uv.UVType(), res.uv.UVActive(), res.hasRef(), unsafe.Pointer(res))
			res.uv.UVReport(w, excludeNetwork)
			w.End()
			return nil
		})
	}
	wraps(true)
	// Environment::InitializeLibuv's, in its order: the timer handle, the immediates' check and
	// idle handles, the profiler's idle notifier (a prepare and a check handle, both started), and
	// task_queues_async_.
	t := &loop.timer
	loop.envHandle(w, "timer", t.active, t.refed, unsafe.Pointer(t))
	loop.reportTimer(w, t)
	w.End()
	loop.envHandle(w, "check", true, false, unsafe.Pointer(&loop.immediateInfo))
	w.End()
	loop.envHandle(w, "idle", loop.immediateIdle, true, unsafe.Pointer(&loop.immediateIdle))
	w.End()
	loop.envHandle(w, "prepare", true, false, unsafe.Pointer(&loop.idleNs))
	w.End()
	loop.envHandle(w, "check", true, false, unsafe.Pointer(&loop.loopStart))
	w.End()
	loop.envHandle(w, "async", true, false, unsafe.Pointer(&loop.nativeImmediates))
	w.End()
	wraps(false)
	w.Start()
	w.Str("type", "loop")
	w.Bool("is_active", loop.alive())
	w.Str("address", Address(unsafe.Pointer(loop)))
	w.Float("loopIdleTimeSeconds", float64(loop.idleNs.Load())/1e9)
	w.End()
}

// envHandle opens a handle's entry with what every one has.
func (loop *EventLoop) envHandle(w *jsonw.Writer, typ string, active, refed bool, p unsafe.Pointer) {
	w.Start()
	w.Str("type", typ)
	w.Bool("is_active", active)
	w.Bool("is_referenced", refed)
	w.Str("address", Address(p))
}

// reportTimer writes a timer's repeat and when it is due: a timer never started is due at loop
// time 0, as libuv's is.
func (loop *EventLoop) reportTimer(w *jsonw.Writer, t *uvTimer) {
	now := int64(math.Floor(loop.now))
	due := int64(math.Floor(t.expiry))
	w.Uint("repeat", uint64(t.repeat))
	w.Int("firesInMsFromNow", due-now)
	w.Bool("expired", now >= due)
}

func (s *signalWrap) UVType() string { return "signal" }

func (s *signalWrap) UVActive() bool { return s.signum != 0 && !s.closed }

// UVReport writes the signal watched, 0 and "" once stopped (libuv clears the handle's signum).
func (s *signalWrap) UVReport(w *jsonw.Writer, _ bool) {
	w.Int("signum", int64(s.signum))
	name := ""
	if s.signum != 0 {
		name = builtin.SignalName(s.signum)
	}
	w.Str("signal", name)
}

// The event loop delay monitor's timer.

func (ih *intervalHistogram) UVType() string { return "timer" }

func (ih *intervalHistogram) UVActive() bool { return ih.state != handleClosed && ih.timer.active }

func (ih *intervalHistogram) UVReport(w *jsonw.Writer, _ bool) { ih.loop.reportTimer(w, &ih.timer) }

// ReportEndpoints writes a TCP or UDP socket's localEndpoint and remoteEndpoint (ReportEndpoints):
// each its host, unless excludeNetwork, as getnameinfo names it (the address when it cannot), its
// address and its port, or null for a socket with no such name.
func ReportEndpoints(w *jsonw.Writer, n hostos.Net, fd int, excludeNetwork bool) {
	local, remote := hostos.Sockaddr(nil), hostos.Sockaddr(nil)
	if n != nil && fd >= 0 {
		local, _ = n.Getsockname(fd)
		remote, _ = n.Getpeername(fd)
	}
	reportEndpoint(w, n, "localEndpoint", local, excludeNetwork)
	reportEndpoint(w, n, "remoteEndpoint", remote, excludeNetwork)
}

func reportEndpoint(w *jsonw.Writer, n hostos.Net, name string, sa hostos.Sockaddr, excludeNetwork bool) {
	var ip netip.Addr
	var port int
	key := "ip6"
	switch a := sa.(type) {
	case *hostos.SockaddrInet4:
		ip, port, key = netip.AddrFrom4(a.Addr), a.Port, "ip4"
	case *hostos.SockaddrInet6:
		ip, port = netip.AddrFrom16(a.Addr), a.Port
	default:
		w.Null(name)
		return
	}
	w.ObjectStart(name)
	named := false
	if !excludeNetwork {
		if host, _, err := n.GetNameInfo(sa, hostos.NINumericserv); err == nil {
			w.Str("host", host)
			named = true
		}
	}
	w.Str(key, ip.String())
	if !named {
		w.Str("host", ip.String())
	}
	w.Int("port", int64(port))
	w.ObjectEnd()
}

// ReportFd writes a handle's descriptor and, for 0, 1 or 2, its stdio name, when it has one.
func ReportFd(w *jsonw.Writer, fd int) {
	if fd < 0 {
		return
	}
	w.Int("fd", int64(fd))
	if fd <= 2 {
		w.Str("stdio", [...]string{"stdin", "stdout", "stderr"}[fd])
	}
}
