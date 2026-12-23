#!/usr/bin/env bash
# count-korean-comments.sh — count Korean (Hangul) comment lines in Go sources
#
# Usage:
#   scripts/count-korean-comments.sh             # per-directory (package) summary
#   scripts/count-korean-comments.sh --total     # print only the grand total line
#   scripts/count-korean-comments.sh --files     # per-file breakdown
#
# What it counts:
#   Tracked Go files (git ls-files '*.go') except *_test.go. A line is counted
#   when its comment part — a full-line // or /* */ block comment, or a
#   trailing // comment after code — contains Hangul (U+AC00..U+D7A3).
#   '//' inside string literals (double/single-quoted or backtick raw
#   strings) is not mistaken for a comment, so lines whose Hangul lives only
#   inside string literals are not counted. Hangul detection uses grep -P;
#   the comment-part extraction uses perl.
#
# Output (default): "N  path" per package directory, descending by N,
# followed by a final "TOTAL N" line. The root package is shown as ".".
#
# The exit code is always 0: this is a progress tracker, not a CI gate.
# It works from any directory inside the repository (git rev-parse based).

set -u

ROOT="$(git rev-parse --show-toplevel 2>/dev/null)"
if [ -z "${ROOT}" ]; then
    echo "count-korean-comments.sh: not inside a git repository" >&2
    exit 0
fi

MODE="dirs"
case "${1:-}" in
    --total) MODE="total" ;;
    --files) MODE="files" ;;
    "") ;;
    -h|--help) sed -n '2,20p' "$0"; exit 0 ;;
    *) echo "count-korean-comments.sh: unknown option: $1" >&2; exit 0 ;;
esac

HANGUL='[\x{AC00}-\x{D7A3}]'

# Print the comment portion of every line that contains a Go comment.
# Quotes and backtick raw strings are skipped so a '//' inside a string
# literal is not treated as a comment; /* */ block state is tracked across
# lines, as is multi-line raw-string state.
comment_parts() {
    perl -e '
        my ($in_block, $in_raw) = (0, 0);
        while (my $line = <>) {
            chomp $line;
            my $len = length $line;
            my $i = 0;
            my $out = "";
            my $hit = 0;
            while ($i < $len) {
                my $c = substr($line, $i, 1);
                if ($in_raw) {
                    if ($c eq "`") { $in_raw = 0; }
                    $i++; next;
                }
                if ($in_block) {
                    if ($c eq "*" && $i + 1 < $len && substr($line, $i + 1, 1) eq "/") {
                        $in_block = 0; $i += 2; next;
                    }
                    $out .= $c; $hit = 1; $i++; next;
                }
                if ($c eq "`") { $in_raw = 1; $i++; next; }
                if ($c eq "\"" || $c eq "\x27") {
                    my $q = $c; $i++;
                    while ($i < $len) {
                        my $d = substr($line, $i, 1);
                        if ($d eq "\\") { $i += 2; next; }
                        if ($d eq $q) { $i++; last; }
                        $i++;
                    }
                    next;
                }
                if ($c eq "/" && $i + 1 < $len && substr($line, $i + 1, 1) eq "/") {
                    $out .= substr($line, $i);
                    $hit = 1;
                    last;
                }
                if ($c eq "/" && $i + 1 < $len && substr($line, $i + 1, 1) eq "*") {
                    $in_block = 1; $hit = 1; $i += 2; next;
                }
                $i++;
            }
            print "$out\n" if $hit;
        }
    ' "$1"
}

declare -A DIR_COUNTS=()
declare -A FILE_COUNTS=()
TOTAL=0

while IFS= read -r f; do
    # git ls-files paths are relative to ROOT; resolve them so the script
    # also works when invoked from a subdirectory.
    p="${ROOT}/${f}"
    n="$(comment_parts "${p}" | grep -cP "${HANGUL}")"
    [ -n "${n}" ] || n=0
    TOTAL=$((TOTAL + n))
    d="$(dirname "$f")"
    DIR_COUNTS[${d}]=$(( ${DIR_COUNTS[${d}]:-0} + n ))
    FILE_COUNTS[${f}]=${n}
done < <(cd "${ROOT}" && git ls-files -- '*.go' | grep -v '_test\.go$')

case "${MODE}" in
    total)
        printf 'TOTAL %d\n' "${TOTAL}"
        ;;
    files)
        for f in "${!FILE_COUNTS[@]}"; do
            [ "${FILE_COUNTS[${f}]}" -gt 0 ] && printf '%d  %s\n' "${FILE_COUNTS[${f}]}" "${f}"
        done | sort -rn
        printf 'TOTAL %d\n' "${TOTAL}"
        ;;
    dirs)
        for d in "${!DIR_COUNTS[@]}"; do
            [ "${DIR_COUNTS[${d}]}" -gt 0 ] && printf '%d  %s\n' "${DIR_COUNTS[${d}]}" "${d}"
        done | sort -rn
        printf 'TOTAL %d\n' "${TOTAL}"
        ;;
esac

exit 0
