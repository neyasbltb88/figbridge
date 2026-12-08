# Development: running from source

**English** | [Русский](development.ru.md)

Build the server and the plugin yourself instead of using the npm package and `plugin.zip`.

## Requirements

- [Go](https://go.dev/dl/) 1.26.1 or newer
- [Node.js](https://nodejs.org/) 18 or newer
- Figma Desktop (development plugins can't be imported in the browser)

## Build

```bash
npm run install:plugin   # once: the plugin's dependencies
npm run build            # server + plugin
npm run build:server     # server only → bin/figbridge (bin/figbridge.exe on Windows)
npm run build:plugin     # plugin only → plugin/dist/
```

On Windows, `build:server` also writes two launchers next to the binary: `bin/figbridge.cmd` (cmd, PowerShell) and `bin/figbridge` (Git Bash). They hold the binary's absolute path: copy them into any folder on your `PATH` to run `figbridge` from any console. Copy them again only if you move the repository.

After pulling changes, run `npm run build` again; Figma picks up the rebuilt plugin the next time you run it.

## Connect the build

Configure your AI tool as in [Installation](installation.md#1-connect-the-server-to-your-ai-tool), with the binary's absolute path in place of `npx -y @neyasbltb_88/figbridge` (on Windows with `.exe`, e.g. `C:/path/to/figbridge/bin/figbridge.exe`):

```bash
claude mcp add -s user figbridge -- /absolute/path/to/figbridge/bin/figbridge
opencode mcp add --global figbridge -- /absolute/path/to/figbridge/bin/figbridge
```

```json
{
  "mcpServers": {
    "figbridge": {
      "command": "/absolute/path/to/figbridge/bin/figbridge"
    }
  }
}
```

Import the plugin from `plugin/dist/manifest.json` (**Plugins → Development → Import plugin from manifest**), run it in a Figma file and restart your AI tool. The plugin shows **Connected** once the server is running.

## Score a screen from the command line

`figbridge score` runs `score_layout` without an AI tool — for benchmarks and calibration. Figma has to be open with the plugin running; the command talks to the server already on port `1994` or becomes it.

```bash
bin/figbridge score --node 92:4788 --ref benchmark/sources/catalog.png --out .claude/tmp/score
bin/figbridge score --page "Catalog" --ref benchmark/sources/catalog.png
```

`--node` is the root frame; `--page` takes the largest top-level frame of that page other than `Components`, or the one named by `--name`. The report is printed as JSON; `--out` also saves `score.json` and `result.png` (the root rendered at the reference's width; a reference 2× or 3× wider than the root is a Retina picture and counts at 1×). Exit code 1 on an error, 2 on wrong flags.

The converters have subcommands too — see [Converters](converters.md).

## Tests

```bash
go build ./... && go vet ./... && go test ./...   # server
cd plugin && node --test test/*.test.ts           # plugin
```

Layout benchmark — model runs on reference screens: [`benchmark/README.md`](../benchmark/README.md).
