#!/usr/bin/env bash
# capture-help.sh BACKEND OUTDIR
#
# Records, from the real pinned backend and without any account, the text the
# server's tests and the recorder depend on:
#
#   version.txt   the output of `proton version`
#   root.txt      `proton --help` (the global flags are listed only there)
#   <command>.txt the --help of every command in the command map, the words
#                 joined with dots, for example mail.messages.get.txt
#   nosession/    a fixture set (manifest.json and its outputs): what the
#                 backend answers when no profile is signed in, for one argument
#                 list of each shape the server builds, so it also shows that
#                 the shape parses
#
# A maintainer runs it when the pin moves; the tests read the committed files and
# never run the backend, and the gate never downloads it.
#
#   scripts/capture-help.sh PATH/TO/proton testdata/backend/v5.6.0
#
# Isolation. Every run is `env -i` with a throwaway HOME, XDG directories and
# working directory, no standard input, the API pointed at a port nothing
# listens on (PROTON_API_URL=http://127.0.0.1:1), and `unshare -rn`: a new user
# and network namespace with no interface but loopback, so no IP traffic leaves
# the host. If `unshare -rn` does not work here the script stops; it never runs
# the backend without it. Linux only.
set -euo pipefail

if [ "$#" -ne 2 ]; then
	echo "usage: capture-help.sh BACKEND OUTDIR" >&2
	exit 2
fi
backend=$(realpath -- "$1")
out=$2
[ -f "$backend" ] && [ -x "$backend" ] || { echo "capture-help: $1 is not an executable file" >&2; exit 2; }
[ "$(uname -s)" = Linux ] || { echo "capture-help: Linux only" >&2; exit 2; }
unshare -rn true 2>/dev/null || { echo "capture-help: 'unshare -rn' does not work here; refusing to run the backend with network access" >&2; exit 1; }
repo=$(cd "$(dirname "$0")/.." && pwd)

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/home" "$work/new"

# backend_run ARGS...: one isolated run. Prints stdout; stderr goes to
# $work/stderr and the exit status to $work/status.
backend_run() {
	local status=0
	(cd "$work/home" && env -i PATH=/usr/bin:/bin HOME="$work/home" XDG_CONFIG_HOME="$work/home/c" \
		XDG_DATA_HOME="$work/home/d" XDG_STATE_HOME="$work/home/s" XDG_CACHE_HOME="$work/home/x" \
		TERM=dumb NO_COLOR=1 PROTON_NO_LOG=1 PROTON_NO_INPUT=1 PROTON_API_URL=http://127.0.0.1:1 \
		unshare -rn "$backend" "$@" </dev/null 2>"$work/stderr") || status=$?
	echo "$status" >"$work/status"
	return 0
}

# help_run ARGS...: a run that must succeed and write nothing to stderr.
help_run() {
	backend_run "$@"
	[ "$(cat "$work/status")" = 0 ] && [ ! -s "$work/stderr" ]
}

help_run version >"$work/new/version.txt" || { echo "capture-help: 'version' failed" >&2; exit 1; }
help_run --help >"$work/new/root.txt" || { echo "capture-help: '--help' failed" >&2; exit 1; }

# The recorder is built here and run below; both read the server's command map, so
# the texts captured and the commands recorded cannot drift apart from it.
recorder="$work/fixturerecord"
(cd "$repo" && go build -o "$recorder" ./tools/fixturerecord) || { echo "capture-help: building the recorder failed" >&2; exit 1; }

while IFS= read -r words; do
	# shellcheck disable=SC2086 # the words of a command path are single words
	set -- $words
	file="$work/new/$(IFS=.; echo "$*").txt"
	help_run "$@" --help >"$file" || { echo "capture-help: '$*' --help failed or wrote to stderr" >&2; exit 1; }
done < <("$recorder" --list-commands)

# What the backend says with no session, for each shape of argument list the server
# builds. The recorder runs the backend in an empty home with the API pointed at a
# port nothing listens on, scrubs the answers and runs the leak lint, and this
# script puts the whole recorder into a network namespace as well.
unshare -rn "$recorder" --offline --backend "$backend" --out "$work/new/nosession" >/dev/null ||
	{ echo "capture-help: recording the no-session answers failed" >&2; exit 1; }

# Replace only what this script owns: the help texts and the no-session set. Anything
# else under "$out" (the recorded/ set, an uncommitted recording) stays where it is.
mkdir -p "$out"
rm -rf "$out/nosession"
rm -f "$out"/*.txt
mv "$work/new/nosession" "$out/nosession"
mv "$work/new"/*.txt "$out"/
echo "capture-help: $(find "$out" -name '*.txt' | wc -l) texts and the no-session set recorded in $out"
