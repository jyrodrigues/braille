// The single-instance guard (PROTOCOL.md §8): a per-port pidfile under the cache
// dir, held with an exclusive advisory flock for the daemon's whole lifetime so two
// `:Braille` calls never spawn two servers. The *lock* — not the file's contents — is
// the guard: the kernel drops it automatically when the holder dies, so a crashed
// daemon never wedges the next start; only a stale file remains, which we re-lock and
// overwrite. Ported from server/braille_server/daemon.py::PidFileLock with the SAME
// observable behavior: Acquire returns false (not an error) when another live process
// holds the lock, so the caller can exit 0 quietly.
package server

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
)

// PidFileLock is an exclusive flock on a pidfile, held for the process lifetime.
// Acquire reports contention as a boolean rather than an error so the daemon can
// exit 0 on a duplicate launch. All methods are mutex-guarded so the lifecycle code
// and a stray double-call never race on the file handle.
type PidFileLock struct {
	path string
	mu   sync.Mutex
	file *os.File // non-nil only while the lock is held
}

// NewPidFileLock builds a lock over path (created on Acquire). It does not touch the
// filesystem until Acquire.
func NewPidFileLock(path string) *PidFileLock {
	return &PidFileLock{path: path}
}

// Acquire takes the exclusive, non-blocking flock. It returns true when this process
// now holds it, or false when another live process already does (LOCK_NB → EWOULDBLOCK)
// or the file could not be opened. A held lock re-Acquires as a no-op true. The kernel
// releases the flock if we die, so a stale file from a crashed daemon is simply
// re-locked here and overwritten by WritePid.
func (l *PidFileLock) Acquire() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file != nil {
		return true
	}
	_ = os.MkdirAll(filepath.Dir(l.path), 0o755)
	f, err := os.OpenFile(l.path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return false
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return false
	}
	l.file = f
	return true
}

// WritePid records our pid in the file (diagnostics only — the flock, not the
// contents, is the guard). A no-op when the lock isn't held. Truncates first so a
// re-locked stale file doesn't keep a dead pid's trailing bytes.
func (l *PidFileLock) WritePid() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	_ = l.file.Truncate(0)
	_, _ = l.file.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0)
	_ = l.file.Sync()
}

// Release unlinks the pidfile, drops the flock, and closes the handle. Idempotent: a
// no-op when the lock isn't held.
func (l *PidFileLock) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return
	}
	f := l.file
	l.file = nil
	_ = os.Remove(l.path)
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
	_ = f.Close()
}

// pidfilePath is the per-port pidfile under the cache dir, so single-instance is
// enforced per listen port (a daemon on :8801 doesn't block one on :9001).
func pidfilePath(port int) string {
	return filepath.Join(cacheDir(), fmt.Sprintf("braille-server-%d.pid", port))
}
