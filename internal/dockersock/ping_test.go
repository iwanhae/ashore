package dockersock

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestResponseOK(t *testing.T) {
	ok := []byte("HTTP/1.1 200 OK\r\nContent-Length: 3\r\n\r\nOK\n")
	if !ResponseOK(ok) {
		t.Fatal("expected a ping success")
	}
	bad := []byte("HTTP/1.1 500 Internal Server Error\r\n\r\nnope")
	if ResponseOK(bad) {
		t.Fatal("expected a ping failure")
	}
}

func TestPingAgainstUnixServer(t *testing.T) {
	sock := filepath.Join("/tmp", fmt.Sprintf("ashore-ping-%d.sock", os.Getpid()))
	_ = os.Remove(sock)
	t.Cleanup(func() { _ = os.Remove(sock) })

	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		buf := make([]byte, 256)
		_, _ = c.Read(buf)
		_, _ = c.Write([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nOK"))
	}()

	if !Ping(sock) {
		t.Fatal("Ping did not see OK")
	}
}
