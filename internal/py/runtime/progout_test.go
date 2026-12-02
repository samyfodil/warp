package runtime

import (
	"bytes"
	goruntime "runtime"
)

// progOut captures a program's output, read the way the tests' wants are written: with \n line
// ends, which the std streams write as \r\n on Windows.
type progOut struct{ bytes.Buffer }

func (o *progOut) String() string {
	if goruntime.GOOS == "windows" {
		return string(bytes.ReplaceAll(o.Bytes(), []byte("\r\n"), []byte("\n")))
	}
	return o.Buffer.String()
}
