# Keeper fork guards (#104 / #124)

`requirements.json` is authoritative; regenerate `REQUIREMENTS.md` with the Hub L1 checker. The independent Go tests are in `internal/forkcontract`; the ranking UI guard is in `web/src/forkcontract`. Do not move them next to the implementation: they must survive an upstream file replacement. The tests use synthetic sessions, an in-process HTTP router, isolated SQLite files under `t.TempDir()`, and stubbed external HTTP. No running Keeper, CPA, or ranking center is required.

## Verification commands (Keeper only)

From a regular, isolated Keeper worktree, use the trusted CPA Hub at `0b99114b820c4db83c1fb65efbba294cd04e3d0f`. Use Go with CGO and GCC on Windows, Node 24, and a trusted TypeScript parser (`CPA_L1_TYPESCRIPT`). Install locked Web dependencies into the worktree, not through a `node_modules` link. For an offline run, use a private copy of the npm cache.

```powershell
# $Hub = trusted CPA Hub; $Repo = Keeper worktree; $Root = parent of $Repo
& "$Hub/ops/check-fork-requirements.ps1" -HubPath $Hub -RepoPath $Repo -Render
& "$Hub/ops/check-fork-requirements.ps1" -HubPath $Hub -RepoPath $Repo
& "$Hub/ops/update-versions.ps1" -Root $Root -Repository CPA-Usage-Keeper-ex -Check

# Run from $Repo. Report individual command exits; none implies any other passed.
go test -count=1 -json ./cmd/... ./internal/...
npm --prefix ./web ci --offline --ignore-scripts
npm --prefix ./web run test -- --reporter=default --reporter=json --outputFile.json=<absolute-results-path>
npm --prefix ./web run lint
npm --prefix ./web run typecheck
npm --prefix ./web run build -- --outDir <absolute-output-directory-outside-Keeper>
```

By default, Vite empties `web/dist`, which contains a tracked `.gitkeep`. Use a dedicated output path and record its writes and any change to `web/dist`. When invoking npm from Windows PowerShell, preserve the literal `--` argument separator (the evidence runner invokes Node's npm CLI with argv directly). Run Go and Web serially. A skipped case is not a pass, and a missing execution record is not a skip. Playwright E2E, Docker execution, and live scenarios are outside the offline run. Keep lint warnings separate from errors; the input already contains the #118 unused-import fix.

## Authorized continuation and earlier evidence

- **KEEPER-09:** The real loopback Go HTTP test compares ordinary JSON against the initial SSE snapshot for the same query: populated and empty pages carry the same `pricing_snapshot_id`; a page without an ID has no SSE field. The Web guard uses the same window/key and an HTTP fixture to prove the mismatch notice, no automatic refresh, and explicit refresh. It does not prove server-side field generation. Historical Go `go-red` failed on the missing field and `go-green-exact` passed 3/3. The later literal Web mapping passed L1 and its exact case (1 passed, 23 filtered, not a full run). Receipts: CPA `.worktrees/spec104-124-sse/evidence/` and `.worktrees/spec104-124-sse-mapping/evidence/`.
- **KEEPER-11:** Retained guards cover removal of HTTP/browser routes and destructive migration of populated data. The router fixture supplies `AuthConfig` directly; the separate real App test loads the environment, signs in through HTTP with synthetic keys, and checks the session root and board authorization without changing roles or ranking data. The real App Web render replaces only HTTP and consumes the public root flag (explicit false wins; only absence permits the legacy nested flag). A current Local denial clears the board and rejects stale responses. Regrant requires a strictly authenticated API-key viewer, a nonblank exact matching viewer ID, and fresh capability; it restores the control, not the cached board. The expired-session 401 still signs out. Historical `final-go-targeted` passed 11 named tests plus subtests, `final-focused-web` passed 137 cases before the identity follow-up, and that follow-up's `red-identity` failed on unusable IDs before `final-ranking-availability` passed 11/11. Receipts: CPA `.worktrees/spec104-124-{ranking,ranking-webfix,ranking-identity}/evidence/`.
- **Original full run (`4116716a00734e869ba47e9df493f8d7e5037deb`):** Go exited 1 (239.06 s, ordered migration expectation); Vitest exited 1 (75.66 s, 2,153/2,154, admin pricing-snapshot notice). Both reproduced on the exact earlier base. Lint exited 0 (45.72 s, one existing `UsagePage.tsx:869` hook dependency warning), typecheck exited 0 (24.76 s), and corrected direct Vite build exited 0 (6.30 s, after an npm argument-forwarding failure). The migration expectation was corrected separately with focused proof; the prior Web red included out-of-window fixture time and was not evidence of the SSE wire field by itself. See CPA `.worktrees/spec104-124-baseline/evidence/recovery.md`, KEEPER-14 historical notes, and `git notes --ref=spec104-124-keeper show 4116716a00734e869ba47e9df493f8d7e5037deb` for original receipts.

These are Keeper-only checks, not the #125 five-repository gate or a #126 revert-proof batch. `guard.verified` stays unset.
