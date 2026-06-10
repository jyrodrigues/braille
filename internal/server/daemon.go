// The lifecycle owner — CLI entry point, single-instance guard, idle self-kill
// (PROTOCOL.md §3, §8). `braille-server` is auto-started *detached* by the plugin
// (`:Braille` → spawn via setup({server_cmd=...})) so it must be a well-mannered
// daemon: idempotent (two `:Braille` calls never spawn two servers) and
// self-cleaning (exit once no instance has been live for a while). This wires the
// pure pieces — State (state.go), the Router (router.go), and the nvim connector
// (internal/nvimrpc) — into a running process.
//
// Ported from server/braille_server/daemon.py with the SAME observable behavior,
// minus the Python contortions: app.py's single-thread/main-thread/set_wakeup_fd
// constraints came from pynvim's asyncio signal handlers, which our own connector
// doesn't have, so the watcher and signal handling are plain goroutines here (see
// go-migration-findings.md §"Architecture notes"). The idle-watch liveness probe is
// still a raw AF_UNIX dial — cheap, thread-safe, and authoritative against a stale
// socket *file* a crashed instance can leave behind.
//
// The host-only `--status` diagnostics + status-file mirror live in status.go: `--status`
// short-circuits before any side effects to print the active instance, and the daemon
// constructs State with a status-file writer plugged into the onChange hook so the file
// mirror updates on every register/deregister/clear (see Main).
package server

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"braille/internal/config"
	"braille/internal/nvimrpc"
)

const (
	defaultIdleTimeout = 300.0  // seconds, PROTOCOL.md §3
	defaultLogLevel    = "info" // PROTOCOL.md §3

	// The watcher samples the idle clock on this cadence: capped at ~10s
	// (PROTOCOL.md §8) but halved for short timeouts so a small --idle-timeout
	// (e.g. in tests) still exits promptly, with a 0.5s floor.
	maxCheckInterval = 10.0 // seconds
	minCheckInterval = 0.5  // seconds

	healthProbeTimeout = 500 * time.Millisecond
	socketProbeTimeout = 500 * time.Millisecond
	shutdownTimeout    = 5 * time.Second
)

// args is the parsed daemon configuration (PROTOCOL.md §3). idleTimeout is seconds
// (a float, matching --idle-timeout's argparse type) so the predicate compares it
// directly against State.IdleSeconds().
type args struct {
	host        string
	port        int
	idleTimeout float64
	logLevel    string
	status      bool
}

// parseArgs parses the daemon flags with precedence flag > env > default: the
// host/port flag *defaults* are seeded from config.FromEnv (BRAILLE_HOST/BRAILLE_PORT,
// empty treated as unset), so an explicit flag always wins, exactly like argparse
// seeding defaults from the environment. --idle-timeout/--log-level are flag-only
// (no documented env); --status is the host-only diagnostic handled in status.go.
func parseArgs(argv []string) (args, error) {
	cfg := config.FromEnv() // the env layer: flag-only defaults fall back to these
	var a args
	fs := flag.NewFlagSet("braille-server", flag.ContinueOnError)
	fs.StringVar(&a.host, "host", cfg.Host, "Bind address (default: $BRAILLE_HOST or 127.0.0.1).")
	fs.IntVar(&a.port, "port", cfg.Port, "Listen port (default: $BRAILLE_PORT or 8801).")
	fs.Float64Var(&a.idleTimeout, "idle-timeout", defaultIdleTimeout,
		"Self-terminate after this many seconds with no live instance (default: 300).")
	fs.StringVar(&a.logLevel, "log-level", defaultLogLevel,
		"Log verbosity: debug|info|warning|error|critical (default: info).")
	fs.BoolVar(&a.status, "status", false,
		"Host-operator diagnostic: print the active instance for --port and exit. "+
			"Reads the daemon's status file; never queries the VM-facing API.")
	if err := fs.Parse(argv); err != nil {
		return args{}, err
	}
	return a, nil
}

// ── Cache dir, logging ────────────────────────────────────────────────────────────

// cacheDir is the Braille cache dir: $XDG_CACHE_HOME/braille else ~/.cache/braille.
// Holds the per-port pidfile and the daemon logfile — both useful because the plugin
// spawns the daemon detached, with no terminal to watch.
func cacheDir() string {
	base := os.Getenv("XDG_CACHE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			home = "."
		}
		base = filepath.Join(home, ".cache")
	}
	return filepath.Join(base, "braille")
}

