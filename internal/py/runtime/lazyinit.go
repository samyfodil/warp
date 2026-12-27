package runtime

import "sync"

// lazyInits are the package's registrations (modules, types, functions), run at the first New
// instead of at package init: a process that runs no Python never pays for them (2.8 ms and 2.2 MB
// of Go heap before main, docs/93 §5 step 4). Each file appends its own in init order.
var lazyInits []func()

var registered = sync.OnceFunc(func() {
	for _, f := range lazyInits {
		f()
	}
	lazyInits = nil
})
