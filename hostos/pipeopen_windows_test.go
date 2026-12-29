package hostos

import (
	"io"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func waitReady(t *testing.T, sp SocketPoll, fd int, events int16) int16 {
	t.Helper()
	if err := sp.Arm(fd, events); err != nil {
		t.Fatal(err)
	}
	ready, _, err := sp.Wait(nil, 5000)
	if err != nil || len(ready) != 1 || ready[0].Fd != fd {
		t.Fatalf("Wait: %v %v", ready, err)
	}
	return ready[0].Revents
}

// TestPipeOpenSync: the two ends of an anonymous pipe (whose handles are not overlapped, as a
// child process's standard streams are) opened as streams: a read waits on a thread until data
// comes, a write goes through, the shut down end closes its duplicate and the reader sees the end
// once the original handle is closed too.
func TestPipeOpenSync(t *testing.T) {
	ps := Real().Net.(PipeStreams)
	io1 := Real().Proc.(StreamIO)
	sp, err := Real().Proc.(SocketPoller).NewSocketPoll()
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	defer w.Close()
	rfd, err := ps.PipeOpen(r.Fd())
	if err != nil {
		t.Fatal(err)
	}
	wfd, err := ps.PipeOpen(w.Fd())
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 16)
	if err := sp.Arm(rfd, PollIn); err != nil {
		t.Fatal(err)
	}
	if ready, _, err := sp.Wait(nil, 100); err != nil || len(ready) != 0 {
		t.Fatalf("Wait with nothing written: %v %v", ready, err)
	}
	if n, err := io1.Read(rfd, buf); !WouldBlock(err) {
		t.Fatalf("Read with nothing written: %d %v", n, err)
	}
	if n, err := io1.Write(wfd, []byte("ping")); err != nil || n != 4 {
		t.Fatalf("Write: %d %v", n, err)
	}
	if ready, _, err := sp.Wait(nil, 5000); err != nil || len(ready) != 1 || ready[0].Revents&PollIn == 0 {
		t.Fatalf("Wait for the data: %v %v", ready, err)
	}
	if n, err := io1.Read(rfd, buf); err != nil || string(buf[:n]) != "ping" {
		t.Fatalf("Read: %q %v", buf[:n], err)
	}
	if err := ps.PipeSetBlocking(wfd, true); err != nil {
		t.Fatal(err)
	}
	if n, err := io1.Write(wfd, []byte("pong")); err != nil || n != 4 {
		t.Fatalf("blocking Write: %d %v", n, err)
	}
	if err := Real().Net.Shutdown(wfd, 1); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if err := Real().Net.Shutdown(wfd, 1); err != syscall.ENOTCONN {
		t.Fatalf("second Shutdown: %v, want ENOTCONN", err)
	}
	if err := io1.Close(wfd); err != nil {
		t.Fatal(err)
	}
	w.Close()
	if rev := waitReady(t, sp, rfd, PollIn); rev&PollIn == 0 {
		t.Fatalf("revents %#x", rev)
	}
	if n, err := io1.Read(rfd, buf); err != nil || string(buf[:n]) != "pong" {
		t.Fatalf("Read: %q %v", buf[:n], err)
	}
	waitReady(t, sp, rfd, PollIn)
	if n, err := io1.Read(rfd, buf); err != io.EOF {
		t.Fatalf("Read at the end: %d %v", n, err)
	}
	if err := io1.Close(rfd); err != nil {
		t.Fatal(err)
	}
}

// TestPipeOpenBlockingBehindWrite: a blocking write right after a write that is still under way
// waits for it instead of failing, and the bytes arrive in order.
func TestPipeOpenBlockingBehindWrite(t *testing.T) {
	for _, overlapped := range []bool{false, true} {
		ps := Real().Net.(PipeStreams)
		io1 := Real().Proc.(StreamIO)
		var r io.ReadCloser
		var wfd int
		if overlapped {
			fd, h, err := ps.StdioPipe(false)
			if err != nil {
				t.Fatal(err)
			}
			f := os.NewFile(h, "child")
			r, wfd = f, fd
		} else {
			rf, w, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer w.Close()
			fd, err := ps.PipeOpen(w.Fd())
			if err != nil {
				t.Fatal(err)
			}
			r, wfd = rf, fd
		}
		for i := 0; i < 50; i++ {
			if err := ps.PipeSetBlocking(wfd, false); err != nil {
				t.Fatal(err)
			}
			if n, err := io1.Write(wfd, []byte("ping")); err != nil || n != 4 {
				t.Fatalf("overlapped %v: Write: %d %v", overlapped, n, err)
			}
			if err := ps.PipeSetBlocking(wfd, true); err != nil {
				t.Fatal(err)
			}
			if n, err := io1.Write(wfd, []byte("pong")); err != nil || n != 4 {
				t.Fatalf("overlapped %v: blocking Write behind a write: %d %v", overlapped, n, err)
			}
			buf := make([]byte, 8)
			if _, err := io.ReadFull(r, buf); err != nil || string(buf) != "pingpong" {
				t.Fatalf("overlapped %v: Read: %q %v", overlapped, buf, err)
			}
		}
		if err := io1.Close(wfd); err != nil {
			t.Fatal(err)
		}
		r.Close()
	}
}

// TestPipeOpenCloseReading: closing a pipe whose thread waits for data interrupts the wait.
func TestPipeOpenCloseReading(t *testing.T) {
	ps := Real().Net.(PipeStreams)
	io1 := Real().Proc.(StreamIO)
	sp, err := Real().Proc.(SocketPoller).NewSocketPoll()
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rfd, err := ps.PipeOpen(r.Fd())
	if err != nil {
		t.Fatal(err)
	}
	if err := sp.Arm(rfd, PollIn); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if err := io1.Close(rfd); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		r.Close()
		w.Close()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the pipe's handles did not close")
	}
}

// TestPipeOpenNotAPipe: a file is no pipe: ENOTSOCK where the handle can be written (libuv's
// answer), and the system's invalid parameter where it cannot even be asked.
func TestPipeOpenNotAPipe(t *testing.T) {
	ps := Real().Net.(PipeStreams)
	f, err := os.OpenFile(filepath.Join(t.TempDir(), "f"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := ps.PipeOpen(f.Fd()); err != syscall.ENOTSOCK {
		t.Fatalf("PipeOpen of a file opened for writing: %v, want ENOTSOCK", err)
	}
	ro, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if _, err := ps.PipeOpen(ro.Fd()); err != windows.ERROR_INVALID_PARAMETER {
		t.Fatalf("PipeOpen of a read-only file: %v, want ERROR_INVALID_PARAMETER", err)
	}
}
