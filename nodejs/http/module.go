// Package http is Node.js's "http" core module and the "_http_*" modules it is made of: servers,
// clients, agents, incoming and outgoing messages, over internalBinding('http_parser') (binding.go),
// whose parser (parser.go) behaves as node's llhttp. All of it is written in Go (docs/85):
// lib/http.js (http.go), lib/_http_*.js (common.go, incoming.go, outgoing*.go, server*.go, agent.go,
// client*.go), lib/internal/http.js (ihttp.go) and lib/internal/freelist.js (freelist.go).
package http

import (
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	_ "github.com/samyfodil/warp/nodejs/net"
)

func init() {
	for _, m := range []string{"http", "_http_agent", "_http_client", "_http_common", "_http_incoming",
		"_http_outgoing", "_http_server"} {
		builtin.CoreModule(m, m)
	}
	builtin.RegisterBinding("http_parser", parserBinding)
}
