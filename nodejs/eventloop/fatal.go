package eventloop

import (
	"regexp"
	"strings"

	"github.com/samyfodil/warp/js"
	nerrors "github.com/samyfodil/warp/nodejs/errors"
)

// formatFatal is node's stack_trace for a fatal exception, what it prints after the source line: the
// error as util.inspect(error, { customInspect: false, depth: 5 }) shows it (enhanceStackTrace's
// afterInspector), or String(error.stack) when that throws. ok is false for a primitive, and for an
// error whose text is empty that way or whose stack is undefined (fatalText is printed then).
func (loop *EventLoop) formatFatal(er js.Value) (string, bool) {
	if !er.IsObject() {
		return "", false
	}
	if s, err := loop.formatObject(er); err == nil {
		return s, s != ""
	}
	stack, err := er.Get("stack")
	if err != nil || stack.IsUndefined() {
		return "", false
	}
	s := utf8Value(stack)
	return s, s != ""
}

// fatalText is what node prints for a fatal exception with no stack_trace: "name: message" for an
// object with both (named, and message is the report's), else the error as its string.
func fatalText(er js.Value) (text, message string, named bool) {
	if er.IsObject() {
		msg, merr := er.Get("message")
		name, nerr := er.Get("name")
		if merr == nil && nerr == nil && !msg.IsUndefined() && !name.IsUndefined() {
			message = utf8Value(msg)
			return utf8Value(name) + ": " + message, message, true
		}
	}
	return utf8Value(er), "", false
}

// utf8Value is node's Utf8Value of v: its string, "" when ToString throws (a symbol's does).
func utf8Value(v js.Value) string {
	s, err := v.ToString()
	if err != nil {
		return ""
	}
	return s
}

// formatObject is formatFatal for an object: formatError for an instance of the global Error, else
// util.inspect with depth 5.
func (loop *EventLoop) formatObject(er js.Value) (string, error) {
	r := loop.vm
	g, err := r.GlobalObject()
	if err != nil {
		return "", err
	}
	ctor, err := g.Get("Error")
	if err != nil {
		return "", err
	}
	isError, err := r.InstanceOf(er, ctor)
	if err != nil {
		return "", err
	}
	if isError {
		return loop.formatError(er)
	}
	return inspectDepth(r, er, 5)
}

