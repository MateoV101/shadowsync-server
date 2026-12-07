#!/bin/sh
set -eu

cd "$(dirname "$0")/.."
VERSION=${1:-$(cat VERSION)}
VERSION=${VERSION#v}
OUT=${2:-dist/$VERSION}
TARGETS=${TARGETS:-"linux/amd64 linux/arm64 darwin/amd64 darwin/arm64"}
MIN_CLIENT=$(sed -n 's/^const MinClient = "\(.*\)"$/\1/p' internal/version/version.go)

case "$VERSION" in
	[0-9]*.[0-9]*.[0-9]*) ;;
	*) echo "bad version $VERSION" >&2; exit 1 ;;
esac

if command -v sha256sum >/dev/null 2>&1; then
	sha256() { sha256sum "$1" | cut -d' ' -f1; }
else
	sha256() { shasum -a 256 "$1" | cut -d' ' -f1; }
fi

rm -rf "$OUT"
mkdir -p "$OUT"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

for t in $TARGETS; do
	os=${t%/*}
	arch=${t#*/}
	stage="$WORK/$os-$arch"
	mkdir -p "$stage"
	GOOS=$os GOARCH=$arch CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$stage/ss-server" ./cmd/ss-server
	cp LICENSE.md THIRD_PARTY_NOTICES "$stage/"
	tar -czf "$OUT/ss-server_${VERSION}_${os}_${arch}.tar.gz" -C "$stage" .
done

(cd "$OUT" && for f in ss-server_*; do printf '%s  %s\n' "$(sha256 "$f")" "$f"; done) > "$WORK/checksums.txt"
mv "$WORK/checksums.txt" "$OUT/checksums.txt"
printf '{"component":"server","version":"%s","min_client":"%s"}\n' "$VERSION" "$MIN_CLIENT" > "$OUT/release.json"
echo "built ss-server $VERSION into $OUT"
