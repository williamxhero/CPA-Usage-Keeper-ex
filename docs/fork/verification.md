# Keeper fork guards (#104 / #124)

`requirements.json` is authoritative; regenerate `REQUIREMENTS.md` with the Hub L1 checker. The independent Go tests are in `internal/forkcontract`; the ranking UI guard is in `web/src/forkcontract`. Do not move them next to the implementation: they must survive an upstream file replacement. The tests use synthetic sessions, an in-process HTTP router, isolated SQLite files under `t.TempDir()`, and stubbed external HTTP. No running Keeper, CPA, or ranking center is required.

## Verification commands (Keeper only)

From a regular, isolated Keeper worktree, use the trusted Hub at `59592da9a51065b32e93865f42bca4b3348eeac5` or a descendant with its renderer fix. Use Go with CGO and GCC on Windows and Node 24 with a trusted TypeScript parser (`CPA_L1_TYPESCRIPT`). Install web dependencies into this worktree, not through a `node_modules` link.

```powershell
# $Hub = trusted CPA Hub; $Repo = Keeper worktree; $Root = parent of $Repo
& "$Hub/ops/check-fork-requirements.ps1" -HubPath $Hub -RepoPath $Repo -Render
& "$Hub/ops/check-fork-requirements.ps1" -HubPath $Hub -RepoPath $Repo
& "$Hub/ops/update-versions.ps1" -Root $Root -Repository CPA-Usage-Keeper-ex -Check

# Run from $Repo. Report individual command exits; none implies any other passed.
go test -count=1 -json ./cmd/... ./internal/...
npm --prefix ./web ci --ignore-scripts
npm --prefix ./web run test
npm --prefix ./web run lint
npm --prefix ./web run typecheck
npm --prefix ./web run build -- --outDir <absolute-output-directory-outside-Keeper>
```

By default, Vite empties `web/dist`, which contains a tracked `.gitkeep`. Use a dedicated output path. Keep the existing lint warning separate from errors: the input branch already contains the #118 unused-import fix. Playwright, Docker and live scenarios are outside this run.

Measured full-run commands, durations and lint outcome are in the KEEPER-14 registry notes; the original candidate's local Git note contains the detailed evidence (`git notes --ref=spec104-124-keeper show 4116716a00734e869ba47e9df493f8d7e5037deb`). The focused ranking guards detect a removed HTTP route, the upstream destructive migration against populated data, and removed browser routing. The router fixture supplies the flag directly, and the browser fixture supplies it inside `api_key`. Neither proves the production app-to-browser flag path; see KEEPER-11 notes. These checks are not a #126 revert-proof batch; `guard.verified` stays unset.
