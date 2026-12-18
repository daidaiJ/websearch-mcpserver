#!/usr/bin/env bash
# Optional external MCP smoke test via the official @modelcontextprotocol/inspector CLI.
# It builds the stdio server binary (cmd/cli), runs tools/list with --strict schema
# portability checks, and reads the capabilities resource. The Go contract suite
# (mcp/contract_test.go) is the primary gate; this script catches CLI/ecosystem drift.
set -euo pipefail

cd "$(dirname "$0")/.."

if ! command -v npx >/dev/null 2>&1; then
  echo "mcp-smoke: npx not found; skipping optional Inspector CLI smoke" >&2
  exit 0
fi

INSPECTOR_SPEC="${INSPECTOR_SPEC:-@modelcontextprotocol/inspector@2.20.0}"
TMP="$(mktemp -d)"
cleanup() { rm -rf "$TMP"; }
trap cleanup EXIT

BIN="$TMP/websearch-mcp-cli"
if [ "$(go env GOOS)" = "windows" ]; then
  BIN="$BIN.exe"
fi
GO_BIN="${GOTMPDIR:-$TMP}" go build -o "$BIN" ./cmd/cli

CFG="$TMP/config.yaml"
cat >"$CFG" <<'YAML'
mode: mcphub
cache:
  enabled: false
dashboard:
  enabled: false
search_history:
  enabled: false
academic:
  enabled: false
cleanfetch:
  enabled: false
pdf_parser:
  enabled: false
memory:
  mode: off
YAML

TOOLS_OUT="$TMP/tools.json"
TOOLS_ERR="$TMP/tools.err"
npx --yes "$INSPECTOR_SPEC" --cli --strict --method tools/list "$BIN" -c "$CFG" >"$TOOLS_OUT" 2>"$TOOLS_ERR"
node -e '
const fs = require("fs");
const data = JSON.parse(fs.readFileSync(process.argv[1], "utf8"));
const names = new Set((data.tools || []).map((t) => t.name));
for (const want of ["smartsearch", "cleanfetch"]) {
  if (!names.has(want)) {
    console.error("mcp-smoke: tools/list missing " + want);
    process.exit(1);
  }
}
console.log("mcp-smoke: tools/list ok: " + [...names].sort().join(", "));
' "$TOOLS_OUT"

RES_OUT="$TMP/capabilities.json"
RES_ERR="$TMP/capabilities.err"
npx --yes "$INSPECTOR_SPEC" --cli --method resources/read --uri "search://capabilities" "$BIN" -c "$CFG" >"$RES_OUT" 2>"$RES_ERR"
if ! grep -q "websearch-mcpserver" "$RES_OUT"; then
  echo "mcp-smoke: resources/read capabilities missing marker" >&2
  cat "$RES_ERR" >&2
  exit 1
fi
echo "mcp-smoke: resources/read search://capabilities ok"
