package eventloop

import (
	"runtime"
	"slices"
	"testing"

	"github.com/samyfodil/warp/hostos"
	"github.com/samyfodil/warp/js"
)

// Descriptors that become ready together run their callbacks in the order the kernel saw them
// become ready, as node's do: a pipe armed first but written second runs second. On linux and darwin
// the loop waits through the host's epoll or kqueue for this; poll(2)'s answer runs them in
// descriptor order.
//
// Ablate: make newReadyQueue return nil; the loop polls, and the first pipe's callback runs first.
func TestIOReadyOrder(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("the host has no readiness queue")
	}
	loop := newLoop(t)
	prg, err := compile(`setTimeout(() => {}, 200)`)
	if err != nil {
		t.Fatal(err)
	}
	var order []string
	var files []hostos.File
	queued := false
	loop.Run(func(vm *js.Runtime) {
		proc := hostos.Real().Proc
		piper, ok := proc.(hostos.Piper)
		if !ok {
			t.Error("the real host makes no pipes")
			return
		}
		pipe := func(name string) hostos.File {
			r, w, perr := piper.Pipe(cloexec)
			if perr != nil {
				err = perr
				return nil
			}
			files = append(files, r, w)
			fd := int(r.(hostos.Fder).Fd())
			if err = setNonblock(proc, fd); err != nil {
				return nil
			}
			var watcher *IOWatcher
			watcher = loop.NewIOWatcher(fd, func(int16) error {
				order = append(order, name)
				watcher.Stop()
				return nil
			})
			if err = watcher.Start(PollIn); err != nil {
				return nil
			}
			return w
		}
		a := pipe("a")
		if err != nil {
			return
		}
		b := pipe("b")
		if err != nil {
			return
		}
		queued = loop.io.q != nil
		if _, err = b.Write([]byte{1}); err != nil {
			return
		}
		if _, err = a.Write([]byte{1}); err != nil {
			return
		}
		_, err = vm.RunScript("main.js", prg)
	})
	for _, f := range files {
		f.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	if !queued {
		t.Error("the loop polls rather than waiting through the host's readiness queue")
	}
	if !slices.Equal(order, []string{"b", "a"}) {
		t.Fatalf("callbacks ran %q, want the pipe written first to run first: [b a]", order)
	}
}
