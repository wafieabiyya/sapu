#!/bin/bash
# Build the release archives into dist/. Usage: ./build.sh VERSION
set -euo pipefail
cd "$(dirname "$0")"
version=$1
rm -rf dist
mkdir -p dist/pkg
cp LICENSE README.md dist/pkg/

# The libraries inside the binary ask for their license to be shipped with it.
GOOS=darwin go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Version}}{{"\t"}}{{.Dir}}{{end}}{{end}}' . |
  sort -u | while IFS=$'\t' read -r name dir; do
    [ -n "$name" ] || continue
    printf '==== %s ====\n\n' "$name"
    cat "$dir"/LICENSE*
    printf '\n\n'
  done > dist/pkg/THIRD_PARTY_LICENSES
{ printf '==== Go standard library ====\n\n'; cat "$(go env GOROOT)/LICENSE"; } >> dist/pkg/THIRD_PARTY_LICENSES

for arch in arm64 amd64; do
  CGO_ENABLED=0 GOOS=darwin GOARCH=$arch go build -trimpath -ldflags '-s -w' -o dist/pkg/sapu .
  tar -czf "dist/sapu_${version}_darwin_${arch}.tar.gz" -C dist/pkg sapu LICENSE README.md THIRD_PARTY_LICENSES
done
rm -rf dist/pkg
(cd dist && shasum -a 256 ./*.tar.gz | sed 's|\./||' > checksums.txt)
cat dist/checksums.txt
