package js

import (
	jsruntime "github.com/samyfodil/warp/internal/js/runtime"
	"github.com/samyfodil/warp/internal/value"
)

// ConsoleDelegate receives the calls of the console every context has (V8's
// debug::ConsoleDelegate): method is the console method's name ("log", "timeEnd", ...), args its
// arguments. An error it returns is thrown from the call. Without a delegate the methods do nothing.
type ConsoleDelegate interface {
	ConsoleCall(method string, args []Value, context ConsoleContext) error
}

// ConsoleContext is the console a call came through: ID 0 and an empty Name for a context's own,
// else the console.context(name) it was made by.
type ConsoleContext = jsruntime.ConsoleContext

// SetConsoleDelegate sets the delegate, nil for none.
func (r *Runtime) SetConsoleDelegate(d ConsoleDelegate) {
	if d == nil {
		r.vm.SetConsoleDelegate(nil)
		return
	}
	r.vm.SetConsoleDelegate(consoleAdapter{r, d})
}

type consoleAdapter struct {
	r *Runtime
	d ConsoleDelegate
}

func (a consoleAdapter) ConsoleCall(method string, args []value.Value, ctx jsruntime.ConsoleContext) (err error) {
	r := a.r
	depth, frames := r.depth, len(r.bodies)
	r.depth++
	defer func() {
		r.bodies = r.bodies[:frames]
		r.depth = depth
		if p := recover(); p != nil {
			err = r.fromPanic(p)
		}
	}()
	vals := make([]Value, len(args))
	for i, x := range args {
		v, werr := r.wrap(x)
		if werr != nil {
			return r.toThrow(werr)
		}
		vals[i] = v
	}
	r.bodies = append(r.bodies, pinnedBody)
	if err := a.d.ConsoleCall(method, vals, ctx); err != nil {
		return r.toThrow(err)
	}
	return nil
}
