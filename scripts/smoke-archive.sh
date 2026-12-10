#!/usr/bin/env bash
# Smoke-tests a Linux release archive: scripts/smoke-archive.sh <archive.tar.gz> <version>
#
# <version> is the release version without the leading v (tag v0.2.0: 0.2.0).
# The test fails unless serverInfo.version in the reply is exactly that.
#
# Unpacks it into a new directory, starts the Server and sends one MCP initialize
# request. The Server verifies its Backend (backend/proton against the lock)
# before it serves anything, so an answer to initialize shows that it found it.
set -euo pipefail

if [ $# -ne 2 ]; then
  echo "usage: $0 <archive.tar.gz> <version>" >&2
  exit 2
fi
archive=$(realpath "$1")
version=$2
check=$(mktemp -d)
trap 'rm -rf "$check"' EXIT
tar -xzf "$archive" -C "$check"
exe=("$check"/*/proton-mail-mcp)
[ -x "${exe[0]}" ] || { echo "smoke: no proton-mail-mcp in the archive" >&2; exit 1; }
[ -x "$(dirname "${exe[0]}")/backend/proton" ] || { echo "smoke: no backend/proton in the archive" >&2; exit 1; }

request='{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26","capabilities":{},"clientInfo":{"name":"smoke","version":"0"}}}'
# stdin stays open for 3 s so that the Server can answer before it sees the end
# of input; timeout only guards against a hang.
reply=$( { printf '%s\n' "$request"; sleep 3; } | timeout 30 "${exe[0]}" 2> "$check/stderr") || {
  echo "smoke: the Server did not answer:" >&2
  cat "$check/stderr" >&2
  exit 1
}
case $reply in
  *'"serverInfo"'*) ;;
  *) echo "smoke: unexpected reply: $reply" >&2; exit 1 ;;
esac
case $reply in
  *'"serverInfo":{'*'"version":"'"$version"'"'*) echo "smoke: ok, version $version" ;;
  *) echo "smoke: serverInfo.version is not $version: $reply" >&2; exit 1 ;;
esac
