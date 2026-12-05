#!/bin/sh
# PreToolUse guard for Edit/Write: refuses paths inside generated or vendored output.

# The hook payload is one JSON object on stdin; quotes inside string values
# arrive escaped, so only the real tool_input.file_path key matches.
path=$(sed -n 's/.*"file_path"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')

# Match below the project root so a parent directory's name never triggers.
root=${CLAUDE_PROJECT_DIR:-$PWD}
rel=${path#"$root"/}

case "/$rel" in
*/dist/* | */target/* | */node_modules/* | */vendor/*)
  printf 'BLOCKED: dist/, target/, node_modules/, and vendor/ are generated/vendored. Do not edit by hand.\n' >&2
  exit 2
  ;;
esac
