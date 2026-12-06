package supervisor

import (
	"context"
	"io"
	"os"
	"time"
)

func followFile(ctx context.Context, path string, w io.Writer) {
	var off int64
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
