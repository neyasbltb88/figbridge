# Layout Benchmark

**English** | [Русский](README.ru.md)

The model lays out a screen in Figma from a reference picture without hints about structure. The result is scored by `score_layout` (subcommand `figbridge score`), and the process is analyzed from the agent's log: tool calls, errors, rework, tokens, time, and cost. See [RUBRIC.md](RUBRIC.md) for the scoring rubric.

## Structure

- `config.json` — what to run. Not tracked in git; see [`config.example.json`](config.example.json) for a template.
- `sources/` — reference files: `catalog.png`, `dashboard.png`, `landing-bank.png`, HTML sources `catalog.html`, `dashboard.html`, and `coffe-html/`. Not tracked in git.
- `results/` — run reports, run summaries, `runs.jsonl` with all runs, `screens/` with screenshots, `sessions/` with session analyses (not tracked in git), and `legacy/` with older results.
- `scripts/bench/` — harness: `run.mjs` (runner), `config.mjs` (config and naming), `logs.mjs` (logs), `report.mjs` (report and summary), `live.mjs` (live progress line in the terminal). Tests: `node --test scripts/bench/test/*.test.mjs`.
- `scripts/sessions/analyze-session.mjs` — session analyzer for Claude Code and OpenCode (report, `--json`, `--dump`). Tests: `node --test scripts/sessions/test/*.test.mjs`.

## References

| Reference | Size | Font | What it tests |
|---|---|---|---|
| [`landing-bank.png`](sources/landing-bank.png) | 1280×4880 | sans-serif (not Inter in original) | Long 6-section page: wrapped paragraphs, two-color text, buttons, numbered list with dividers, raster photos next to UI elements (bank cards in the hero are UI, not a photo), promo block with two identical metrics |
| [`catalog.png`](sources/catalog.png) | 1280×1316 | Arial | Componentization: 8 product cards of the same structure (image, optional discount badge, 1–2 line title, rating, price and optional old price, button), checkbox groups, pagination. Icons as SVG |
| [`dashboard.png`](sources/dashboard.png) | 1440×1158 | Segoe UI | Nested auto-layout and FILL: full-height sidebar with user at the bottom, row of 4 equal-width KPI cards, two 2:1 cards, 6-row table with three status variants, segmented control |
| [`slides/Promo.dc.html`](sources/coffe-html/slides/Promo.dc.html) | 1920×1080 | Manrope, Cormorant Garamond (Google Fonts via `<link>`) | HTML run: cross-origin web fonts (variable font, weight styles), Reference placed by the converter |
| [`slides/SlideGraphics.dc.html`](sources/coffe-html/slides/SlideGraphics.dc.html) | 1920×1080 | Manrope, Cormorant Garamond | HTML run: 1920×1080 Reference without stretching or clipping |
| [`slides/SlideLogo.dc.html`](sources/coffe-html/slides/SlideLogo.dc.html) | 1920×1080 | Cormorant Garamond | HTML run: large logo, web fonts |

For `catalog` and `dashboard`, the HTML source sits right alongside (`sources/catalog.html`, `sources/dashboard.html`): it shows the intended structure — which elements repeat and what belongs to one component. In image-based runs, the model receives **only the PNG**; the HTML is for the evaluator and for HTML-source runs (below).

The PNGs were captured with headless Edge (`--force-device-scale-factor=1`, width = page width):

```bash
msedge --headless=new --hide-scrollbars --force-device-scale-factor=1 \
  --window-size=1280,1316 --screenshot=sources/catalog.png file:///…/benchmark/sources/catalog.html
msedge --headless=new --hide-scrollbars --force-device-scale-factor=1 \
  --window-size=1440,1158 --screenshot=sources/dashboard.png file:///…/benchmark/sources/dashboard.html
```

## Running

Before running: `bin/figbridge.exe` must be built (`npm.cmd run build:server`), a file must be open in Figma with the figbridge plugin running, and the Figma window must be visible on screen. The harness checks the build, the server's `/ping` response, and the plugin connection — if any check fails, nothing starts.

