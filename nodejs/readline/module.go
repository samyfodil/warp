// Package readline is Node.js's "readline" core module and "readline/promises": Interface
// (line events, question, async iteration over lines, history, the terminal line editor),
// createInterface, emitKeypressEvents, and the cursor helpers. It is Node v23.11.1's lib/readline.js
// (readline.go) and lib/readline/promises.js (rlpromises.go) in Go, over its internal modules, in Go
// too: internal/readline/interface (iface*.go), internal/readline/callbacks (the cursor helpers,
// cursor.go), internal/readline/promises (the Readline class, promises.go),
// internal/readline/utils (utils.go) and internal/readline/emitKeypressEvents (keypress.go).
package readline

import (
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/string_decoder"
)
