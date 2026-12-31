
# Implementation notes

## 2026-11-30 Interactive process-tree ownership

- StartStdio returns raw stdin/stdout pipes plus the same lifecycle Handle used by bounded commands. The Handle closes interactive endpoints before Done. Linux forwards stdin through the existing guardian; protocol stdout bypasses log capture and redaction.
- Windows replaces suspended creation / post-start assignment / thread enumeration with native CreateProcess and PROC_THREAD_ATTRIBUTE_JOB_LIST. This requires Windows 10 / Server 2016 or later and fails closed if attributes or jobs cannot be configured. The Job handle is noninheritable; only duplicated stdio handles enter the explicit inherited-handle list.
- Wait is still executed exactly once, shared by all Handle waiters. Native Windows process waits set command exit state directly rather than calling exec.Cmd.Wait for a command not started through Cmd.Start.
- Windows cleanup polls Job accounting until active-process count reaches zero, with a bounded error on failure. Kill-on-close remains the owner-death safeguard, including nested owned Jobs.
- CleanupError distinguishes requested cancellation from independent termination, drain, job and log-release failures. Callers must observe Done/Wait before treating cleanup as complete.
- Linux retains the guardian/process-group contract; other Unix systems retain process-group cleanup and do not acquire Windows-style owner-death guarantees. Detached/session-escaping descendants are outside those existing Unix guarantees.
- Windows rollback regressions inject job creation and configuration failures, verify configured handle rollback, and ensure invalid job association never launches a command.
- Verification results and platform limits are recorded below.

### Verification and limits

- Windows processrunner targeted package tests, race and vet pass. Final coverage is 84.7% after adding setup-handle release failure propagation and rollback (the earlier run was 86.1%). The Semantic lifecycle suite independently exercises nested Jobs, abruptly killed owners, launcher-first exit, ignored shutdown and raw protocol stdio through this API.
- Linux, Darwin and FreeBSD processrunner cross-builds pass with CGO disabled. This does not validate native Unix timing or kernel behavior; existing Unix ownership limits are unchanged.
- CI obtains the shared fixture from the independent Vulndemo checkout via PROCESSKIT_LIFECYCLE_FIXTURE. No fixture copy is embedded in processkit. Remote CI is pending publication of the local commits.
- Startup rollback closes configured Jobs and stdio on failures. Native Windows exit observation closes its own process handle and records release failures; force-termination errors remain separately observable through CleanupError.
- API release is pending: local Semantic uses the adjacent processkit source through its explicit replace/workspace entry. No tag or remote publish is performed by this task.

## 2026-11-30 lifecycle follow-up review

- Restored the exact v0.1.9 Invocation exported layout. Interactive pipes and StartOptions now live in an internal invocationConfig; old positional literals are covered by a compile-time layout regression. Runner and AsyncRunner keep their original method sets.
- Added StartWithOptions / StartStdioWithOptions and Windows Job resource policy before native process creation. CPU and committed-memory enforcement remain job-wide; unsupported platforms reject hard limits explicitly. Final peak commit and root CPU times remain queryable after Job closure.
- Bounded forced-exit and startup rollback waits. ErrExitUnconfirmed survives CleanupError; a background reaper remains if kernel exit cannot yet be observed. Done means the cleanup attempt finished, not unconditional exit confirmation. Windows watcher joins and raw rollback waits are bounded as well.
- Moved the native Job policy assertions from CodeIndex into TestResourceLimitsApplyCommitAndCPU. Existing CodeIndex CPU/memory enforcement and descendant-cancellation regressions remain intact.
- Windows processrunner package race tests pass at 82.8% coverage. Linux/Darwin/FreeBSD cross-builds pass; no new native Unix guarantees are claimed.
- Release candidate v0.1.10 is selected by local consumers with explicit adjacent replacements. Remote publishing and remote CI are separate from local validation.


## 2026-11-30 processkit v0.2.0 API consolidation

- Invocation owns Limits and HideWindow. Run, Start and StartStdio retain distinct execution contracts and share one internal lifecycle implementation. Removed the parallel startup entry points and their redundant options type; no compatibility shims remain.
- This supersedes the v0.1.10 positional-layout compatibility decision. Keyed Invocation literals are required when migrating positional literals; Runner and AsyncRunner method sets remain unchanged. Resource enforcement, fail-closed Windows Job creation, bounded cleanup and platform guarantees are unchanged.
- Parser, Semantic, CodeIndex and MGSAST require v0.2.0 with the existing adjacent-source replacements. API growth rules are recorded in the workspace AGENTS.common.md.
- Verification: go test ./processrunner -race -count=1 -cover -timeout=180s PASS (83.4%); go test ./processrunner -race -run TestInvocation -count=1 -timeout=60s PASS after final contract-test cleanup. go vet ./processrunner PASS. Linux/Darwin/FreeBSD amd64 cross-builds PASS; native Unix runtime checks are not claimed.


