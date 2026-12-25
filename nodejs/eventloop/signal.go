package eventloop

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/goutil"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
)

// Signals reach a program through its embedder, which owns the process's signals (as the CLI does,
// cmd/warp): it asks HasSignalHandler, and either applies the signal's default action itself or
// hands the signal to the loop (Signal), which calls the onsignal of each started Signal handle for
// it, as libuv's signal watcher does: internalBinding('signal_wrap').

// maxSignal bounds the signal numbers a handle may watch.
const maxSignal = 64

type signalWrap struct {
	loop    *EventLoop
	wrap    *AsyncWrap
	handle  *Handle
	signum  int
	untrack func()
	closed  bool
}

// InterruptSigint offers SIGINT to the newest vm run breaking on it (breakOnSigint), which it ends with
// ERR_SCRIPT_EXECUTION_INTERRUPTED, and reports whether one took it: an embedder offers each SIGINT
// here before the program. It is safe from any goroutine.
func InterruptSigint() bool { return builtin.InterruptSigint() }

// HasSignalHandler reports whether a started Signal handle watches sig. It is safe from any
// goroutine.
func (loop *EventLoop) HasSignalHandler(sig int) bool {
	return sig > 0 && sig <= maxSignal && loop.signalCount[sig].Load() > 0
}

// Signal delivers sig to the program: each started Signal handle for it gets onsignal(signum) on the
// loop. It is safe from any goroutine; it reports false when the loop has ended.
func (loop *EventLoop) Signal(sig int) bool {
	return loop.addJob(func() error {
		for _, s := range append([]*signalWrap(nil), loop.signals[sig]...) {
			if s.closed {
				continue
			}
			onsignal, err := s.wrap.Object().Get("onsignal")
			if err == nil && onsignal.IsFunction() {
				var num js.Value
				if num, err = loop.vm.ToValue(sig); err == nil {
					_, err = loop.MakeCallback(s.wrap, s.wrap.Object(), onsignal, num)
				}
			}
			if err != nil {
				return err
			}
		}
		return nil
	}, false)
}

func (s *signalWrap) start(sig int) int {
	loop := s.loop
	kill, _ := builtin.SignalNumber("SIGKILL")
	stop, _ := builtin.SignalNumber("SIGSTOP")
	if sig <= 0 || sig > maxSignal || sig == kill || sig == stop {
		n, _ := builtin.UVErrno("EINVAL")
		return n
	}
	if s.signum == sig {
		return 0
	}
	s.stop()
	s.signum = sig
	loop.signals[sig] = append(loop.signals[sig], s)
	loop.signalCount[sig].Add(1)
	s.handle.Ref()
	return 0
}

func (s *signalWrap) stop() {
	loop := s.loop
	if s.signum == 0 {
		return
	}
	list := loop.signals[s.signum]
	for i, x := range list {
		if x == s {
			loop.signals[s.signum] = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	loop.signalCount[s.signum].Add(-1)
	s.signum = 0
	s.handle.Unref()
}

// signalWrapBinding is internalBinding('signal_wrap'): Signal, a handle that calls its onsignal(signum)
// for each delivery of the signal it watches once started.
func signalWrapBinding(r *js.Runtime) (js.Value, error) {
	o, err := r.NewObject()
	if err != nil {
		return js.Value{}, err
	}
	ctor, err := r.NewAPIConstructor("Signal", func(call js.FunctionCall) (js.Value, error) {
		loop := Get(r)
		if loop == nil {
			return js.Value{}, r.ThrowTypeError("Signal needs an event loop")
		}
		self := call.This
		w, err := loop.NewAsyncWrap(self, Provider("SIGNALWRAP"))
		if err != nil {
			return js.Value{}, err
		}
		s := &signalWrap{loop: loop, wrap: w, handle: loop.NewHandle()}
		s.handle.Unref()
		userRef := true
		s.untrack = loop.TrackHandleWrap(w, s, func() bool { return userRef && !s.closed })
		syncRef := func() {
			if userRef && s.signum != 0 && !s.closed {
				s.handle.Ref()
			} else {
				s.handle.Unref()
			}
		}
		methods := []struct {
			name string
			f    js.Func
		}{
			{"start", func(call js.FunctionCall) (js.Value, error) {
				sig, err := call.Argument(0).ToInteger()
				if err != nil {
					return js.Value{}, err
				}
				code := s.start(int(sig))
				syncRef()
				return r.ToValue(code)
			}},
			{"stop", func(js.FunctionCall) (js.Value, error) {
				s.stop()
				syncRef()
				return r.ToValue(0)
			}},
			{"close", func(call js.FunctionCall) (js.Value, error) {
				if s.closed {
					return js.Value{}, nil
				}
				s.stop()
				s.closed = true
				s.handle.Close()
				cb := call.Argument(0)
				loop.Closing(func() error {
					s.untrack()
					if cb.IsFunction() {
						if _, err := loop.MakeCallback(w, w.Object(), cb); err != nil {
							return err
						}
					}
					w.MakeWeak()
					return loop.EmitDestroy(w.ID)
				})
				return js.Value{}, nil
			}},
			{"ref", func(js.FunctionCall) (js.Value, error) {
				userRef = true
				syncRef()
				return js.Value{}, nil
			}},
			{"unref", func(js.FunctionCall) (js.Value, error) {
				userRef = false
				syncRef()
				return js.Value{}, nil
			}},
			{"hasRef", func(js.FunctionCall) (js.Value, error) { return r.ToValue(userRef && !s.closed) }},
			{"getAsyncId", func(js.FunctionCall) (js.Value, error) { return r.ToValue(w.ID) }},
		}
		for _, m := range methods {
			if err := goutil.SetFunc(r, self, m.name, m.f); err != nil {
				return js.Value{}, err
			}
		}
		return js.Value{}, nil
	})
	if err != nil {
		return js.Value{}, err
	}
	return o, o.Set("Signal", ctor)
}

func init() {
	builtin.RegisterBinding("signal_wrap", signalWrapBinding)
}
