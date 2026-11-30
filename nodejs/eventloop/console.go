package eventloop

import (
	"io"
	"strings"

	"github.com/samyfodil/warp/js"
)

// shellConsole is the console delegate of a loop running without node, printing as d8's console
// does (src/d8/d8-console.cc): log to stdout as it is, info, debug, warn and a failed assert with
// their method named first, error to stderr. The other methods print nothing.
type shellConsole struct{ loop *EventLoop }

func (c shellConsole) ConsoleCall(method string, args []js.Value, _ js.ConsoleContext) error {
	w, prefix := c.loop.stdout, "console."+method
	switch method {
	case "log":
		prefix = ""
	case "info", "debug", "warn":
	case "error":
		w = c.loop.stderr
	case "assert":
		if len(args) > 0 && args[0].ToBoolean() {
			return nil
		}
		if len(args) > 0 {
			args = args[1:]
		}
	default:
		return nil
	}
	var b strings.Builder
	if prefix != "" {
		b.WriteString(prefix + ": ")
	}
	for i, a := range args {
		if i > 0 {
			b.WriteByte(' ')
		}
		if a.IsSymbol() {
			d, err := a.Get("description")
			if err != nil {
				return err
			}
			b.WriteString(d.String())
			continue
		}
		s, err := a.ToString()
		if err != nil {
			return err
		}
		b.WriteString(s)
	}
	b.WriteByte('\n')
	_, err := io.WriteString(w, b.String())
	return err
}
