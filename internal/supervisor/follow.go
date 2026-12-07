package supervisor

import (
	"bytes"
	"context"
	"io"
	"os"
	"time"
)

const (
	maxLogBytes   = 10 << 20 // 10 MiB
	tailChunkSize = 32 << 10 // 32 KiB
)

func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil {
		return 0
	}
	return st.Size()
}

// rotateLog moves path to path+".1" (replacing any previous backup) when its
// size is at least maxBytes.
func rotateLog(path string, maxBytes int64) error {
	if maxBytes <= 0 {
		return nil
	}
	st, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if st.Size() < maxBytes {
		return nil
	}
	return os.Rename(path, path+".1")
}

// streamFile copies path to w and returns the number of bytes written (the
// file offset reached), avoiding buffering the entire file in memory.
func streamFile(path string, w io.Writer) (int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	return io.Copy(w, f)
}

// tailFile reads the last n lines from path (or the entire file when n <= 0)
// and returns the bytes alongside the file offset at the end of the read.
func tailFile(path string, n int) ([]byte, int64, error) {
	return tailFileChunked(path, n, tailChunkSize)
}

func tailFileChunked(path string, n int, chunkSize int64) ([]byte, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()

	if n <= 0 {
		data, err := io.ReadAll(f)
		if err != nil {
			return nil, 0, err
		}
		return data, int64(len(data)), nil
	}

	st, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	endOff := st.Size()
	if endOff == 0 {
		return nil, 0, nil
	}
	if chunkSize <= 0 {
		chunkSize = tailChunkSize
	}

	var chunks [][]byte
	totalLen := 0
	found := 0
	pos := endOff
	firstChunk := true

	for pos > 0 {
		readStart := pos - chunkSize
		if readStart < 0 {
			readStart = 0
		}
		readLen := pos - readStart
		buf := make([]byte, readLen)
		nr, err := f.ReadAt(buf, readStart)
		if err != nil && err != io.EOF {
			return nil, 0, err
		}
		if nr == 0 {
			if firstChunk {
				if readStart == 0 {
					return nil, 0, nil
				}
				st, statErr := f.Stat()
				if statErr != nil {
					return nil, 0, statErr
				}
				if st.Size() < pos {
					endOff = st.Size()
					pos = endOff
					continue
				}
			}
			break
		}
		chunk := buf[:nr]
		if firstChunk && int64(nr) < readLen {
			endOff = readStart + int64(nr)
		}

		searchEnd := len(chunk)
		if firstChunk && chunk[len(chunk)-1] == '\n' {
			searchEnd--
		}
		firstChunk = false

		cut := -1
		for searchEnd > 0 {
			idx := bytes.LastIndexByte(chunk[:searchEnd], '\n')
			if idx < 0 {
				break
			}
			found++
			if found == n {
				cut = idx + 1
				break
			}
			searchEnd = idx
		}

		if cut >= 0 {
			tail := chunk[cut:]
			if len(tail) > 0 {
				chunks = append(chunks, tail)
				totalLen += len(tail)
			}
			break
		}

		chunks = append(chunks, chunk)
		totalLen += len(chunk)
		pos = readStart
	}

	if len(chunks) == 0 {
		return nil, endOff, nil
	}
	if len(chunks) == 1 {
		return chunks[0], endOff, nil
	}
	out := make([]byte, totalLen)
	off := 0
	for i := len(chunks) - 1; i >= 0; i-- {
		off += copy(out[off:], chunks[i])
	}
	return out, endOff, nil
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
		if st, err := f.Stat(); err == nil && st.Size() < startOff {
			startOff = 0
		}
	}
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
