#!/usr/bin/env bash

set -euo pipefail

cd "$(dirname "$0")/.."

build() {
  local version="$1"

  rm -rf dist
  mkdir -p dist

  local target os arch ext out
  for target in windows/amd64 windows/arm64 darwin/arm64 darwin/amd64 linux/amd64 linux/arm64; do
    os="${target%/*}"
    arch="${target#*/}"

    ext=""
    if [ "$os" = windows ]; then ext=".exe"; fi

    out="dist/leankit-agileplace-mcp-$os-$arch$ext"

    # avoids using C compiler, so it's a fully static binary that doesn't require anything to be installed
    GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 \
      go build -trimpath -ldflags "-s -w -X main.version=$version" -o "$out" .

    echo "built $out"
  done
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
    git push origin master "$next"
    echo "Pushed. Watch the build under the repo's Actions tab."
    ;;
  *)
    echo "Not pushed. Push later with:  git push origin master $next"
    echo "Or undo the tag with:         git tag -d $next"
    ;;
esac
