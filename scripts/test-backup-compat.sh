#!/usr/bin/env bash
# Cross-read actual SQLite databases and logical backups without a checkout.
set -euo pipefail
umask 077
cd "$(dirname "$0")/.."
base=22fa631598dc94ca274eeec3769ad0fdf5494a54 # v0.13.1
git cat-file -e "$base^{commit}"
scratch=$(mktemp -d "${TMPDIR:-/tmp}/netscope-v4.XXXXXXXX")
scratch=$(cd "$scratch" && pwd -P)
trap 'rm -rf -- "$scratch"' EXIT
export GOPROXY=off GOWORK=off

# The fixture only exists in the test overlay. Both versions use their own
# unmodified database and JSON implementations, even with uncommitted edits.
mkdir "$scratch/old"
git archive "$base" -- go.mod go.sum internal | tar -x -C "$scratch/old"
mkdir -p "$scratch/old/internal/journal/testdata"
cp internal/journal/testdata/compat_test.go "$scratch/old/internal/journal/testdata/"
cat > "$scratch/overlay.json" <<'JSON'
{"Replace":{"internal/journal/compat_test.go":"internal/journal/testdata/compat_test.go"}}
JSON
build_reader() {
    go test -mod=readonly -overlay="$scratch/overlay.json" -c -o "$scratch/$1.test" ./internal/journal
}
(cd "$scratch/old" && build_reader old)
build_reader current

cd "$scratch"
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
check_transfer old     seed    Asia/Kathmandu      seed
check_transfer current open    America/New_York    old-db-in-new   seed
check_transfer current restore Pacific/Kiritimati  old-file-in-new seed
check_transfer old     open    UTC                 new-db-in-old   old-file-in-new
check_transfer old     restore Asia/Shanghai       new-file-in-old old-db-in-new
check_transfer current restore America/Los_Angeles full-circle     new-file-in-old
