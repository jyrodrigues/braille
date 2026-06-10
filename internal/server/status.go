// Host-operator diagnostics: "who is connected?" for the person at the host
// keyboard (PROTOCOL.md §8). The active instance's identity — its `servername`
// (the v:servername socket path) and `cwd` — is HOST-ONLY and must NEVER reach the
// VM (architecture invariant #3 / PROTOCOL.md §1, §7 "no socket discovery"). That
// is why there is deliberately NO `/status` HTTP endpoint: the daemon binds the host
// gateway IP, not loopback, so any endpoint would be VM-reachable. Instead the
// running daemon mirrors its ActiveInstance to a per-port FILE under the cache dir on
// every register/clear (wired as State's onChange in daemon.go::Main), and a separate
// short-lived `braille-server --status` invocation reads that file. No new VM-facing
// surface is added — `/tools` and `/call` stay the only endpoints the VM can reach.
//
// Ported from server/braille_server/daemon.py (_status_path / _write_status_file /
// _print_status) with the SAME observable behavior. The socket-reachable probe lives
// in daemon.go (socketReachable) since the idle-watch also needs it; --status reuses
// it to distinguish a live instance from one that exited without deregistering (a
// crash can leave a stale socket *file* that no longer accepts a connect →
// ECONNREFUSED), exactly as Python's _socket_reachable did.
package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"time"
)

// statusFileData is the on-disk shape of the per-port status file:
// {servername, cwd, registered_at}. RegisteredAt is a pointer so a reader can tell a
// missing/non-numeric value (skip the registered/idle lines) from a real one — mirrors
// Python's isinstance(registered_at, (int, float)) guard.
type statusFileData struct {
	Servername   string   `json:"servername"`
	Cwd          string   `json:"cwd"`
	RegisteredAt *float64 `json:"registered_at"`
}

// statusPath is the per-port status file under the cache dir, mirroring pidfilePath so
// it tracks the right daemon (one daemon per listen port → one status file per port).
func statusPath(port int) string {
	return filepath.Join(cacheDir(), fmt.Sprintf("braille-server-%d.status", port))
}

// writeStatusFile mirrors (or clears) the active-instance identity for `--status`.
// Best-effort and BOUND AS State.onChange, so it runs on the request thread: a failure
// here must never disturb request handling, hence every filesystem error is swallowed
// (logged at debug only). A nil instance removes the file (deregister/clear); a non-nil
// one is written atomically via a temp file + rename so a concurrent `--status` reader
// never sees a half-written file. registered_at is stored as whole unix seconds (the
// instance's wall-clock RegisteredAt) — enough for the idle/registered display, where
// Python kept sub-second float precision it never showed.
func writeStatusFile(path string, inst *ActiveInstance) {
	if inst == nil {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			slog.Default().Debug("could not remove status file", "path", path, "err", err)
		}
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		slog.Default().Debug("could not create status dir", "path", path, "err", err)
		return
	}
	payload, err := json.Marshal(map[string]any{
		"servername":    inst.Servername,
		"cwd":           inst.Cwd,
		"registered_at": inst.RegisteredAt.Unix(),
	})
	if err != nil {
		slog.Default().Debug("could not marshal status", "err", err)
		return
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, payload, 0o644); err != nil {
		slog.Default().Debug("could not write status tmp", "path", tmp, "err", err)
		return
	}
	if err := os.Rename(tmp, path); err != nil { // atomic swap on the same filesystem
		slog.Default().Debug("could not rename status file", "path", path, "err", err)
		_ = os.Remove(tmp)
	}
}

// printStatus writes the active-instance diagnostic for the host operator to w and
// ALWAYS returns 0. It reads the per-port status file the running daemon maintains and
// probes the recorded socket, so a daemon that died (or an instance that vanished)
// reads as unreachable rather than as falsely connected. With no file / no instance it
// prints the no-instance line. Takes an io.Writer (not stdout directly) so tests can
// capture the output; daemon.go::Main passes os.Stdout.
func printStatus(port int, w io.Writer) int {
	data, err := os.ReadFile(statusPath(port))
	if err != nil {
		data = nil // missing/unreadable file → treated as no active instance
	}

	var payload statusFileData
	have := len(bytes.TrimSpace(data)) > 0 &&
		json.Unmarshal(data, &payload) == nil &&
		payload.Servername != ""
	if !have {
		fmt.Fprintln(w, "braille-server: no active instance is registered.")
		return 0
	}

	reachable := socketReachable(payload.Servername, socketProbeTimeout)
	fmt.Fprintf(w, "servername: %s\n", payload.Servername)
	fmt.Fprintf(w, "cwd:        %s\n", payload.Cwd)
	if payload.RegisteredAt != nil {
		regAt := time.Unix(int64(*payload.RegisteredAt), 0)
		idle := time.Since(regAt)
		if idle < 0 {
			idle = 0
		}
		fmt.Fprintf(w, "registered: %s\n", regAt.Format("2006-01-02 15:04:05"))
		fmt.Fprintf(w, "idle:       %.0fs (since register)\n", idle.Seconds())
	}
	if reachable {
		fmt.Fprintln(w, "socket:     reachable")
	} else {
		fmt.Fprintln(w, "socket:     unreachable (instance gone?)")
	}
	return 0
}
