package runtime

// macOS's <sys/wait.h> macros on a raw status: 0177 marks a stopped child, SIGCONT (0x13) a
// continued one.
func wifsignaled(s int) bool  { return s&0x7f != 0x7f && s&0x7f != 0 }
func wifstopped(s int) bool   { return s&0x7f == 0x7f && s>>8 != 0x13 }
func wifcontinued(s int) bool { return s&0x7f == 0x7f && s>>8 == 0x13 }
func wstopsig(s int) int      { return s >> 8 }