// setupLogging builds the daemon logger: stderr always, plus a best-effort logfile at
// <cache>/braille-server.log. A read-only (or absent) cache dir must NOT stop the
// daemon — on any file error we fall back to stderr only. The returned logger is also
// installed as slog's default so any incidental slog use shares the configuration.
func setupLogging(levelName string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: parseLevel(levelName)}
	var w io.Writer = os.Stderr
	if f, err := openLogFile(); err == nil {
		w = io.MultiWriter(os.Stderr, f) // same lines to stderr and the host logfile
	}
	logger := slog.New(slog.NewTextHandler(w, opts))
	slog.SetDefault(logger)
	return logger
}

// openLogFile opens (append/create) the daemon logfile under the cache dir. Returns
// an error the caller swallows — logging to a file is a convenience, never a hard
// requirement (PROTOCOL.md §8 logfile is host-only and best-effort).
func openLogFile() (*os.File, error) {
	dir := cacheDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return os.OpenFile(filepath.Join(dir, "braille-server.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
}

// parseLevel maps the PROTOCOL.md §3 log-level names onto slog levels. slog has no
// distinct "critical", so it folds into Error; an unknown name falls back to Info.
func parseLevel(name string) slog.Level {
	switch strings.ToLower(name) {
	case "debug":
		return slog.LevelDebug
	case "info":
		return slog.LevelInfo
	case "warning", "warn":
		return slog.LevelWarn
	case "error", "critical":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ── Single-instance pre-bind probe (PROTOCOL.md §8) ───────────────────────────────

// healthOK reports whether host:port already answers GET /health with 200 {"ok":true}.
// It makes the common "second :Braille" path exit 0 *without binding*: if a server
// already serves this port, this daemon is redundant. A wildcard/empty bind host is
// probed on loopback (you can't connect *to* 0.0.0.0).
func healthOK(host string, port int, timeout time.Duration) bool {
	probeHost := host
	switch host {
	case "0.0.0.0", "::", "":
		probeHost = "127.0.0.1"
	}
	url := fmt.Sprintf("http://%s/health", net.JoinHostPort(probeHost, strconv.Itoa(port)))
	client := &http.Client{Timeout: timeout}
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return false
	}
	return body.OK
}

// ── Idle self-termination (PROTOCOL.md §8) ────────────────────────────────────────

// socketReachable reports whether servername (a host-local AF_UNIX socket) accepts a
// connect. A raw dial — no connector, off the serving path — is the authoritative,
// side-effect-free liveness check: a crashed instance can leave a stale socket *file*
// that no longer accepts a connection, which an os.Stat would miss but a connect won't.
func socketReachable(servername string, timeout time.Duration) bool {
	if servername == "" {
		return false
	}
	conn, err := net.DialTimeout("unix", servername, timeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// shouldSelfTerminate is true when no instance is registered and the idle clock has
// expired. A registered instance keeps the daemon alive; its slot is cleared either
// reactively by a failed /tools or /call (router.go) or proactively by probeLiveness,
// after which the clock — last reset at that instance's last reach — runs out.
func shouldSelfTerminate(state *State, idleTimeout float64) bool {
	return state.Active() == nil && state.IdleSeconds() >= idleTimeout
}

// probeLiveness clears the active slot if its registered socket no longer answers.
// Without this, a NeoVim that quit without /deregister is only noticed *reactively* on
// the next /tools or /call; if Claude never calls again the slot stays "active" forever
// and the daemon never reaps itself (orphan pinning the port). Probing here makes
// detection proactive — once cleared, shouldSelfTerminate takes over unchanged.
//
// Deliberately does NOT Touch the idle clock on success: a liveness probe is not user
// activity. A registered+reachable instance already keeps the daemon alive (the
// predicate requires active==nil), so touching would only push back the reap once the
// instance finally dies — the clock should reflect the last *real* reach, not the probe.
func probeLiveness(state *State, logger *slog.Logger) {
	active := state.Active()
	if active == nil {
		return
	}
	if !socketReachable(active.Servername, socketProbeTimeout) {
		state.Clear()
		logger.Info("active instance socket unreachable on idle-watch — cleared",
			"servername", active.Servername)
	}
}

// checkInterval is the watcher cadence: min(10s, max(0.5s, idle/2)).
func checkInterval(idleTimeout float64) time.Duration {
	secs := min(maxCheckInterval, max(minCheckInterval, idleTimeout/2.0))
	return time.Duration(secs * float64(time.Second))
}

// idleWatch is the background loop: each tick probes the registered instance (clearing
// a silently-dead one) then self-terminates once idle past the timeout. It stops when
// ctx is cancelled (clean shutdown via signal) so it never outlives the server.
func idleWatch(ctx context.Context, state *State, srv *http.Server, idleTimeout float64, logger *slog.Logger) {
	ticker := time.NewTicker(checkInterval(idleTimeout))
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probeLiveness(state, logger) // clear a silently-dead instance before checking idle
			if shouldSelfTerminate(state, idleTimeout) {
				logger.Info("no active instance — self-terminating", "idle_timeout", idleTimeout)
				// Shutdown blocks until Serve returns; we are NOT the serving
				// goroutine, but dispatch it so this watcher returns promptly.
				go shutdownServer(srv)
				return
			}
		}
	}
}

// shutdownServer gracefully drains the HTTP server with a bounded deadline.
func shutdownServer(srv *http.Server) {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	_ = srv.Shutdown(ctx)
}

// run serves on ln until shutdown (idle timeout or SIGTERM/SIGINT), then tears
// everything down: stop the watcher and signal handler, drain the server, and close
// the nvim connector. It returns nil on a clean shutdown (Serve → ErrServerClosed) and
// the underlying error on an unexpected serve failure.
func run(srv *http.Server, ln net.Listener, state *State, nvim *nvimrpc.Client, idleTimeout float64, logger *slog.Logger) error {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(sigCh)
	go func() {
		select {
		case sig := <-sigCh:
			logger.Info("received signal — shutting down", "signal", sig.String())
			shutdownServer(srv)
		case <-ctx.Done():
		}
	}()

	watchDone := make(chan struct{})
	go func() {
		defer close(watchDone)
		idleWatch(ctx, state, srv, idleTimeout, logger)
	}()

	err := srv.Serve(ln)
	cancel()    // stop the signal handler + idle watch
	<-watchDone // let the watcher unwind before we close the connector
	nvim.CloseAll()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// ── Entry point ───────────────────────────────────────────────────────────────────

// Main starts the daemon and returns the process exit code (0 on a clean run or a
// no-op duplicate launch). The order mirrors daemon.py::main: --status short-circuits
// before any side effects; a /health probe makes a redundant launch exit 0 without
// binding; the pidfile lock guards the start-time race; an EADDRINUSE on bind is the
// final race backstop (also exit 0).
func Main(argv []string) int {
	a, err := parseArgs(argv)
	if err != nil {
		return 2 // flag package already printed usage/the error to stderr
	}

	// --status is a short-lived host-operator query, not a daemon start: print the
	// active instance from the status file and exit BEFORE any logging/lock/bind side
	// effects. It must never bind a port or spawn a daemon (status.go).
	if a.status {
		return printStatus(a.port, os.Stdout)
	}

	logger := setupLogging(a.logLevel)

	// Already serving this port? Then we are redundant — exit without binding (§8).
	if healthOK(a.host, a.port, healthProbeTimeout) {
		logger.Info("braille-server already healthy — nothing to do", "host", a.host, "port", a.port)
		return 0
	}

	// Single-instance lock guards the start-time race (two :Braille before either is up).
	lock := NewPidFileLock(pidfilePath(a.port))
	if !lock.Acquire() {
		logger.Info("another braille-server is starting — exiting", "port", a.port)
		return 0
	}
	defer lock.Release()

	// Bind explicitly so EADDRINUSE (a daemon that came up between the /health probe and
	// here) is the race backstop: exit 0 and leave that daemon owning the port.
	addr := net.JoinHostPort(a.host, strconv.Itoa(a.port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			logger.Info("port already bound — exiting", "port", a.port)
			return 0
		}
		logger.Error("failed to bind", "addr", addr, "err", err)
		return 1
	}

	// Mirror the active instance to the host-only status file on every register/clear:
	// the daemon owns the State, so its onChange keeps `--status` honest (status.go).
	sPath := statusPath(a.port)
	state := NewState(WithOnChange(func(inst *ActiveInstance) { writeStatusFile(sPath, inst) }))
	nvim := nvimrpc.New()
	srv := &http.Server{Handler: NewRouter(state, nvim, logger)}

	lock.WritePid()
	logger.Info("braille-server listening", "host", a.host, "port", a.port, "idle_timeout", a.idleTimeout)

	err = run(srv, ln, state, nvim, a.idleTimeout, logger)
	// Clean exit of the owning daemon: drop our stale identity so `--status` stays honest.
	writeStatusFile(sPath, nil)
	if err != nil {
		logger.Error("server error", "err", err)
		return 1
	}
	return 0
}
