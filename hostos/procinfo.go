package hostos

import "os"

// Argver is a host that gives its process's command line and executable, which Node's process.argv
// and process.execPath report; without it they are empty.
type Argver interface {
	Args() []string
	Executable() (string, error)
}

func (realProc) Args() []string              { return os.Args }
func (realProc) Executable() (string, error) { return os.Executable() }