```bash
npm.cmd run bench -- --dry-run              # expanded list of runs without executing
npm.cmd run bench                          # all entries in benchmark/config.json
npm.cmd run bench -- --only 2              # only entry 2
npm.cmd run bench -- --config other.json   # another config file
```

Runs execute strictly one at a time: Figma switches the current page, so do not switch files or touch Figma while running. The model creates a page named `Bench <YYYY-MM-DD HH:MM> · <model> · <effort> · <source> · t<threshold>` and builds on it; the page remains in the file after the run. The prompt states the `score_layout` threshold, and the `figma-layout` skill picks it up from the task.

In the terminal, a run displays a live line `⏱ <time> · <phase> · <action> · <calls> · score <score> < <threshold>` (or `≥`) and five steps: Setup, Agent, Score, Report, Summary. `⌛` means in progress, `✅` passed, `❌` failed, `⚠️` passed with a caveat (timeout, log failed to parse, threshold not met), `·` not started or skipped. Elapsed time is measured from the start of the current run and updates every second; when output is redirected to a file, the line is printed only when the action changes.

## Converted-Source Runs (HTML, PPTX, PSD)

Alongside image-based runs, converted-source runs are supported: `source` points to an `.html`, `.pptx`, or `.psd`/`.psb` file in `sources/` or a subfolder (e.g. `"catalog.html"`, `"coffe-html/Nitro Coffee.html"`, or `"deck.pptx"`). The harness copies the file — or the whole subfolder for nested sources (excluding old `*.figma/` folders) — into the run's working directory `%TEMP%/figma-bench/<name>/` and prompts the model to lay out the design in Figma from `<file>` in the current directory without embedding raw binary/HTML into context. The model runs `html_to_tree` / `pptx_to_tree` / `psd_to_tree` → fonts → `create_tree` with `treePath` → check; the converter output `<name>.figma/` is written next to the copied source.

For HTML slide decks with fixed dimensions, set the optional `viewport: "1920x1080"` field — the harness passes the slide size in the prompt so the model forwards `width`/`height` to `html_to_tree`.

Scoring reads `<name>.figma/summary.json` in the working directory and invokes `bin/figbridge score --page <page> --name <frame>`:

- single page — the screen frame (by name from the summary, skipping the `Components` wrapper) against the converter's `reference.png`;
- slide deck / artboards (`frameRefs`) — each frame by its title against its `frames/NN-*.png`: the report includes a per-frame table, and the overall `total` and summary row use the worst-scoring frame;
- missing `summary.json` (the model did not call the converter tool) — the Score step fails with a reason while still saving the session analysis.

Example config with a regular page and a slide deck:

```json
{
  "defaults": { "threshold": 85, "timeoutMin": 60 },
  "runs": [
    { "agent": "claude", "model": "sonnet", "source": "catalog.html" },
    { "agent": "opencode", "model": "opencode/kimi-k2.5", "source": "coffe-html/Nitro Coffee.html", "viewport": "1920x1080" }
  ]
}
```

## Config

```json
{
  "defaults": { "threshold": 85, "timeoutMin": 60 },
  "runs": [
    { "agent": "claude", "model": "sonnet", "effort": "high", "threshold": 90, "source": ["catalog.png", "dashboard.png"] },
    { "agent": "opencode", "model": "deepseek/deepseek-v4.1-flash", "effort": "high", "source": "landing-bank.png" }
  ]
}
```

| Field | Meaning |
|---|---|
| `agent` | `claude` (Claude Code) or `opencode` |
| `model` | agent model; for OpenCode — `provider/model` |
| `effort` | reasoning effort: `--effort` for Claude, `#effort` for OpenCode; optional |
| `threshold` | `score_layout` target threshold, 0–100 |
| `timeoutMin` | agent timeout in minutes |
| `source` | path to a file in `sources/` (`.png`, `.html`, `.pptx`, `.psd`/`.psb`, including subfolders) or an array of paths (expanded into one run per source) |
| `viewport` | slide dimensions `"WxH"` (e.g. `"1920x1080"`) for HTML sources; optional |

