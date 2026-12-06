// Package dockersock checks that dockerd is answering on a Unix socket.
package dockersock

import (
	"bytes"
	"errors"
	"io"
	"net"
	"os"
	"time"
)

// Ping reports whether path speaks the Docker Engine /_ping endpoint.
func Ping(path string) bool {
	conn, err := net.DialTimeout("unix", path, time.Second)
	if err != nil {
		return false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(time.Second))
	if _, err := io.WriteString(conn, "GET /_ping HTTP/1.1\r\nHost: localhost\r\nConnection: close\r\n\r\n"); err != nil {
		return false
	}
	buf, err := io.ReadAll(io.LimitReader(conn, 4096))
	if err != nil && !errors.Is(err, os.ErrDeadlineExceeded) && len(buf) == 0 {
		return false
	}
	return ResponseOK(buf)
}

// ResponseOK reports whether buf is an HTTP 200 from /_ping.
func ResponseOK(buf []byte) bool {
	line, rest, _ := bytes.Cut(buf, []byte("\r\n"))
	if !bytes.Contains(line, []byte(" 200 ")) {
		return false
	}
	body := rest
	if i := bytes.Index(rest, []byte("\r\n\r\n")); i >= 0 {
		body = rest[i+4:]
	}
	body = bytes.TrimSpace(body)
	return bytes.Equal(body, []byte("OK")) || bytes.HasPrefix(body, []byte("OK\n")) || bytes.HasPrefix(body, []byte("OK\r"))
}
