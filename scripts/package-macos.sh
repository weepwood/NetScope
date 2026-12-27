#!/usr/bin/env bash
# Build a fresh release, then open the actual bundles delivered by both disk images.
set -euo pipefail
[[ $# == 1 && $(uname -s) == Darwin ]] || { echo "usage on macOS: $0 NEW_OUTPUT_DIRECTORY" >&2; exit 2; }
mkdir "$1"
out=$(cd "$1" && pwd -P)
cd "$(dirname "$0")/.."
version=$(plutil -extract version raw -o - mygo.json)
[[ "$version" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]
grep -Fxq "const Version = \"$version\"" internal/buildinfo/version.go
if [[ "${GITHUB_REF_TYPE:-}" == tag && "$GITHUB_REF_NAME" != "v$version" ]]; then
    echo "Release tag does not match bundle version $version" >&2
    exit 1
fi

work=$(mktemp -d "${TMPDIR:-/tmp}/netscope-pack.XXXXXXXX")
work=$(cd "$work" && pwd -P)
mounted=
cleanup() {
    if [[ -n "$mounted" ]]; then
        hdiutil detach "$mounted" || return 1
    fi
    rm -rf -- "$work"
}
trap cleanup EXIT
export CGO_ENABLED=1
prefix="NetScope-$version-macOS"

verify_bundle() {
    local app=$1 target=$2 info="$1/Contents/Info.plist" exe="$1/Contents/MacOS/NetScope"
    [[ -x "$exe" && -s "$app/Contents/Resources/AppIcon.icns" ]]
    [[ $(plutil -extract CFBundleIdentifier raw -o - "$info") == dev.weepwood.netscope ]]
    [[ $(plutil -extract CFBundleExecutable raw -o - "$info") == NetScope ]]
    [[ $(plutil -extract CFBundleShortVersionString raw -o - "$info") == "$version" ]]
    [[ $(plutil -extract CFBundleVersion raw -o - "$info") == "$version" ]]
    [[ $(plutil -extract LSMinimumSystemVersion raw -o - "$info") == 12.0 ]]
    local archs
    archs=$(lipo -archs "$exe")
    if [[ "$target" == "universal" ]]; then
        [[ "$archs" == "x86_64 arm64" || "$archs" == "arm64 x86_64" ]]
    else
        [[ "$archs" == "arm64" ]]
    fi
    codesign --verify --deep --strict --all-architectures --verbose=2 "$app"
    codesign -dv --verbose=4 "$app" 2>"$work/signature"
    grep -q 'Signature=adhoc' "$work/signature"
    cmp "$exe" "$work/build/darwin-$target/NetScope.app/Contents/MacOS/NetScope"
    echo "PASS $target ($archs) v$version · metadata, executable, icon, ad-hoc signature"
}

for target in arm64 universal; do
    go tool mygo build -platform "darwin/$target" -o "$work/build" -version "$version" -sign -
    stage="$work/build/darwin-$target"
    src="$stage/netscope-$version.dmg"
    [[ "$target" == universal ]] || src="$stage/netscope-$version-arm64.dmg"
    image="$out/$prefix-$target.dmg"
    cp "$src" "$image"
    hdiutil verify "$image"
    mountpoint="$work/mount-$target"
    mkdir "$mountpoint"
    hdiutil attach -readonly -nobrowse -noautoopen -mountpoint "$mountpoint" "$image"
    mounted="$mountpoint"
    [[ $(readlink "$mounted/Applications") == "/Applications" ]]
    verify_bundle "$mounted/NetScope.app" "$target"
    if [[ "$target" == universal ]]; then
        checks=(--app "$mounted/NetScope.app" --measure-idle)
        # The hosted runner may already support translated x86_64 processes.
        # Never install Rosetta or invoke its installer on a developer's Mac.
        if [[ "${GITHUB_ACTIONS:-}" == true && $(uname -m) == arm64 ]]; then
            if /usr/bin/arch -x86_64 /usr/bin/true; then
                checks+=(--check-intel-slice)
            else
                echo "::warning::x86_64 execution unavailable, verified Intel slice statically only"
            fi
        fi
        python3 scripts/test-macos-app.py "${checks[@]}"
    else
        python3 scripts/test-macos-app.py --app "$mounted/NetScope.app"
    fi
    hdiutil detach "$mounted"
    mounted=
done

archive="$out/$prefix-universal.zip"
ditto -c -k --sequesterRsrc --keepParent "$stage/NetScope.app" "$archive"
unzip -tq "$archive"
ditto -x -k "$archive" "$work/unpacked"
verify_bundle "$work/unpacked/NetScope.app" universal
cd "$out"
shasum -a 256 ./*.dmg ./*.zip | sed 's|  \./|  |' > SHA256SUMS.txt
shasum -a 256 -c SHA256SUMS.txt
