#!/usr/bin/env bash
# Cross-read actual SQLite databases and logical backups without a checkout.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
scratch=$(mktemp -d "${TMPDIR:-/tmp}/netscope-v4.XXXXXXXX")
scratch=$(cd "$scratch" && pwd -P)
trap 'rm -rf -- "$scratch"' EXIT
export GOPROXY=off GOWORK=off

# The fixture only exists in the test overlay. Each version uses its own
# unmodified database and JSON implementations, even with uncommitted edits.
cat > "$scratch/overlay.json" <<'JSON'
{"Replace":{"internal/journal/compat_test.go":"internal/journal/testdata/compat_test.go"}}
JSON
build_reader() {
    go test -mod=readonly -overlay="$scratch/overlay.json" -c -o "$scratch/$1.test" ./internal/journal
}
build_reader current

check_transfer() {
    local version=$1 mode=$2 tz=$3 dest=$4 source=${5:-}
    mkdir "$dest"
    case "$mode" in
        open) cp "$source/history.sqlite3" "$dest/" ;;
        restore)
            mkdir "$dest/backups"
            cp "$source/out.json" "$dest/backups/netscope-transfer.json" ;;
        seed) ;;
        *) return 2 ;;
    esac
    (cd "$dest" && TZ="$tz" "$scratch/$version.test" -test.run '^TestBackupInteroperability$' -transfer="$mode")
    test -s "$dest/state.json"
    test -s "$dest/out.json"
    cmp seed/state.json "$dest/state.json"
    printf 'PASS %s (%s)\n' "$dest" "$tz"
}

# Keep the database, JSON and executable for each baseline independent.
check_baseline() {
    local release=$1 base=$2
    local dir="$scratch/$release"
    printf 'Cross-reading %s (%s)\n' "$release" "$base"
    git cat-file -e "$base^{commit}"
    mkdir -p "$dir/src"
    git archive "$base" -- go.mod go.sum internal | tar -x -C "$dir/src"
    mkdir -p "$dir/src/internal/journal/testdata"
    cp internal/journal/testdata/compat_test.go "$dir/src/internal/journal/testdata/"
    (cd "$dir/src" && build_reader "$release")
    (
        cd "$dir"
        check_transfer "$release" seed    Asia/Kathmandu      seed
        check_transfer current    open    America/New_York    old-db-in-new   seed
        check_transfer current    restore Pacific/Kiritimati  old-file-in-new seed
        check_transfer "$release" open    UTC                 new-db-in-old   old-file-in-new
        check_transfer "$release" restore Asia/Shanghai       new-file-in-old old-db-in-new
        check_transfer current    restore America/Los_Angeles full-circle     new-file-in-old
    )
    printf 'Verified all six transfers against %s\n' "$release"
}
check_baseline v0.13.1 22fa631598dc94ca274eeec3769ad0fdf5494a54
check_baseline v0.14.0 0a2fcad23bf48a132bd24cf169f76d06c5f4e4dd
