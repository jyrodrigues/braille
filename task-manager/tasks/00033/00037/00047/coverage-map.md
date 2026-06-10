# Test-parity coverage map — Python suites → Go suites

**Task:** 00047 · Integration & test-parity sweep · 2026-06-10

Audit of every Python test case against the Go port. Conclusion: **full behavioral
parity, no silent gaps.** The one true gap (the live-nvim end-to-end) is now filled by
`internal/server/integration_test.go`. Two Python tests are *intentionally not ported*
because they reproduce a Python-only pynvim/asyncio artifact that the Go architecture
eliminated by construction — their observable concern is covered elsewhere (noted below).

Legend: ✅ ported (behavioral parity) · 🆕 gap filled by this task · ➖ intentionally
not ported (Python-only artifact; concern covered elsewhere).

---

## `server/tests/test_app.py` → `internal/server/{router,integration}_test.go`

| Python test | Go test | |
|---|---|---|
| `test_health_inactive_then_active` | `TestHealthInactiveThenActive` | ✅ |
| `test_register_returns_previous_and_replaces` | `TestRegisterHandlerReturnsPreviousAndReplaces` | ✅ |
| `test_register_missing_fields_is_bad_request` | `TestRegisterMissingFieldsIsBadRequest` | ✅ |
| `test_register_resets_idle_clock` | `TestRegisterHandlerResetsIdleClock` | ✅ |
| `test_deregister_only_clears_matching_servername` | `TestDeregisterOnlyClearsMatchingServername` | ✅ |
| `test_deregister_missing_servername_is_bad_request` | `TestDeregisterMissingServernameIsBadRequest` | ✅ |
| `test_register_logs_identity_at_info` | `TestRegisterLogsIdentityAtInfo` | ✅ |
| `test_deregister_logs_only_on_actual_clear` | `TestDeregisterLogsOnlyOnActualClear` | ✅ |
| `test_dead_socket_clear_logs_at_info` | `TestDeadSocketClearLogsAtInfo` | ✅ |
| `test_tools_no_active_instance` | `TestToolsNoActiveInstance` | ✅ |
| `test_tools_returns_live_manifest` | `TestToolsReturnsLiveManifest` | ✅ |
| `test_tools_dead_socket_clears_slot_and_disconnects` | `TestToolsDeadSocketClearsSlotAndDisconnects` | ✅ |
| `test_call_no_active_instance_synthesizes_envelope` | `TestCallNoActiveInstanceSynthesizesEnvelope` | ✅ |
| `test_call_passes_envelope_through_verbatim` | `TestCallPassesEnvelopeThroughVerbatim` | ✅ |
| `test_call_plugin_errors_pass_through` | `TestCallPluginErrorsPassThrough` | ✅ |
| `test_call_missing_args_defaults_to_empty_dict` | `TestCallMissingArgsDefaultsToEmptyDict` | ✅ |
| `test_call_bad_body_is_bad_request` | `TestCallBadBodyIsBadRequest` | ✅ |
| `test_call_dead_socket_clears_slot_and_reports_no_active_instance` | `TestCallDeadSocketClearsSlotAndReportsNoActiveInstance` | ✅ |
| `test_call_non_dict_plugin_result_becomes_internal_error` | `TestCallNonObjectResultBecomesInternalError` | ✅ |
| `test_http_health` | `TestHTTPHealth` | ✅ |
| `test_http_tools` | `TestHTTPTools` | ✅ |
| `test_http_call` | `TestHTTPCall` | ✅ |
| `test_http_register_deregister_cycle` | `TestHTTPRegisterDeregisterCycle` | ✅ |
| `test_http_unknown_path_404` | `TestHTTPUnknownPath404` | ✅ |
| `test_http_malformed_json_400` | `TestHTTPMalformedJSON400` | ✅ |
| `test_idle_keepalive_connection_does_not_starve_new_client` | `TestConcurrentCallDoesNotStarveOtherClient` | ✅ |
| `test_http_response_forces_connection_close` | — | ➖ |
| `test_live_nvim_manifest_and_get_state` | `TestLiveNvimManifestAndGetStateThroughFullChain` | 🆕 |
| `test_real_attach_through_serve_forever_thread` | — | ➖ |

**➖ `test_http_response_forces_connection_close`** — Python forces `Connection: close`
*only* to stop its single serving thread parking in keep-alive (a pynvim/asyncio main-thread
constraint). Go uses a normal concurrent `net/http` server where keep-alive is correct and
desired; forcing close would be a regression, not parity. The *behavioral* concern (a held
connection must not starve a second client) is `TestConcurrentCallDoesNotStarveOtherClient`.

