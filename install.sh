#!/bin/sh
# Installs the latest sapu release into ~/.local/bin, without sudo.
#   curl -fsSL https://raw.githubusercontent.com/wafieabiyya/sapu/main/install.sh | sh
# Set SAPU_DIR to install somewhere else.
set -eu

fail() {
  echo "sapu: $1" >&2
  exit 1
}

# Everything is in a function, so a download that stops halfway runs nothing.
main() {
  repo=https://github.com/wafieabiyya/sapu
  dir=${SAPU_DIR:-$HOME/.local/bin}

  [ "$(uname -s)" = Darwin ] || fail "it only works on macOS."
  [ "$(id -u)" != 0 ] || fail "please install without sudo."
  arch=amd64
  if [ "$(uname -m)" = arm64 ] || [ "$(sysctl -n sysctl.proc_translated 2>/dev/null || echo 0)" = 1 ]; then
    arch=arm64
  fi

  latest=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "$repo/releases/latest") || fail "cannot reach GitHub."
  tag=${latest##*/}
  case $tag in
    v[0-9]*) ;;
    *) fail "no release found." ;;
  esac
  file=sapu_${tag#v}_darwin_$arch.tar.gz

  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  echo "Downloading sapu ${tag#v} for $arch"
  curl -fsSL -o "$tmp/$file" "$repo/releases/download/$tag/$file" || fail "cannot download $file."
  curl -fsSL -o "$tmp/checksums.txt" "$repo/releases/download/$tag/checksums.txt" || fail "cannot download the checksums."
  (cd "$tmp" && grep " $file\$" checksums.txt | shasum -a 256 -c - >/dev/null 2>&1) ||
    fail "the download is damaged, nothing was installed."

  tar -xzf "$tmp/$file" -C "$tmp" sapu
  mkdir -p "$dir"
  mv -f "$tmp/sapu" "$dir/sapu"
  echo "Installed $("$dir/sapu" --version) in $dir"

  case ":$PATH:" in
    *":$dir:"*) echo "Run it with: sapu" ;;
    *)
      echo "Your terminal does not look in that folder yet. Run this once, then open a new terminal:"
      echo "  echo 'export PATH=\"$dir:\$PATH\"' >> ~/.zshrc"
      ;;
  esac
}

main
