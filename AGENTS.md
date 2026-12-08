# figbridge

A Go MCP server (`cmd/`, `internal/`) that drives Figma through a plugin (`plugin/`, TypeScript) over a local websocket, plus layout skills (`skills/`) the server embeds and serves.

## Layout

- `internal/` — tools (`tools_*.go`), argument validation (`schema.go`, `ValidateRPC`), skills as MCP resources and prompts (`skills.go`), leader election between server processes (`election.go`, `leader.go`, `follower.go`).
- `plugin/src/` — the Figma side. Pure modules (`typed-props.ts`, `typed-tree.ts`, `set-props.ts`, `lint.ts`, `selector.ts`, `fig-builder/plan.ts`) are unit-tested with stub nodes in `plugin/test/`; files touching `figma.*` are checked live.
- `skills/<name>/SKILL.md` (+ `references/`) — embedded by `skills/skills.go`, also the Claude Code plugin's skills (`.claude-plugin/`).
- `benchmark/` — reference screens (`sources/`, not in git), `RUBRIC.md`, the harness (`scripts/bench/`), run results (`results/`). `docs/` — user docs linked from `README.md`; `docs/research/` — research notes.

## Rules

- Code, comments, tool descriptions and skills are in English; `docs/research/`, `benchmark/` and plan/report files in Russian. `README.md` and each `docs/*.md` change together with their `.ru.md` pair.
- Feature branches start from local `main`. Nothing is pushed without asking.
- A new or changed tool parameter is validated in `internal/schema.go` and described in the tool's description; a tool whose behaviour changes is checked against the skills (`skills/`), the tool descriptions and `docs/` for contradictions.
- Editing `skills/`: follow the skills-writing rules; `name` in the frontmatter equals the directory name (`skills/skills_test.go` lists the skills).
- A layout's structural quality is measured with `lint_layout` against `benchmark/RUBRIC.md`; a false positive found in a run is fixed in `plugin/src/lint.ts` with a test, not worked around in a skill.
- Temporary files go under `.claude/tmp/` in the repo, never the system Temp folder (`%TEMP%`, `/tmp`). The one exception is a bench run's working folder, `%TEMP%/figma-bench/`: it sits outside the repo so the model doesn't pick up this `AGENTS.md` and `.claude/`. Any new file, including scripts that chain or evaluate runs, goes under `.claude/tmp/`.

## Layout benchmark

`npm.cmd run bench -- [--dry-run] [--only <record>] [--config <file>]` runs the models of `benchmark/config.json` one at a time and writes a report per run and a summary into `benchmark/results/`; `benchmark/README.md` covers the config, the reports and the score. Runs go from the user's terminal with Figma on screen and the plugin connected.

## Build and test

Run from Git Bash; Go lives outside `PATH`: `export PATH="/c/Program Files/Go/bin:$PATH"`.

- Server: `go build ./... && go vet ./... && go test ./...`; binary: `npm.cmd run build:server` (writes `bin/`). Windows keeps a running `bin/figbridge.exe` locked — rename it first (`mv bin/figbridge.exe bin/figbridge.exe.old-<time>`).
- Plugin: `npm.cmd run build` and `node --test test/*.test.ts` in `plugin/`; `npx tsc --noEmit -p tsconfig.json` there, judged only on changed files (`src/ui/main.ts` and `node_modules` typings fail on `main` already).

## Live checks in Figma

- Rebuilding `plugin/dist` makes Figma reload the plugin and drop its connection: the user restarts it in the file. Do not rebuild while model runs are going.
- Every server process (each Claude Code / OpenCode session starts one) elects a leader on port 1994, serving loopback clients only; the leader holds the plugin connection and validates requests with its own code — a call that fails through a leader of another build names both versions. Before checking a server change, make sure no process of an older build is left running.
- Model runs on the references (`benchmark/README.md`) switch Figma's current page: one run at a time, and the user does not switch files meanwhile.
