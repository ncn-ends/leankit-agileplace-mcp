#!/usr/bin/env bash

set -euo pipefail

cd "$(dirname "$0")/.."

build() {
  local version="$1"

  rm -rf dist
  mkdir -p dist

  build_one windows amd64 "$version" dist/leankit-agileplace-mcp-windows.exe
  build_one linux amd64 "$version" dist/leankit-agileplace-mcp-linux

  # macOS: build both CPU types, then merge them into one universal binary
  # that runs natively on Apple Silicon and Intel Macs.
  build_one darwin arm64 "$version" dist/mac-arm64
  build_one darwin amd64 "$version" dist/mac-amd64

  local lipo
  if command -v lipo >/dev/null; then
    lipo=lipo
  elif command -v llvm-lipo >/dev/null; then
    lipo=llvm-lipo
  else
    echo "need lipo or llvm-lipo to build the macOS binary (run inside nix develop)" >&2
    exit 1
  fi
  "$lipo" -create -output dist/leankit-agileplace-mcp-macos dist/mac-arm64 dist/mac-amd64
  rm dist/mac-arm64 dist/mac-amd64
  echo "built dist/leankit-agileplace-mcp-macos (universal)"

  # SHA-256 of each binary. cd into dist so the file names in checksums.txt
  # are bare (leankit-agileplace-mcp-linux, not dist/leankit-agileplace-mcp-linux).
  # Linux has sha256sum; macOS (the CI runner) has shasum. Both print the same format.
  (
    cd dist
    if command -v sha256sum >/dev/null; then
      sha256sum leankit-agileplace-mcp-* > checksums.txt
    else
      shasum -a 256 leankit-agileplace-mcp-* > checksums.txt
    fi
  )
  echo "wrote dist/checksums.txt"
}

build_one() {
  local os="$1" arch="$2" version="$3" out="$4"

  # avoids using C compiler, so it's a fully static binary that doesn't require anything to be installed
  GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 \
    go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out" .

  echo "built $out"
}

if [ "${1:-}" = build ]; then
  if [ -z "${2:-}" ]; then
    echo "usage: $0 build <version>" >&2
    exit 1
  fi
  build "$2"
  exit 0
fi

current="$(git tag --list '[0-9]*' --sort=-v:refname | head -n 1)"

prefix="$(date +%y).$(date +%-m)"

if [[ "$current" == "$prefix".* ]]; then
  n="${current##*.}"      
  next="$prefix.$((n + 1))"
else
  next="$prefix.1"
fi

echo "Current version: ${current:-none (no releases yet)}"
read -r -p "Bump to $next and release? [y/N] " answer
case "$answer" in
  y | Y | yes) ;;
  *) echo "Cancelled."; exit 0 ;;
esac

build "$next"

git tag -a "$next" -m "Release $next"
echo "Created tag $next."

read -r -p "Push master and $next to GitHub now? This starts the release build. [y/N] " answer
case "$answer" in
  y | Y | yes)
    git push --atomic origin master "$next"
    echo "Pushed. Watch the build under the repo's Actions tab."
    ;;
  *)
    echo "Not pushed. Push later with:  git push --atomic origin master $next"
    echo "Or undo the tag with:         git tag -d $next"
    ;;
esac
