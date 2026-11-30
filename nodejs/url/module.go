// Package url is Node.js's "url" core module and its WHATWG URL classes: node's lib/url.js and
// lib/internal/url.js in Go, over the URL Standard's parser (nodejs/internal/whatwgurl) as node's
// are over ada.
package url

import (
	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/builtin"
	"github.com/samyfodil/warp/nodejs/require"
)

func init() {
	require.RegisterCoreModule("url", requireURL)
	builtin.RegisterInternal("internal/url", loadInternalURL)
	builtin.RegisterBinding("url", urlBinding)
	builtin.RegisterBinding("url_pattern", urlPatternBinding)
}

// Enable gives r the URL and URLSearchParams globals node has.
func Enable(r *js.Runtime) error {
	m, err := builtin.Require(r, "internal/url")
	if err != nil {
		return err
	}
	for _, name := range []string{"URL", "URLSearchParams"} {
		v, err := m.Get(name)
		if err != nil {
			return err
		}
		if err := r.Set(name, v); err != nil {
			return err
		}
	}
	return nil
}
