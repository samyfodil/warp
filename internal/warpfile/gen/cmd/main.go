// Command cmd writes internal/warpfile/codec_generated.go (go generate ./internal/warpfile).
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/samyfodil/warp/internal/warpfile/gen"
)

func main() {
	out := flag.String("out", "codec_generated.go", "file to write")
	flag.Parse()
	src, err := gen.Generate()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, src, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
