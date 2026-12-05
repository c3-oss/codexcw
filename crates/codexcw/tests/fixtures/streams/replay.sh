#!/bin/sh
# Replay an agent capture while verifying the caller's optional CLI flag.
set -eu
if [ -n "${EXPECT_FLAG:-}" ]; then
  found=false
  for arg do
    if [ "$arg" = "$EXPECT_FLAG" ]; then found=true; fi
  done
  "$found" || exit 2
fi
cat "$STREAM_FIXTURE"
exit "${STREAM_EXIT:-0}"
