package supervisor

import (
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLockFileMutualExclusion(t *testing.T) {
	lockPath := filepath.Join(t.TempDir(), engineLockFile)

	const (
		workers = 8
		iters   = 5
	)
	var (
		active    atomic.Int32
		maxActive atomic.Int32
		total     atomic.Int32
		wg        sync.WaitGroup
	)

	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < iters; j++ {
				unlock, err := lockFile(lockPath)
				if err != nil {
					t.Errorf("lockFile: %v", err)
					return
				}
				cur := active.Add(1)
				for {
					prev := maxActive.Load()
					if cur <= prev || maxActive.CompareAndSwap(prev, cur) {
						break
					}
				}
				time.Sleep(2 * time.Millisecond)
				total.Add(1)
				active.Add(-1)
				unlock()
				// Calling unlock twice must be a safe no-op.
				unlock()
			}
		}()
	}

	close(start)
	wg.Wait()

	if got := maxActive.Load(); got != 1 {
		t.Fatalf("max concurrent lock holders = %d, want 1", got)
	}
	if got := total.Load(); got != workers*iters {
		t.Fatalf("completed critical sections = %d, want %d", got, workers*iters)
	}

	if runtime.GOOS == "darwin" || runtime.GOOS == "linux" {
		st, err := os.Stat(lockPath)
		if err != nil {
			t.Fatalf("stat lock file: %v", err)
		}
		if st.Mode().Perm() != 0o600 {
			t.Fatalf("lock file mode = %o, want 0600", st.Mode().Perm())
		}
	}
}