**➖ `test_real_attach_through_serve_forever_thread`** — a regression guard for the
`ThreadingHTTPServer` + pynvim `set_wakeup_fd` bug, which is a Python-asyncio artifact that
does not exist in Go (own msgpack-RPC connector, no asyncio, no main-thread signal setup —
see `go-migration-findings.md` §"Architecture notes"). The real-attach-through-the-server
concern is covered far more directly by `TestLiveNvimManifestAndGetStateThroughFullChain`
(real nvim through the real net/http server) and `TestLiveNvimConcurrentCallsAllSucceed`.

*Go-only additions (no Python counterpart):* `TestHTTPInternalPanicBecomes500`,
`TestNewRouterServesHealthWithRealClient`, `TestLiveNvimConcurrentCallsAllSucceed`.

---

## `server/tests/test_daemon.py` → `internal/server/{daemon,status}_test.go`

| Python test | Go test | |
|---|---|---|
| `test_args_defaults` | `TestArgsDefaults` | ✅ |
| `test_args_env_overrides_default` | `TestArgsEnvOverridesDefault` | ✅ |
| `test_args_flag_beats_env` | `TestArgsFlagBeatsEnv` | ✅ |
| `test_args_empty_env_treated_as_unset` | `TestArgsEmptyEnvTreatedAsUnset` | ✅ |
| `test_args_status_defaults_off_and_parses` | `TestArgsStatusDefaultsOffAndParses` | ✅ |
| `test_pidfile_lock_is_exclusive` | `TestPidFileLockIsExclusive` | ✅ |
| `test_pidfile_path_is_per_port` | `TestPidfilePathIsPerPort` | ✅ |
| `test_health_ok_true_against_live_server_false_when_down` | `TestHealthOKTrueAgainstLiveServerFalseWhenDown` | ✅ |
| `test_should_self_terminate_only_when_no_active_and_expired` | `TestShouldSelfTerminateOnlyWhenNoActiveAndExpired` | ✅ |
| `test_probe_clears_a_dead_registered_socket` | `TestProbeClearsADeadRegisteredSocket` | ✅ |
| `test_probe_keeps_a_live_registered_socket` | `TestProbeKeepsALiveRegisteredSocket` | ✅ |
| `test_probe_is_a_noop_when_no_instance` | `TestProbeIsANoopWhenNoInstance` | ✅ |
| `test_probe_does_not_reset_idle_clock_for_live_instance` | `TestProbeDoesNotResetIdleClockForLiveInstance` | ✅ |
| `test_status_path_is_per_port` | `TestStatusPathIsPerPort` | ✅ |
| `test_write_status_file_roundtrip_and_clear` | `TestWriteStatusFileRoundtripAndClear` | ✅ |
| `test_state_on_change_mirrors_status_file` | `TestStateOnChangeMirrorsStatusFile` | ✅ |
| `test_socket_reachable_true_for_live_socket_false_otherwise` | `TestSocketReachableTrueForLiveSocketFalseOtherwise` | ✅ |
| `test_print_status_no_instance` | `TestPrintStatusNoInstance` | ✅ |
| `test_main_status_reports_live_instance` | `TestMainStatusReportsLiveInstance` | ✅ |
| `test_main_status_reports_dead_socket` | `TestMainStatusReportsDeadSocket` | ✅ |
| `test_main_self_terminates_when_idle` | `TestMainSelfTerminatesWhenIdle` | ✅ |
| `test_main_self_terminates_after_registered_instance_dies` | `TestMainSelfTerminatesAfterRegisteredInstanceDies` | ✅ |
| `test_main_exits_zero_when_port_already_served` | `TestMainExitsZeroWhenPortAlreadyServed` | ✅ |