## 2026-11-30 v0.2.1 release verification

- Independent consumption exposed an old cached v0.2.0 identity (153cd44d, checksum h1:d/kodUu/scZywYNRNl3uwOGT6g0+ygWbifbG/5J2lLk=) despite the current Git tag naming 75704bf9. Merely refreshing version metadata or downloading again reused the obsolete archive/VCS tag. The old artifacts were preserved outside the fixed cache, but cache invalidation is not a distribution fix. The user selected a fresh v0.2.1; v0.2.0 is retracted and its tag is left unchanged. No checksum verification was disabled.
- WSL native regression reproduced incorrect idle/deadline behavior while UTC wall time moved backward. Idle accounting had stripped monotonic clock data at startup and file polling. Internal startup/activity timestamps now retain monotonic values; public snapshots remain UTC. Added deterministic metadata-clock-shift assertions without weakening the existing file-activity integration assertions.
- Added Linux-native guardian tests for child-environment isolation, ordinary/failed exits, owner disappearance, status-pipe startup rollback and group exit confirmation. These cover branches previously executed only in guardian subprocesses and therefore absent from the parent coverage profile.
- Windows processrunner race package tests PASS (83.3%); Linux WSL native race package tests PASS (84.3%), including existing owner-death, launcher-first exit and inherited-pipe cleanup tests. Explicit-package vet PASS on Windows and Linux. Windows/Linux use the same fixed workspace GOCACHE/GOMODCACHE via their respective path forms.
- Added a manual release-specific Windows/Linux/macOS lifecycle workflow and a shared standalone consumer fixture in Vulndemo. The fixture requires the released module with GOWORK=off and no replacement; downloading and executing it is a release gate. macOS outcome is recorded only after remote execution. Existing CI covered Windows/Linux only; the earlier README matrix and workflow link were corrected.

- Candidate native lifecycle race tests and vet PASS on Windows, Linux and macOS: https://github.com/winezer0/processkit/actions/runs/46366597876 . Independent published consumption is verified separately after the immutable v0.2.1 tag is pushed. Manual release jobs explicitly skip the full-module CI jobs.

## 2026-11-30 unpublished Darwin cleanup repair

