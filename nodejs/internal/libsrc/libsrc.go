// Package libsrc is the source of node v23.11.1's lib scripts that warp's Go writes the functions of
// (libsrc.gz, which libsrc.gen.js writes): the scripts V8 holds for node, from which an uncaught
// exception's report quotes the line it was thrown at.
package libsrc

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

//go:embed libsrc.gz
var archive []byte

type lib struct {
	ids     []string
	scripts map[string]string
}

var load = sync.OnceValue(func() lib {
	var l lib
	zr, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return l
	}
	b, err := io.ReadAll(zr)
	if err != nil {
		return l
	}
	fields := strings.Split(string(b), "\x00")
	l.scripts = map[string]string{}
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i] == "" {
			l.ids = strings.Split(fields[i+1], "\n")
			continue
		}
		l.scripts[fields[i]] = fields[i+1]
	}
	return l
})

// Source is the source of the script named script ("node:fs"), false for a script there is none of.
func Source(script string) (string, bool) {
	id, ok := strings.CutPrefix(script, "node:")
	if !ok {
		return "", false
	}
	s, ok := load().scripts[id]
	return s, ok
}

// IDs are the ids of all node's lib scripts ("fs", "internal/url"), Source's or not.
func IDs() []string { return load().ids }
