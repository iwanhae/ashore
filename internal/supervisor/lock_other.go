//go:build !(darwin || linux)

package supervisor

import "sync"

var (
	fallbackLocksMu sync.Mutex
	fallbackLocks   = map[string]*sync.Mutex{}
)

func lockFile(path string) (func(), error) {
	fallbackLocksMu.Lock()
	mu, ok := fallbackLocks[path]
	if !ok {
		mu = &sync.Mutex{}
		fallbackLocks[path] = mu
	}
	fallbackLocksMu.Unlock()

	mu.Lock()
	var once sync.Once
	return func() {
		once.Do(mu.Unlock)
	}, nil
}
