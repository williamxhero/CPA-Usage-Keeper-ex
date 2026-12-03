# Keeper fork guards (#104 / #124)

`requirements.json` is authoritative; regenerate `REQUIREMENTS.md` with the Hub L1 checker. The independent Go tests are in `internal/forkcontract`; the ranking UI guard is in `web/src/forkcontract`. Do not move them next to the implementation: they must survive an upstream file replacement. The tests use synthetic sessions, an in-process HTTP router, isolated SQLite files under `t.TempDir()`, and stubbed external HTTP. No running Keeper, CPA, or ranking center is required.

## Verification commands (Keeper only)

From a regular, isolated Keeper worktree, use the Hub at `c538b3c6c082ff5f792a55d6dcd7eff0000adef3`. Use Go with CGO and GCC on Windows and Node 24 with a trusted TypeScript parser (`CPA_L1_TYPESCRIPT`). Install web dependencies into this worktree, not through a `node_modules` link.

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

Find the actual candidate commands, durations, lint outcome and evidence location in the local note on the candidate (`git notes --ref=spec104-124-keeper show <candidate>`). The note does not change the tested commit. Focused behavioral RED/GREEN checks use synthetic fixture data; for ranking, they detect a removed HTTP route, the upstream destructive migration against populated data, and removed browser routing. These checks are not a #126 revert-proof batch; `guard.verified` stays unset.
