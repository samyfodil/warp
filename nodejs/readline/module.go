// Package readline is Node.js's "readline" core module and "readline/promises": Interface
// (line events, question, async iteration over lines, history, the terminal line editor),
// createInterface, emitKeypressEvents, and the cursor helpers. It is Node v23.11.1's own
// lib/readline.js, lib/readline/promises.js and lib/internal/readline/interface.js (lib/), run by the
// builtin loader (nodejs/internal/builtin), except internal/readline/callbacks (the cursor helpers,
// cursor.go), internal/readline/promises (the Readline class, promises.go), internal/readline/utils
// (utils.go) and internal/readline/emitKeypressEvents (keypress.go), which are Go.
package readline

import (
	"embed"

	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/stream"
	_ "github.com/samyfodil/warp/nodejs/string_decoder"
)

//go:embed lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	builtin.CoreModule("readline", "readline")
	builtin.CoreModule("readline/promises", "readline/promises")
}