// fatalKeyRe is the key util.inspect leaves unquoted.
var fatalKeyRe = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z_0-9]*$`)

// fatalStartRe and fatalNameRe are util.inspect's improveStack's guesses at a constructor-less
// error's name, from its stack.
var (
	fatalStartRe = regexp.MustCompile(`^([A-Z][a-z_ A-Z0-9[\]()-]+)(?::|\n\s+at)`)
	fatalNameRe  = regexp.MustCompile(`^([a-z_A-Z0-9-]*Error)$`)
)

// formatError is util.inspect's formatError, its improveStack, and the object braces it puts the
// error's own enumerable properties in (reduceToSingleString).
func (loop *EventLoop) formatError(er js.Value) (string, error) {
	r := loop.vm
	name := "Error"
	if n, err := er.Get("name"); err != nil {
		return "", err
	} else if !n.IsNullish() {
		if name, err = jsString(n); err != nil {
			return "", err
		}
	}
	var stack string
	if s, err := er.Get("stack"); err != nil {
		return "", err
	} else if s.ToBoolean() && s.IsString() {
		stack = s.String()
	} else if s.ToBoolean() {
		if stack, err = inspectDepth(r, s, 5); err != nil { // getStackString's formatValue of a stack not a string
			return "", err
		}
	} else {
		v, err := loop.errorToString.Call(er)
		if err != nil {
			return "", err
		}
		stack = v.String()
	}
	keys, err := er.Keys()
	if err != nil {
		return "", err
	}
	for _, k := range []string{"name", "message", "stack"} {
		i := indexOf(keys, k)
		if i == -1 {
			continue
		}
		v, err := er.Get(k)
		if err != nil {
			return "", err
		}
		if v.IsString() && strings.Contains(stack, v.String()) {
			keys = append(keys[:i], keys[i+1:]...)
		}
	}
	if has, err := er.Has("cause"); err != nil {
		return "", err
	} else if has && indexOf(keys, "cause") == -1 {
		keys = append(keys, "cause")
	}
	if errs, err := er.Get("errors"); err != nil {
		return "", err
	} else if errs.IsArray() && indexOf(keys, "errors") == -1 {
		keys = append(keys, "errors")
	}
	ctor, err := er.Get("constructor")
	if err != nil {
		return "", err
	}
	ctorName, hasCtor := "", false
	if ctor.IsFunction() {
		n, err := ctor.Get("name")
		if err != nil {
			return "", err
		}
		if n.IsString() {
			ctorName, hasCtor = n.String(), true
		}
	}
	n := len(name)
	if !hasCtor || strings.HasSuffix(name, "Error") && strings.HasPrefix(stack, name) &&
		(len(stack) == n || stack[n] == ':' || stack[n] == '\n') {
		fallback := "Error"
		if !hasCtor {
			m := fatalStartRe.FindStringSubmatch(stack)
			if m == nil {
				m = fatalNameRe.FindStringSubmatch(stack)
			}
			fallback = ""
			if m != nil {
				fallback = m[1]
			}
			n = len(fallback)
			if fallback == "" {
				fallback = "Error"
			}
		}
		prototype := ctorName
		if !hasCtor {
			prototype = "[" + fallback + ": null prototype]"
		}
		if name != prototype {
			switch {
			case strings.Contains(prototype, name) && n == 0:
				stack = prototype + ": " + stack
			case strings.Contains(prototype, name):
				stack = prototype + stack[n:]
			default:
				stack = prototype + " [" + name + "]" + stack[n:]
			}
		}
	}
	// pos is where the message ends in the stack, -1 when the message is empty or the stack starts
	// with it (util.inspect's (message && indexOf(message)) || -1).
	pos := -1
	if m, err := er.Get("message"); err != nil {
		return "", err
	} else if m.ToBoolean() {
		msg, err := m.ToString()
		if err != nil {
			return "", err
		}
		if i := strings.Index(stack, msg); i > 0 {
			pos = i
			if m.IsString() {
				pos += len(msg)
			} else {
				pos = 0
			}
		}
	}
	if strings.Index(stack[max(pos, 0):], "\n    at") == -1 {
		stack = "[" + stack + "]"
	}
	if len(keys) == 0 {
		return stack, nil
	}
	output := make([]string, len(keys))
	total := 2*len(keys) + 1 + u16len(stack) + 10
	below := total+len(keys) <= 80
	for i, k := range keys {
		key := k
		if !fatalKeyRe.MatchString(k) {
			kv, err := r.ToValue(k)
			if err != nil {
				return "", err
			}
			if key, err = nerrors.Inspect(r, kv); err != nil {
				return "", err
			}
		}
		v, err := er.Get(k)
		if err != nil {
			return "", err
		}
		s, err := inspectDepth(r, v, 4)
		if err != nil {
			return "", err
		}
		output[i] = key + ": " + s
		total += u16len(output[i])
	}
	if below && total <= 80 && !strings.Contains(stack, "\n") {
		if joined := strings.Join(output, ", "); !strings.Contains(joined, "\n") {
			return stack + " { " + joined + " }", nil
		}
	}
	return stack + " {\n  " + strings.Join(output, ",\n  ") + "\n}", nil
}

// inspectDepth is util.inspect(v, { depth, customInspect: false }), as afterInspector inspects.
func inspectDepth(r *js.Runtime, v js.Value, depth int) (string, error) {
	opts, err := r.NewObject()
	if err != nil {
		return "", err
	}
	if err := opts.Set("depth", depth); err != nil {
		return "", err
	}
	if err := opts.Set("customInspect", false); err != nil {
		return "", err
	}
	return nerrors.Inspect(r, v, opts)
}

// jsString is String(v): a symbol's description string, anything else's ToString.
func jsString(v js.Value) (string, error) {
	if v.IsSymbol() {
		return v.String(), nil
	}
	return v.ToString()
}

// u16len is the length of s in UTF-16 code units, a JS string's length.
func u16len(s string) int {
	n := 0
	for _, c := range s {
		n++
		if c > 0xFFFF {
			n++
		}
	}
	return n
}

// emitBeforeExit is node's 'beforeExit': process.emit('beforeExit', process.exitCode || 0).
func (loop *EventLoop) emitBeforeExit() error { return loop.emitExitEvent("beforeExit") }

// emitExit is node's 'exit': process._exiting set, then process.emit('exit', process.exitCode || 0).
func (loop *EventLoop) emitExit() error {
	if err := loop.process.Set("_exiting", true); err != nil {
		return err
	}
	return loop.emitExitEvent("exit")
}

func (loop *EventLoop) emitExitEvent(event string) error {
	p := loop.process
	code, err := p.Get("exitCode")
	if err != nil {
		return err
	}
	if !code.ToBoolean() {
		if code, err = loop.vm.ToValue(0); err != nil {
			return err
		}
	}
	emit, err := p.Get("emit")
	if err != nil {
		return err
	}
	ev, err := loop.vm.ToValue(event)
	if err != nil {
		return err
	}
	return loop.CallbackScope(func() error { // ProcessEmit is a MakeCallback
		_, err := loop.vm.Call(emit, p, ev, code)
		return err
	})
}

func indexOf(keys []string, k string) int {
	for i, x := range keys {
		if x == k {
			return i
		}
	}
	return -1
}
