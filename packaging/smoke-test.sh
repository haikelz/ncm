#!/bin/sh
# Starts the app given as an argument with the simulated keyboard, and checks that its window
# loads the page. Needs lsof, and a display on Linux.
set -eu

# Without Go's stack traces, a crash shows its cause.
GOTRACEBACK=none "$1" --sim &
app=$!
trap 'kill "$app" 2>/dev/null || true' EXIT

for _ in $(seq 60); do
	if ! kill -0 "$app" 2>/dev/null; then
		echo "smoke test: the app ended before its window loaded the page" >&2
		exit 1
	fi
	if lsof -nP -a -p "$app" -iTCP@127.0.0.1 -sTCP:ESTABLISHED >/dev/null 2>&1; then
		echo "smoke test: the window loaded the page"
		exit 0
	fi
	sleep 1
done

echo "smoke test: the window did not load the page within 60 seconds" >&2
exit 1
