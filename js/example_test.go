package js_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/samyfodil/warp/js"
)

func Example() {
	r, err := js.New()
	if err != nil {
		panic(err)
	}
	defer r.Close()

	// Go values and functions go in by reflection...
	r.Set("greet", func(name string) string { return "hello, " + name })
	r.Set("config", map[string]any{"retries": 3, "hosts": []string{"a", "b"}})

	v, err := r.RunString(`greet(config.hosts.join(" and ")) + " x" + config.retries`)
	if err != nil {
		panic(err)
	}
	fmt.Println(v.String())
	// Output: hello, a and b x3
}

func ExampleRuntime_ExportTo() {
	r, _ := js.New()
	defer r.Close()

	type Item struct {
		Name  string   `js:"name"`
		Price float64  `js:"price"`
		Tags  []string `js:"tags"`
	}
	v, _ := r.RunString(`[{name: "pen", price: 1.5, tags: ["office"]}, {name: "cup", price: 4, tags: []}]`)
	var items []Item
	if err := r.ExportTo(v, &items); err != nil {
		panic(err)
	}
	fmt.Printf("%+v\n", items)

	// A JS function exports as a typed Go func.
	f, _ := r.RunString(`(a, b) => a * b`)
	var mul func(int, int) (int, error)
	r.ExportTo(f, &mul)
	n, _ := mul(6, 7)
	fmt.Println(n)
	// Output:
	// [{Name:pen Price:1.5 Tags:[office]} {Name:cup Price:4 Tags:[]}]
	// 42
}

func ExampleWithTimeout() {
	r, _ := js.New(js.WithTimeout(100 * time.Millisecond))
	defer r.Close()

	// Untrusted code cannot hang the host: native loops poll for the deadline, and no try/catch in
	// the script can swallow it.
	_, err := r.RunString(`for (;;) { try { while (true) {} } catch (e) {} }`)
	fmt.Println(errors.Is(err, js.ErrTimeout))

	// The Runtime is still usable afterwards.
	v, err := r.RunString(`1 + 1`)
	if err != nil {
		panic(err)
	}
	n, err := v.ToInteger()
	if err != nil {
		panic(err)
	}
	fmt.Println(n)
	// Output:
	// true
	// 2
}

func ExampleRuntime_RunScriptContext() {
	r, _ := js.New()
	defer r.Close()

	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel) // e.g. the client went away
	_, err := r.RunScriptContext(ctx, "job.js", `while (true) {}`)
	fmt.Println(errors.Is(err, js.ErrInterrupted), errors.Is(err, context.Canceled))
	// Output: true true
}

func ExampleCompile() {
	// Compile once; run in as many Runtimes as needed, concurrently or not.
	p, err := js.Compile("rule.js", `input.amount > 100 ? "review" : "ok"`)
	if err != nil {
		panic(err)
	}
	for _, amount := range []int{50, 500} {
		r, _ := js.New()
		r.Set("input", map[string]any{"amount": amount})
		v, _ := r.RunProgram(p)
		fmt.Println(v.String())
		r.Close()
	}
	// Output:
	// ok
	// review
}

func ExampleRuntime_NewFunction() {
	r, _ := js.New()
	defer r.Close()

	// A host function sees its raw arguments; an error it returns is thrown in JS.
	r.Set("upper", js.Func(func(c js.FunctionCall) (js.Value, error) {
		if len(c.Arguments) == 0 {
			return js.Value{}, errors.New("upper: missing argument")
		}
		return r.ToValue(strings.ToUpper(c.Argument(0).String()))
	}))
	v, _ := r.RunString(`let m; try { upper() } catch (e) { m = e.message } upper("ok") + " / " + m`)
	fmt.Println(v.String())
	// Output: OK / upper: missing argument
}

func ExampleFn2() {
	r, _ := js.New()
	defer r.Close()

	// The generic constructors call the Go function with no reflection.
	r.Set("add", js.Fn2(func(a, b int) int { return a + b }))
	v, _ := r.RunString(`add(40, 2)`)
	n, _ := js.ExportAs[int](r, v)
	fmt.Println(n)

	mul, _ := r.RunString(`(a, b) => a * b`)
	m, _ := js.CallAs[float64](r, mul, 1.5, 4)
	fmt.Println(m)
	// Output:
	// 42
	// 6
}