Entry fields override `defaults`. Before the first run, the entire config is validated: unknown agent, missing source, threshold outside 0–100, and entry without a model are listed together and nothing starts. If `config.json` is missing, it prompts you to copy `config.example.json`.

`effort` is always present in the report name and on the Figma page, even when omitted in config. Without an explicit value, Claude reads `~/.claude/settings.json` (`modelSettings.<model>.effortLevel`, then global `effortLevel`, else `auto`); OpenCode uses `default`. This resolved value is what appears in the filename and page name.

## Outputs

The run working directory is `%TEMP%/figma-bench/<run-name>/`: the source is copied there, along with `mcp.json` and `opencode.json` (pointing to this `bin/figbridge.exe`), `log.jsonl`, `err.txt`, `score/score.json`, and `score/result.png`. Keeping it outside the repository prevents the model from reading `AGENTS.md` and `.claude/`.

In `results/` (tracked in git):

- `<YYYY-MM-DD-HHMM>-<model>-<effort>-<source>-t<threshold>.md` — run report: parameters, link to the session analysis folder, outcome (per-frame table and worst frame for slide decks) and `score_layout` passes, process metrics, `score.json` findings, final model response, and both captioned screenshots;
- `screens/<report-name>-source.png` and `screens/<report-name>-result.png`;
- `<YYYY-MM-DD-HHMM>-summary.md` — batch summary, written even on Ctrl+C;
- `runs.jsonl` — one line per run across all time.

In `results/sessions/<run-name>/` (in `.gitignore`, written after the agent exits even if scoring fails):

- `analysis.txt` and `analysis.json` — session analysis: time (model / tools / waiting), tokens, calls by tool, per-turn cost, rework, errors, and timeline;
- `dump.txt` — full step-by-step session transcript: prompts, reasoning, calls with arguments, and truncated results;
- `log.jsonl` and `err.txt` — raw agent log and stderr from the run working directory.

A session-analysis failure does not fail the run: the Report step is marked `⚠️` with the reason.

The model name in filenames is the part after the last `/`; the source is the filename stem (spaces replaced with `-`).

### Manual Session Analysis

Any Claude Code or OpenCode session (harness run or manual terminal session) can be analyzed directly via `scripts/sessions/analyze-session.mjs`:

```bash
node scripts/sessions/analyze-session.mjs --list
node scripts/sessions/analyze-session.mjs --agent claude --project <run-dir> --session <uuid>
node scripts/sessions/analyze-session.mjs --agent opencode --session <ses_...> --dump --max-result 4000
node scripts/sessions/analyze-session.mjs --help
```

## Reading the Score

`score_layout` returns `total` from 0–100: `structure` (rubric A, up to 70) + `0.3 × similarity` (B1–B4, 0–100). The config threshold applies to `total`; whether it was met is shown in the report and summary. Details of parts A and B are in [RUBRIC.md](RUBRIC.md). Score C (process) is not part of `total`: the benchmark records everything needed for it — calls, errors, `lint_layout`/`score_layout` invocations, and their scores.

## Limitations

- One run at a time; Figma must stay on screen and the active file must not be switched.
- Ctrl+C stops the current run at any step: it is recorded in the summary as interrupted, and the summary is saved.
- An agent exiting with non-zero status that still produced a final response in the log is not discarded: the page is scored, the report and summary show `⚠️`, and the reason (e.g. `provider.transport`) is pulled from the log.
- Rework in OpenCode logs is counted by literal `nodeId`/`nodeIds` in `execute` code: if the model passed a node via a variable, repeated edits are not counted.
- A run that fails in the agent or during scoring does not stop subsequent runs: it appears in the summary as a row with the failure reason.

## Legacy Results

Runs from 2026-11-25 and 2026-11-26 live in [`results/legacy/`](results/legacy/): side-by-side "reference | result" images in `legacy/assets/` and reports scored manually under the previous rubric.
