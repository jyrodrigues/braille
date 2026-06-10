package server

// integration_test.go is the cross-cutting, end-to-end half of the server's test
// suite (the Go analogue of test_app.py's `test_live_nvim_*`). Unlike router_test.go,
// which drives the handlers with a scripted fake nvim, this file exercises the WHOLE
// host-side Go chain against a REAL headless NeoVim with the real `braille.nvim`
// plugin loaded:
//
//	HTTP (net/http) -> Router -> nvimrpc.Client (msgpack-RPC) -> plugin Lua -> envelope
//
// It is the only test that runs the real msgpack-RPC connector against a real NeoVim,
// so it catches contract drift the fake-nvim unit tests cannot (wire encoding of
// exec_lua args, decode of the live manifest/state, the §6.0 shape the plugin emits).
//
// Skip-gated (matching Python's PLUGIN_READY skipif): it runs only when an `nvim`
// binary is on PATH AND the plugin's rpc.lua is present. `plugin/` is read-only here.

import (
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"braille/internal/nvimrpc"
)

// liveNvimDeps resolves the absolute plugin dir and skips the test unless both a real
// `nvim` binary and the plugin's rpc.lua are available — the Go mirror of test_app.py's
// `@pytest.mark.skipif(not PLUGIN_READY)` plus an nvim-on-PATH check.
func liveNvimDeps(t *testing.T) (pluginDir string) {
	t.Helper()
	if _, err := exec.LookPath("nvim"); err != nil {
		t.Skip("nvim binary not on PATH — skipping live-nvim integration test")
	}
	dir, err := filepath.Abs(filepath.Join("..", "..", "plugin"))
	if err != nil {
		t.Fatalf("resolve plugin dir: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "lua", "braille", "rpc.lua")); err != nil {
		t.Skipf("plugin rpc.lua not present (%v) — skipping live-nvim integration test", err)
	}
	return dir
}

// startHeadlessNvim launches `nvim --headless --listen <sock>` with the braille plugin
// on the runtimepath and `setup({})` run, rooted at cwd — mirroring the subprocess the
// Python live test spawns. It blocks (up to ~10s) until the plugin answers a real
// manifest() over the connector, so callers can assert immediately, then returns the
// socket path. The nvim process and its temp dir are cleaned up via t.Cleanup.
func startHeadlessNvim(t *testing.T, pluginDir string, client *nvimrpc.Client) (socket, cwd string) {
	t.Helper()
	// A SHORT temp dir: the unix socket path must stay under the ~108-byte sun_path
	// limit, which t.TempDir's long names would blow (same reason as liveUnixSocket).
	dir, err := os.MkdirTemp("", "brl-int")
	if err != nil {
		t.Fatalf("temp dir: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	socket = filepath.Join(dir, "nvim.sock")
	cwd = dir

	cmd := exec.Command(
		"nvim", "--headless",
		"--listen", socket,
		"--cmd", "set rtp+="+pluginDir,
		"-c", "lua require('braille').setup({})",
	)
	cmd.Dir = cwd
	// Discard nvim's chatter; --headless still writes the occasional message.
	cmd.Stdout = nil
	cmd.Stderr = nil
	if err := cmd.Start(); err != nil {
		t.Fatalf("start nvim: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	// Wait for nvim to come up AND the plugin to load by probing the real connector
	// directly (NOT through the router, so a transient pre-ready failure doesn't clear
	// the active slot). A successful manifest() means the whole RPC + Lua path is live.
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		res, err := client.ExecLua(socket, manifestLua)
		if err == nil {
			if arr, ok := res.([]any); ok && len(arr) > 0 {
				return socket, cwd
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("headless nvim never became ready (no live manifest within 10s)")
	return "", ""
}

// TestLiveNvimManifestAndGetStateThroughFullChain is the cross-process parity test
// (Go analogue of test_app.py::test_live_nvim_manifest_and_get_state). It registers a
// real headless NeoVim, then drives GET /tools and POST /call over the real net/http
// server, asserting the live manifest carries get_state and that /call get_state
// returns a §6.0 state object whose `root` is the instance cwd — proving the manifest
// and the envelope survive the entire router -> nvimrpc -> plugin -> envelope round trip.
func TestLiveNvimManifestAndGetStateThroughFullChain(t *testing.T) {
	pluginDir := liveNvimDeps(t)

	client := nvimrpc.New()
	t.Cleanup(client.CloseAll)
	socket, cwd := startHeadlessNvim(t, pluginDir, client)

	state := NewState()
	state.Register(socket, cwd)
	base := newLiveServer(t, state, client)

	// GET /tools — the live manifest must come back connected, with get_state present
	// (it is always-on / unlockable, so it is the stable anchor to assert on).
	status, tools, _ := getJSON(t, base+"/tools")
	if status != 200 || tools["connected"] != true {
		t.Fatalf("live /tools: status=%d body=%v", status, tools)
	}
	names := toolNames(tools["tools"].([]any))
	if !contains(names, "get_state") {
		t.Fatalf("live manifest missing get_state: %v", names)
	}

	// POST /call get_state — the envelope rides back up the whole chain. Assert ok and
	// the §6.0 shape, with root resolving to the instance cwd (Python asserts the same).
	status, env, _ := postJSON(t, base+"/call", `{"tool":"get_state","args":{}}`)
	if status != 200 || env["ok"] != true {
		t.Fatalf("live /call get_state: status=%d body=%v", status, env)
	}
	result, ok := env["result"].(map[string]any)
	if !ok {
		t.Fatalf("get_state result is not a state object: %v", env["result"])
	}
	assertStateShape(t, result)
	if !rootMatches(result["root"], cwd) {
		t.Fatalf("state root = %v, want %s (or its realpath)", result["root"], cwd)
	}
}

// TestLiveNvimConcurrentCallsAllSucceed locks in the non-starvation simplification at
// the integration boundary (the router-level guard is TestConcurrentCallDoesNotStarve
// OtherClient): with the real net/http server + the connector's single-socket
// serialization, several concurrent clients each get a correct get_state — proving the
// concurrent server + serialized nvim socket carry the full chain without corruption or
// deadlock, no Python in the loop.
func TestLiveNvimConcurrentCallsAllSucceed(t *testing.T) {
	pluginDir := liveNvimDeps(t)

	client := nvimrpc.New()
	t.Cleanup(client.CloseAll)
	socket, cwd := startHeadlessNvim(t, pluginDir, client)

	state := NewState()
	state.Register(socket, cwd)
	base := newLiveServer(t, state, client)

	const n = 8
	type res struct {
		ok  bool
		err error
	}
	out := make(chan res, n)
	for i := 0; i < n; i++ {
		go func() {
			status, env, _ := postJSON(t, base+"/call", `{"tool":"get_state","args":{}}`)
			out <- res{ok: status == 200 && env["ok"] == true}
		}()
	}
	for i := 0; i < n; i++ {
		select {
		case r := <-out:
			if !r.ok {
				t.Fatalf("a concurrent get_state failed: %+v", r)
			}
		case <-time.After(15 * time.Second):
			t.Fatal("concurrent get_state calls did not all complete (possible starvation/deadlock)")
		}
	}
}

// newLiveServer serves the real Router (real connector) on an httptest server and
// returns its base URL; the server is closed via t.Cleanup.
func newLiveServer(t *testing.T, state *State, client *nvimrpc.Client) string {
	t.Helper()
	srv := httptest.NewServer(NewRouter(state, client, discardLogger()))
	t.Cleanup(srv.Close)
	return srv.URL
}

// assertStateShape checks the §6.0 state object carries every contracted key, so a
// live drift in the shape (a renamed/dropped field on the plugin side) fails loudly.
func assertStateShape(t *testing.T, s map[string]any) {
	t.Helper()
	for _, key := range []string{
		"root", "file", "absolute_file", "cursor",
		"visible_range", "line_count", "modified", "unsaved_diff", "buffers",
	} {
		if _, present := s[key]; !present {
			t.Fatalf("§6.0 state object missing key %q: %v", key, s)
		}
	}
	if _, ok := s["cursor"].(map[string]any); !ok {
		t.Fatalf("cursor should be an object, got %T", s["cursor"])
	}
	if _, ok := s["buffers"].([]any); !ok {
		t.Fatalf("buffers should be an array, got %T", s["buffers"])
	}
}

// rootMatches accepts the raw cwd or its symlink-resolved form — the plugin canonicalizes
// the root via fs_realpath, so on a system where the temp dir lives under a symlink (e.g.
// /tmp -> /private/tmp) the reported root is the resolved path.
func rootMatches(got any, cwd string) bool {
	s, ok := got.(string)
	if !ok {
		return false
	}
	if s == cwd {
		return true
	}
	if resolved, err := filepath.EvalSymlinks(cwd); err == nil && s == resolved {
		return true
	}
	return false
}

func contains(haystack []string, needle string) bool {
	for _, s := range haystack {
		if s == needle {
			return true
		}
	}
	return false
}