*Go-only additions:* `TestMainStatusShortCircuitsBeforeBind`,
`TestRouterExposesNoStatusEndpoint` (asserts the status surface stays a host-only file,
never a VM-facing endpoint — architecture invariant #3).

---

## `mcp/tests/test_shim.py` → `internal/shim/{client,translate,mcp,integration}_test.go` + `internal/config`

| Python test | Go test | |
|---|---|---|
| `test_list_tools_exposes_full_catalog_including_disabled` | `TestFetchToolsExposesFullCatalogIncludingDisabled` | ✅ |
| `test_disabled_tool_is_present_with_marker` | `TestFetchToolsDisabledKeepsNameGainsMarker` | ✅ |
| `test_tool_name_set_is_stable_across_toggle` | `TestFetchToolsNameSetStableAcrossToggle` | ✅ |
| `test_list_tools_disconnected_yields_diagnostic` | `TestFetchToolsDisconnectedYieldsDiagnostic` | ✅ |
| `test_list_tools_unreachable_yields_diagnostic` | `TestFetchToolsUnreachableYieldsDiagnostic` | ✅ |
| `test_plain_ok_returns_state` | `TestPlainOKReturnsState` + `TestDispatchForwardsAndRenders` | ✅ |
| `test_warning_rides_along_with_success` | `TestWarningRidesAlongWithSuccess` | ✅ |
| `test_edit_conflict_is_success_shaped_with_diff` | `TestEditConflictIsSuccessShapedWithDiff` | ✅ |
| `test_tool_disabled_message` | `TestFatalCodeMessages/tool_disabled` | ✅ |
| `test_tool_unknown_message` | `TestFatalCodeMessages/tool_unknown` | ✅ |
| `test_path_escape_message` | `TestFatalCodeMessages/path_escape` | ✅ |
| `test_no_active_instance_message` | `TestFatalCodeMessages/no_active_instance` | ✅ |
| `test_server_unreachable_does_not_crash` | `TestDispatchServerUnreachableDoesNotCrash` + `TestFatalCodeMessages/server_unreachable` | ✅ |
| `test_unknown_error_code_is_generic_not_crash` | `TestUnknownErrorCodeIsGeneric` | ✅ |
| `test_diagnostic_tool_call_reports_state_when_connected` | `TestDispatchDiagnosticReportsStateWhenConnected` | ✅ |
| `test_unknown_warning_passes_through` | `TestUnknownWarningPassesThrough` | ✅ |
| `test_config_from_env_defaults` | `TestFromEnvDefaults` + `TestClientTargetsConfiguredHostPort/defaults` | ✅ |
| `test_config_from_env_overrides_and_bad_port` | `TestFromEnvOverrides` + `TestFromEnvBadPort` + `TestClientTargetsConfiguredHostPort/{overrides,bad_port_falls_back}` | ✅ |

*Go-only additions:* `TestFetchToolsConnectedButEmptyYieldsDiagnostic`,
`TestDispatchDiagnosticWhenUnreachable`, `TestServerListToolsOverSession` /
`TestServerCallToolOverSession` (the middleware-built MCP server over a real in-memory
session), `TestCallNilArgsSendsEmptyObject`, `TestCallErrorCodesPassThrough`,
`TestFromEnvEmptyIsUnset`, `TestBaseURL`, `TestFromEnvUsesProcessEnv`.

---

## New integration tests added by this task

| Test | What it proves | File |
|---|---|---|
| `TestLiveNvimManifestAndGetStateThroughFullChain` | Real headless nvim + real plugin driven over real `net/http` → `Router` → `nvimrpc` (msgpack-RPC) → plugin Lua → envelope: `/tools` carries the live manifest, `/call get_state` returns a §6.0 state object with `root` = cwd. The only test exercising the real connector against a real NeoVim. | `internal/server/integration_test.go` |
| `TestLiveNvimConcurrentCallsAllSucceed` | Non-starvation at the integration boundary: many concurrent clients each get a correct `get_state` through the concurrent server + serialized nvim socket. | `internal/server/integration_test.go` |
| `TestFullChainListToolsCarriesManifest` | Shim `fetchTools` → real HTTP → real server → real msgpack-RPC → fake nvim: the §4.4 stable full catalog (disabled `reload` kept + marked) survives both hops. No Python. | `internal/shim/integration_test.go` |
| `TestFullChainGetStateRendersThroughEntireStack` | A success envelope crosses the HTTP + msgpack-RPC hops and is translated to Claude prose with its JSON payload. | `internal/shim/integration_test.go` |
| `TestFullChainEnvelopeTaxonomyCrossesTheWire` | warning-rides-along, edit_conflict-with-diff, and fatal tool_disabled/tool_unknown all survive the full chain and render correctly. | `internal/shim/integration_test.go` |
| `TestFullChainServesConcurrentClients` | End-to-end non-starvation: many shim clients dispatching at once are all serviced through the concurrent net/http server + serialized socket. | `internal/shim/integration_test.go` |

## Result

`go test ./...` is green; `go test -race` is clean. The live-nvim tests run against the
nvim 0.9.5 on this host and pass; they `t.Skip` cleanly when no `nvim` binary or
`plugin/lua/braille/rpc.lua` is present. No production Go code was changed — the port was
already at full parity; this task only added the integration layer and this audit.
