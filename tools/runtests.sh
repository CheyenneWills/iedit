#!/bin/sh
#
#  Run each tests/NAME.vt script against a fresh copy of tests/sample.txt
#  and compare the rendered screens (and the file afterward) with
#  tests/NAME.out.  Harness options go on a "# vt: ..." line in the script,
#  and editor options on "# iedit: ..." (default -noprof; "-" for none;
#  -nosys is always given, so what the machine has in /etc/iedit is not
#  used).
#  Files named on "# files: a b" are copied from tests/ into the run
#  directory too, and
#  "# edit: name" edits that file instead of sample.txt ("# edit: -": no
#  file is named).  "# setup: command" runs a shell command in the run
#  directory first; "# env: NAME=value" sets an environment variable
#  ($root is the top of the tree); "# home:" (any value) makes the run
#  directory $HOME
#  and leaves out $IEDIT_CONFIG_PATH, for the configuration path as a
#  user has it.  "# cwd: dir" starts the editor in that directory of the
#  run directory (made by setup; the edited file is relative to it).
#
#  A test with a "# needs: file ..." line (relative to the top) is skipped
#  if one of those files is missing (a program that has to be built).
#
#  The long tests have a "# covers: file ..." line naming the source
#  files they are about: they run only when one of those files, the test
#  itself, or the harness has changed since the last commit (or is not
#  committed yet).  ALL=1 runs them all.  Tests run JOBS at a time
#  (default 4).
#
#  tools/runtests.sh [NAME ...]   run those tests (always), else all
#  UPDATE=1 tools/runtests.sh     rewrites the .out files.
#  IEDIT_BIN=path tools/runtests.sh  tests another build of the editor.
#
#  Author: Cheyenne Wills (AI assisted by Claude)
#
root=$(cd "$(dirname "$0")/.." && pwd)
# macros come from the test macros and the editor's own
IEDIT_PATH="$root/tests/macros:$root/macros"
IEDIT_SYNTAX="$root/syntax"            # (not the configuration path)
# the test configuration (tests/config: the fake language server, found
# on PATH)
IEDIT_CONFIG_PATH="$root/tests/config"
PATH="$root/tests:$PATH"
# a test that hangs is stopped after a minute: timeout (GNU), gtimeout
# (GNU coreutils on macOS), else no limit
if command -v timeout >/dev/null 2>&1; then limit="timeout 60"
elif command -v gtimeout >/dev/null 2>&1; then limit="gtimeout 60"
else limit=""
fi
export IEDIT_PATH IEDIT_SYNTAX IEDIT_CONFIG_PATH PATH
# (no desktop's or tmux's clipboard: a test must not change the one in
# use, nor depend on what it holds -- a test that wants one gives it
# with SET CLIPBOARD COMMAND)
unset DISPLAY WAYLAND_DISPLAY TMUX

#  Run one test; its result (and any differences) go to $results/NAME.
run_one() {
   t="$root/tests/$1.vt"
   name=$1
   dir=$(mktemp -d)
   cp "$root/tests/sample.txt" "$dir/"
   for f in $(sed -n 's/^# files: //p' "$t"); do cp "$root/tests/$f" "$dir/"; done
   opts=$(sed -n 's/^# vt: //p' "$t")
   (
      cd "$dir" &&
      # (journals go in the run directory, not the user's)
      XDG_STATE_HOME="$dir/state" && export XDG_STATE_HOME &&
      # -noprof unless the script names its own options for the editor
      xopts=$(sed -n 's/^# iedit: //p' "$t")
      [ "$xopts" = "-" ] && xopts=" "         # (no options at all)
      target=$(sed -n 's/^# edit: //p' "$t")
      target=${target:-sample.txt}
      setup=$(sed -n 's/^# setup: //p' "$t")
      if [ -n "$setup" ] && ! sh -c "$setup"; then
         echo "setup failed: $setup"; exit 1
      fi
      for e in $(sed -n 's/^# env: //p' "$t"); do
         eval "export $e"
      done
      if grep -q '^# home:' "$t"; then
         HOME="$dir" && export HOME && unset IEDIT_CONFIG_PATH
      fi
      [ "$target" = "-" ] && target=""
      cwd=$(sed -n 's/^# cwd: //p' "$t")
      [ -n "$cwd" ] && cd "$cwd"
      $limit "$root/tools/vt.py" $opts -- "${IEDIT_BIN:-$root/iedit}" -nosys ${xopts:--noprof} $target < "$t"
      rc=$?
      if [ -n "$target" ]; then
         echo "---- $target after the run:"
         cat $target
      fi
      exit $rc
   ) > "$dir/out" 2>&1
   st=$?
   # (vt.py or the setup failing: a failure, and never the expected output)
   if [ $st -ne 0 ]; then
      { echo "FAIL $name (exit $st$([ -n "$UPDATE" ] && echo ': not updated'))"
        tail -5 "$dir/out"; } > "$results/$name"
   elif [ -n "$UPDATE" ]; then
      cp "$dir/out" "$root/tests/$name.out"
      echo "updated $name" > "$results/$name"
   elif diff -u "$root/tests/$name.out" "$dir/out" > "$dir/diff"; then
      echo "pass" > "$results/$name"
   else
      { echo "FAIL $name"; cat "$dir/diff"; } > "$results/$name"
   fi
   rm -rf "$dir"
}

if [ "$1" = "--one" ]; then              # (one test, for xargs below)
   run_one "$2"
   exit 0
fi

#  The files changed since the last commit, or "*" if git cannot say.
changed=$(cd "$root" && { git diff --name-only HEAD &&
                          git ls-files --others --exclude-standard; } \
          2>/dev/null) || changed="*"

#  Does test NAME need to run?
wanted() {
   for f in $(sed -n 's/^# needs: //p' "$root/tests/$1.vt"); do
      [ -e "$root/$f" ] || return 1
   done
   covers=$(sed -n 's/^# covers: //p' "$root/tests/$1.vt")
   [ -z "$covers" ] || [ -n "$ALL" ] || [ -n "$UPDATE" ] && return 0
   [ "$changed" = "*" ] && return 0
   for f in $covers "tests/$1.vt" "tests/$1.out" tools/vt.py \
            tools/runtests.sh; do
      echo "$changed" | grep -qxF "$f" && return 0
   done
   return 1
}

names=""
skipped=""
if [ $# -gt 0 ]; then
   names="$*"
else
   for t in "$root"/tests/*.vt; do
      name=$(basename "$t" .vt)
      if wanted "$name"; then names="$names $name"
      else skipped="$skipped $name"; fi
   done
fi

results=$(mktemp -d)
trap 'rm -rf "$results"' EXIT        # (interrupted too)
trap 'exit 130' INT TERM
export root results UPDATE
# (none at all: xargs is not run, which would run one with no name)
[ -n "$names" ] &&
   printf '%s\n' $names | xargs -P "${JOBS:-4}" -n 1 sh "$0" --one

pass=0
fail=0
for name in $names; do
   r=$(cat "$results/$name" 2>/dev/null || echo "FAIL $name (no result)")
   case "$r" in
      pass)    pass=$((pass + 1)) ;;
      updated*) echo "$r" ;;
      *)       fail=$((fail + 1)); echo "$r" ;;
   esac
done
rm -rf "$results"
[ -n "$UPDATE" ] && { [ "$fail" -eq 0 ]; exit; }
[ -n "$skipped" ] &&
   echo "skipped (nothing they cover changed, or not built):$skipped"
echo "$pass passed, $fail failed"
[ "$fail" -eq 0 ]
