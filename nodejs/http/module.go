// Package http is Node.js's "http" core module and the "_http_*" modules it is made of: servers,
// clients, agents, incoming and outgoing messages, over internalBinding('http_parser') (binding.go),
// whose parser (parser.go) behaves as node's llhttp. _http_common (common.go), _http_incoming
// (incoming.go), _http_outgoing (outgoing*.go), _http_server (server*.go), _http_agent (agent.go)
// and _http_client (client*.go) are written in Go (docs/85); the rest are still node v23.11.1's own
// lib/http.js, lib/_http_*.js, lib/internal/http.js and lib/internal/freelist.js (lib/), run by the
// builtin loader.
package http

import (
	"embed"

	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/net"
)

//go:embed all:lib
var lib embed.FS

func init() {
	builtin.RegisterFS(lib, "lib")
	for _, m := range []string{"http", "_http_agent", "_http_client", "_http_common", "_http_incoming",
		"_http_outgoing", "_http_server"} {
		builtin.CoreModule(m, m)
	}
	builtin.RegisterBinding("http_parser", parserBinding)
}
