#!/usr/bin/env bash
# Helpers for the script tests in this folder. Each test is a function that runs in a subshell with its own
# empty temporary folder $T and calls fail to fail.

fail() { echo "    FAIL: $*" >&2; exit 1; }
assert_eq() { [ "$1" = "$2" ] || fail "$3: expected [$1], got [$2]"; }
assert_file() { [ -f "$1" ] || fail "missing $1"; }

run_tests() {
  local failed=0 t
  for t in "$@"; do
    T=$(mktemp -d)
    if (set -e; "$t"); then echo "ok   $t"; else echo "FAIL $t"; failed=$((failed + 1)); fi
    rm -rf "$T"
  done
  [ "$failed" -eq 0 ] || { echo "$failed failed"; exit 1; }
  echo "all passed"
}
