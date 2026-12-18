package hostos

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// TestCommandLine: libuv's quote_cmd_arg examples, each split back into the same arguments.
func TestCommandLine(t *testing.T) {
	for _, c := range []struct{ arg, want string }{
		{``, `""`},
		{`hello`, `hello`},
		{`hello world`, `"hello world"`},
		{"hello\tworld", "\"hello\tworld\""},
		{`hello"world`, `"hello\"world"`},
		{`hello""world`, `"hello\"\"world"`},
		{`hello\world`, `hello\world`},
		{`hello\\world`, `hello\\world`},
		{`hello\"world`, `"hello\\\"world"`},
		{`hello\\"world`, `"hello\\\\\"world"`},
		{`hello world\`, `"hello world\\"`},
		{`a b\\`, `"a b\\\\"`},
		{`é "ü"`, `"é \"ü\""`},
	} {
		if got := commandLine([]string{c.arg}); got != c.want {
			t.Errorf("%q quoted %s, want %s", c.arg, got, c.want)
		}
		argv := []string{"prog", c.arg, "x"}
		back, err := windows.DecomposeCommandLine(commandLine(argv))
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(back, argv) {
			t.Errorf("%q split back as %q", argv, back)
		}
	}
}

// TestEnvBlock: entries with no '=' go, the rest are sorted by name as Windows compares names, and
// a required variable the environment lacks in any case comes from the host's.
func TestEnvBlock(t *testing.T) {
	if _, ok := os.LookupEnv("SYSTEMROOT"); !ok {
		t.Skip("no SYSTEMROOT")
	}
	block, err := envBlock([]string{"b=2", "noequals", "A=1", "path=p", "=C:=C:\\x", "c=3"})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, kv := range strings.Split(string(utf16.Decode(block)), "\x00") {
		if kv == "" {
			continue
		}
		names = append(names, kv[:strings.IndexByte(kv[1:], '=')+1])
	}
	if slices.Contains(names, "PATH") || !slices.Contains(names, "path") || !slices.Contains(names, "SYSTEMROOT") ||
		slices.Contains(names, "noequals") || names[0] != "=C:" {
		t.Fatalf("names %q", names)
	}
	if !slices.IsSortedFunc(names, func(a, b string) int { return compareEnvNames(utf16.Encode([]rune(a)), utf16.Encode([]rune(b))) }) {
		t.Fatalf("not sorted: %q", names)
	}
	if block[len(block)-1] != 0 || block[len(block)-2] != 0 {
		t.Fatal("block not ended by two NULs")
	}
}

// TestSpawnDescriptors: a child gets descriptors above 2 in the C runtime's table, its end of a
// StdioPipe at 3 (a pipe, which it reads, and whose peer is the parent), 4 closed and 5 a file it
// writes; Inherited gives it 3 and 5 and not 4.
func TestSpawnDescriptors(t *testing.T) {
	if os.Getenv("HOSTOS_SPAWN_CHILD") != "" {
		spawnedChild()
		return
	}
	fd, child, err := winNet{}.StdioPipe(false)
	if err != nil {
		t.Fatal(err)
	}
	defer realProc{}.Close(fd)
	out, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer null.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	env := append(os.Environ(), "HOSTOS_SPAWN_CHILD=1", "HOSTOS_PARENT="+strconv.Itoa(os.Getpid()))
	pid, err := realProc{}.Spawn(os.Args[0], []string{os.Args[0], "-test.run=^TestSpawnDescriptors$"}, env,
		&SpawnAttr{Files: []uintptr{null.Fd(), w.Fd(), w.Fd(), child, ^uintptr(0), out.Fd()}})
	w.Close()
	windows.CloseHandle(windows.Handle(child))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (realProc{}).Write(fd, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	got, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	if _, status, _, err := (realProc{}).Wait4(pid, 0); err != nil || status != 0 {
		t.Fatalf("child: %d %v\n%s", status, err, got)
	}
	want := "fds [3 5]\nfd 3 pipe true\nread hello\npeer parent\n"
	if !strings.Contains(string(got), want) {
		t.Fatalf("child said\n%s\nwant\n%s", got, want)
	}
	if b, err := os.ReadFile(out.Name()); err != nil || string(b) != "fd 5" {
		t.Fatalf("fd 5 wrote %q %v", b, err)
	}
}

func spawnedChild() {
	in := realProc{}.Inherited()
	slices.SortFunc(in, func(a, b InheritedFd) int { return a.Fd - b.Fd })
	var fds []int
	for _, d := range in {
		fds = append(fds, d.Fd)
	}
	fmt.Printf("fds %v\n", fds)
	for _, d := range in {
		switch d.Fd {
		case 3:
			fmt.Printf("fd 3 pipe %v\n", crtTable[3].flags&crtFPIPE != 0)
			buf := make([]byte, 5)
			n, err := io.ReadFull(d.File, buf)
			fmt.Printf("read %s%v\n", buf[:n], errSuffix(err))
			h := d.File.(*handleFile).h
			pfd, err := winNet{}.PipeOpen(uintptr(h))
			if err != nil {
				fmt.Printf("open %v\n", err)
				continue
			}
			peer, err := winNet{}.PipePeer(pfd)
			if strconv.Itoa(int(peer)) == os.Getenv("HOSTOS_PARENT") {
				fmt.Printf("peer parent%v\n", errSuffix(err))
			} else {
				fmt.Printf("peer %d%v\n", peer, errSuffix(err))
			}
			realProc{}.Close(pfd)
		case 5:
			d.File.Write([]byte("fd 5"))
		}
	}
}

func errSuffix(err error) string {
	if err == nil {
		return ""
	}
	return " " + err.Error()
}
