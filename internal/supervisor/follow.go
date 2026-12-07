package supervisor

import (
	"bytes"
	"context"
	"io"
	"os"
	"time"
)

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// tailFile reads the last n lines from path (or the entire file when n <= 0)
// and returns the bytes alongside the file offset at the end of the read.
func tailFile(path string, n int) ([]byte, int64, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, err
	}
	endOff := int64(len(data))
	if n <= 0 || len(data) == 0 {
		return data, endOff, nil
	}
	return lastNLines(data, n), endOff, nil
}

func lastNLines(data []byte, n int) []byte {
	if n <= 0 || len(data) == 0 {
		return data
	}
	end := len(data)
	if data[end-1] == '\n' {
		end--
	}
	pos := end
	found := 0
	for pos > 0 {
		idx := bytes.LastIndexByte(data[:pos], '\n')
		if idx < 0 {
			return data
		}
		found++
		if found == n {
			return data[idx+1:]
		}
		pos = idx
	}
	return data
}

func readFromOffset(path string, startOff int64) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	if startOff > 0 {
		if _, err := f.Seek(startOff, io.SeekStart); err != nil {
			return nil
		}
	}
	b, _ := io.ReadAll(f)
	return b
}

func followFileFrom(ctx context.Context, path string, startOff int64, w io.Writer) {
	off := startOff
	buf := make([]byte, 32*1024)
	for {
		n := pump(path, &off, buf, w)
		if ctx.Err() != nil {
			pump(path, &off, buf, w)
			return
		}
		if n == 0 && !sleep(ctx, 200*time.Millisecond) {
			pump(path, &off, buf, w)
			return
		}
	}
}

func pump(path string, off *int64, buf []byte, w io.Writer) int {
	f, err := os.Open(path)
	if err != nil {
		return 0
	}
	defer f.Close()
	if st, err := f.Stat(); err == nil && st.Size() < *off {
		*off = 0
	}
	n, _ := f.ReadAt(buf, *off)
	if n > 0 {
		_, _ = w.Write(buf[:n])
		*off += int64(n)
	}
	return n
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}
