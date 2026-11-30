// Package load runs baseline code (docs/71): on a supported host it is a thin alias over the host's
// baseline backend (internal/codegen/<arch>), which maps the code and enters it through a
// trampoline; elsewhere it stubs, and functions run on the bytecode tier.
package load