- Published verification 46367150970 failed twice with EPERM on macOS process-group cleanup after candidate verification had passed. Repeating the failed job was diagnostic, not a fix. The user requested completing repairs before considering another version; v0.2.1 remains immutable and no new tag is created.
- XNU bsd/kern/kern_sig.c killpg1 excludes SZOMB group members, then returns EPERM when no eligible member is found (https://github.com/apple-oss-distributions/xnu/blob/main/bsd/kern/kern_sig.c). Therefore EPERM alone cannot distinguish zombie-only groups from denied live processes.
- Darwin cleanup now inspects kern.proc.pgrp through x/sys/unix and succeeds only after confirming the group has no live members. Signal permission failures with live members and sysctl failures remain errors; successful SIGKILL is followed by bounded group-exit confirmation. A confirmed group is retired to avoid repeated signals to a recycled identifier. Other Unix retains its existing signaling contract, without a new exit-observation guarantee. No public API or parallel entry point was added.
- A native test holds an owned child unreaped, proves the original zombie-only EPERM, and requires successful cleanup. Membership tests retain unknown states as live. The candidate workflow repeats Darwin regressions five times. Native verification is pending; cross-compilation alone is not acceptance.

- Final immutable candidate 0a826fc passes native Windows/Linux/macOS lifecycle race tests and vet in https://github.com/winezer0/processkit/actions/runs/46368605641 . Darwin membership/error tests and the real zombie-only regression pass five repeated race runs. The native macOS package coverage is 85.5%. Darwin arm64 test cross-compilation and FreeBSD amd64 build also pass. No new tag or version was published.
- Added deterministic error-path tests for live/unknown-state EPERM, sysctl failure (including both original and observation errors), and exit-confirmation deadline. Only positively confirmed group exit retires the identifier; other Unix successful signaling alone does not retire it.

## 2026-12-18 shared proxy URL normalization

- Moved TanSpec's supported SOCKS share-link parsing into `processkit/proxy.NormalizeURL`: `socks://` aliases, Base64-encoded `username:password` credentials, escaped Base64 characters, and optional label fragments. SOCKS5H was initially supported and was removed by the follow-up below.

## Remove SOCKS5H support

- Removed `SchemeSOCKS5H` and acceptance of SOCKS5H URLs/share links from the shared proxy contract. This breaks callers referencing the removed constant; callers must update their adapters and configure SOCKS5 instead. No automatic scheme conversion is performed.
- HTTP, HTTPS, SOCKS5 and the `socks://` share alias retain their existing parsing and credential handling. Explicit SOCKS5H URLs are rejected across URL validation, policy resolution and custom process environment mapping with sanitized errors. System mode continues to inherit the host environment without interpreting its values.
- Shared proxy URL validation now follows TanSpec's proxy-endpoint constraints, including a 4,096-byte URL limit, valid ports, and rejection of paths, queries, and fragments outside recognized share links. This aligns the shared contract with existing TanSpec inputs; callers that need a canonical value use `NormalizeURL` or `Normalize(Policy)`.
- `ModeSystem` keeps using the child process's inherited proxy environment. `ApplyEnvironment` removes application-level proxy overrides, and `processrunner` merges the current process environment when launching the command; no second proxy-policy field was added to processrunner.
- Verification on Windows/amd64: `go test ./proxy ./engineconfig -count=1` and `go vet ./proxy ./engineconfig` passed. Tanscan's `internal/outboundproxy`, `internal/command`, and `internal/protocol` tests and vet passed; TanSpec's `internal/outboundproxy`, `internal/vulndb`, and `internal/config` tests and vet passed against the local processkit source. TanSpec used a temporary local replacement before `v0.2.3` was published. The release tag is `v0.2.3`; its macOS full-suite CI failure is analyzed and fixed in the following entry.

## 2026-12-18 macOS path assertion portability

- The `v0.2.3` push CI failed only in `enginepaths` and `expand` on the `macos-latest` runner. The proxy package passed. macOS exposed two tests comparing path strings where the contract is path identity or literal `os.TempDir()` expansion: `/var/...` and `/private/var/...` can name the same file, and `filepath.Abs` removes a trailing separator from `os.TempDir()`.
- Updated the engine-path priority test to compare resolved files with the working-directory file using `os.SameFile`, while retaining a distinct PATH fallback control. The first macOS rerun confirmed the dependency path assertion and `expand` assertion were fixed, then exposed a second exact-string assertion for the binary path in the same test; the final change applies file-identity comparison to both local binary and dependency paths. Updated the built-in temp-directory expectation to use the exact `os.TempDir()` value, consistent with `expand` documentation. No production code or path semantics changed.
- Targeted Windows verification: `go test ./enginepaths ./expand -count=1` passed (43 tests) and `go vet ./enginepaths ./expand` passed. After merging, full CI for `7f442ce` passed on Ubuntu, Windows, macOS, and Linux race: https://github.com/winezer0/processkit/actions/runs/50248451761 .
- The manual published-consumer verification for `v0.2.3` passed lifecycle/race and vet on all three operating systems but failed its consumer step. The shared Vulndemo fixture still requires ProcessKit `v0.2.2`, while the workflow asserts the requested `v0.2.3`. This is an external fixture/version alignment issue; no Vulndemo change or tag rewrite was made. The run is https://github.com/winezer0/processkit/actions/runs/50248825666 .
- Follow-up acceptance: Vulndemo commit `85e31a9` updates the independent consumer fixture and README to pin `v0.2.3`; `go.sum` was regenerated with `GOWORK=off`. On Windows/amd64, the version/no-replacement checks, module download, consumer race test, and vet all pass. Re-running the published-consumer workflow against the unchanged `v0.2.3` tag passed lifecycle/race, vet, and independent consumption on Windows, Ubuntu, and macOS: https://github.com/winezer0/processkit/actions/runs/50276647626 .

## 2026-12-19 v0.2.4 release acceptance

- Selected `v0.2.4` as the next available version in the existing `0.2` series for removal of SOCKS5H support. Callers must stop referencing `SchemeSOCKS5H` and update to the supported proxy schemes; no automatic conversion is provided.
- Windows/amd64 verification passes: `go test ./...` (332 tests across 6 packages), `go vet ./...`, and `go build ./...`. Downstream consumer version updates and verification follow in the coordinated rollout.

## 2026-12-31 v0.3.0 explicit environment replacement

- User approved merging the sca candidate and publishing v0.3.0 before scago adopts the downloaded module. Invocation.ReplaceEnvironment is opt-in; default inheritance is unchanged. Windows replacement requires an explicit nonempty SYSTEMROOT. Unix guardians use the same replacement contract.
- Targeted processrunner tests passed on Windows and Linux (WSL), with PROCESSKIT_LIFECYCLE_FIXTURE explicitly naming the existing shared fixture. Windows vet passed. The initial Windows run failed because the default worktree-relative fixture path did not exist; rerunning with the explicit fixture passed without changing tests or timeouts. No new full-suite or race run was requested.
