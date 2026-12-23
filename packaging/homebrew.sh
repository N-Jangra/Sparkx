#!/bin/sh
# Prints a Homebrew formula for the macOS archives of one release.
# usage: homebrew.sh VERSION REPO_URL DISTDIR
set -eu
version=$1 repo=$2 dist=$3
sum() { sha256sum "$dist/sparkx-$version-macos-$1.tar.gz" | cut -d' ' -f1; }
cat <<FORMULA
class Sparkx < Formula
  desc "File and text transfer over your local network"
  homepage "$repo"
  version "$version"
  license "MIT"

  on_macos do
    on_arm do
      url "$repo/releases/download/v$version/sparkx-$version-macos-arm64.tar.gz"
      sha256 "$(sum arm64)"
    end
    on_intel do
      url "$repo/releases/download/v$version/sparkx-$version-macos-amd64.tar.gz"
      sha256 "$(sum amd64)"
    end
  end

  def install
    bin.install "sparkx"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/sparkx version")
  end
end
FORMULA
