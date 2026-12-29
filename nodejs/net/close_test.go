package net_test

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/samyfodil/warp/js"
	"github.com/samyfodil/warp/nodejs/internal/nodetest"
)

// Freeing the environment closes the handles the program left open, as node's does: a listening TCP
// server, a pipe server, a bound UDP socket and a connection with a write still queued.
//
// Ablate: drop the Release walk in EventLoop.Close (every check fails).
func TestCloseReleasesHandles(t *testing.T) {
	peer, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	var pipe string
	if runtime.GOOS == "windows" {
		pipe = fmt.Sprintf(`\\.\pipe\warp-close-%d`, os.Getpid())
	} else {
		// t.TempDir can be too long for a socket's name.
		dir, err := os.MkdirTemp("", "warp")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		pipe = filepath.Join(dir, "s")
	}

	res := nodetest.Exec(t, "testdata/close_handles.js", func(vm *js.Runtime) error {
		if err := vm.Set("PIPE", pipe); err != nil {
			return err
		}
		return vm.Set("PORT", peer.Addr().(*net.TCPAddr).Port)
	})
	var tcpPort, udpPort int
	if _, err := fmt.Sscan(res.Out, &tcpPort, &udpPort); err != nil || res.Code != 0 {
		t.Fatalf("%v: exit %d, %v\n%s", err, res.Code, res.Err, res.Stderr)
	}

	// The connection ends, by EOF or a reset: an open one stalls once what was sent is read.
	peer.(*net.TCPListener).SetDeadline(time.Now().Add(10 * time.Second))
	c, err := peer.Accept()
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.Copy(io.Discard, c); os.IsTimeout(err) {
		t.Error("the connection is still open")
	}

	if c, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(tcpPort), 5*time.Second); err == nil {
		c.Close()
		t.Error("the TCP server still listens")
	}

	if u, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1), Port: udpPort}); err != nil {
		t.Errorf("the UDP socket is still bound: %v", err)
	} else {
		u.Close()
	}

	if runtime.GOOS == "windows" {
		if f, err := os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			f.Close()
			t.Error("the pipe server still listens")
		}
	} else if c, err := net.Dial("unix", pipe); err == nil {
		c.Close()
		t.Error("the pipe server still listens")
	}
}
