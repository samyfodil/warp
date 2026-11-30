package runtime

// Config is the interpreter's start-up configuration, as CPython's command line and PYTHON*
// environment variables set it (PyConfig, docs/56 §7.61). The embedder fills it (cmd/warp parses
// CPython's command line into it); the zero Config runs a program as `python prog.py` would with no
// options and an empty environment.
type Config struct {
	// Argv is sys.argv; empty is [the program's source name].
	Argv []string
	// OrigArgv is sys.orig_argv, the command line as given.
	OrigArgv []string
	// Executable is sys.executable: the program that runs Python with CPython's command line.
	Executable string
	// Prefix is sys.prefix, sys.exec_prefix and their base_ forms.
	Prefix string
	// WarnOptions are sys.warnoptions: PYTHONWARNINGS's entries, then each -W.
	WarnOptions []string
	// XOptions are the -X options, "name" or "name=value", for sys._xoptions.
	XOptions []string
	// PathZero is what sys.path starts with: nil for the script's directory, "" for -c and the REPL
	// (the working directory), the working directory for -m. NoPathZero leaves it out (-P, -I).
	PathZero   *string
	NoPathZero bool
	// PythonPath is PYTHONPATH's directories, which follow it.
	PythonPath []string
	// Unbuffered makes sys.stdout and sys.stderr write through (-u).
	Unbuffered bool
	// SkipFirstLine skips the source's first line (-x).
	SkipFirstLine bool
	// HashSeed is PYTHONHASHSEED: nil for a random hash secret, 0 for none (str and bytes hashes
	// the same in every run), else the seed the secret is derived from.
	HashSeed *uint32
	// CheckHashPycs is --check-hash-based-pycs, _imp.check_hash_based_pycs: "always", "never", or
	// "default" ("" too).
	CheckHashPycs string
	// PycachePrefix is sys.pycache_prefix (-X pycache_prefix, PYTHONPYCACHEPREFIX); "" is None.
	PycachePrefix string
	Flags         Flags
}

// Flags are sys.flags.
type Flags struct {
	Debug, Inspect, Interactive, Optimize, DontWriteBytecode, NoUserSite, NoSite, IgnoreEnvironment,
	Verbose, BytesWarning, Quiet, Isolated, DevMode, UTF8Mode, WarnDefaultEncoding, SafePath,
	IntMaxStrDigits int
}

// flagFields are sys.flags' fields in order, with the field of Flags each reads; hash_randomization
// is off only for PYTHONHASHSEED=0.
func (c *Config) flagFields() []struct {
	name string
	v    int
} {
	f := &c.Flags
	randomized := 1
	if c.HashSeed != nil && *c.HashSeed == 0 {
		randomized = 0
	}
	return []struct {
		name string
		v    int
	}{{"debug", f.Debug}, {"inspect", f.Inspect}, {"interactive", f.Interactive}, {"optimize", f.Optimize},
		{"dont_write_bytecode", f.DontWriteBytecode}, {"no_user_site", f.NoUserSite}, {"no_site", f.NoSite},
		{"ignore_environment", f.IgnoreEnvironment}, {"verbose", f.Verbose}, {"bytes_warning", f.BytesWarning},
		{"quiet", f.Quiet}, {"hash_randomization", randomized}, {"isolated", f.Isolated},
		{"dev_mode", f.DevMode}, {"utf8_mode", f.UTF8Mode}, {"warn_default_encoding", f.WarnDefaultEncoding},
		{"safe_path", f.SafePath}, {"int_max_str_digits", f.IntMaxStrDigits}}
}

// defaultMaxStrDigits is sys.int_info.default_max_str_digits: the longest decimal int str and int
// convert between unless -X int_max_str_digits or PYTHONINTMAXSTRDIGITS says otherwise.
const defaultMaxStrDigits = 4300

// maxStrDigitsThreshold is sys.int_info.str_digits_check_threshold: the lowest nonzero limit.
const maxStrDigitsThreshold = 640
