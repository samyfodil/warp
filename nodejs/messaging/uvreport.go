package messaging

import "github.com/samyfodil/warp/nodejs/internal/jsonw"

// A port's libuv handle is an async handle, active from its making until it closes.

func (p *port) UVType() string { return "async" }

func (p *port) UVActive() bool { return !p.closing && !p.closed }

func (p *port) UVReport(*jsonw.Writer, bool) {}
