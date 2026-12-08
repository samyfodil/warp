package js

import "os"

// ZZ_GC=eager runs the package's tests with Runtimes that collect in one generation and one pause,
// the mode the default is not.
func init() { ZZEagerCollection = os.Getenv("ZZ_GC") == "eager" }
