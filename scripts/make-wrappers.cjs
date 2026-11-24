// Writes figma-mcp-go.cmd (cmd/PowerShell) and figma-mcp-go (Git Bash) next to the
// Windows binary in bin/. Both hold the binary's absolute path, so they can be copied
// into any folder on PATH and still launch it.

const fs = require("node:fs");
const path = require("node:path");

const binDir = path.resolve(__dirname, "..", "bin");
const exePath = path.join(binDir, "figma-mcp-go.exe");

if (process.platform !== "win32") {
  console.log("[make-wrappers] not on Windows, skipping (symlink bin/figma-mcp-go instead)");
  process.exit(0);
}

if (!fs.existsSync(exePath)) {
  console.error(`[make-wrappers] binary not found: ${exePath}`);
  process.exit(1);
}

// cmd expands %VAR% even inside quotes, so a literal % must be doubled.
const cmdPath = exePath.replace(/%/g, "%%");
fs.writeFileSync(path.join(binDir, "figma-mcp-go.cmd"), `@"${cmdPath}" %*\r\n`);

// Git Bash accepts C:/... paths; single quotes keep the path literal.
const shPath = exePath.replace(/\\/g, "/").replace(/'/g, `'\\''`);
const shWrapper = path.join(binDir, "figma-mcp-go");
fs.writeFileSync(shWrapper, `#!/bin/sh\nexec '${shPath}' "$@"\n`);
fs.chmodSync(shWrapper, 0o755);

console.log(`[make-wrappers] wrote figma-mcp-go.cmd and figma-mcp-go → ${exePath}`);
