#!/bin/sh
# Installs Claude Deck Tmux.app into ~/Applications. It rebuilds only when the applet script changed:
# a rebuild changes the ad-hoc signature, which can make macOS forget the app's Documents permission.
set -eu
src="$(cd "$(dirname "$0")" && pwd)/main.applescript.in"
app="$HOME/Applications/Claude Deck Tmux.app"
tmux_bin=$(command -v tmux) || { echo "tmux not found on PATH (brew install tmux)" >&2; exit 1; }
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
sed "s#@TMUX@#$tmux_bin#" "$src" > "$tmp/main.applescript"
stamp=$(shasum -a 256 "$tmp/main.applescript" | cut -c1-16)
if [ -d "$app" ] && [ "$(plutil -extract ClaudeDeckScript raw "$app/Contents/Info.plist" 2>/dev/null || true)" = "$stamp" ]; then
	echo "$app is up to date"
	exit 0
fi
osacompile -s -o "$tmp/host.app" "$tmp/main.applescript"
plist="$tmp/host.app/Contents/Info.plist"
plutil -replace CFBundleIdentifier -string local.claude-deck.tmux "$plist"
plutil -replace CFBundleName -string "Claude Deck Tmux" "$plist"
plutil -replace LSUIElement -bool true "$plist"
plutil -replace ClaudeDeckScript -string "$stamp" "$plist"
codesign --force -s - "$tmp/host.app"
mkdir -p "$HOME/Applications"
rm -rf "$app"
mv "$tmp/host.app" "$app"
echo "installed $app"
echo "If an older one is running, run: claude-deck tmux-host stop (this ends deck sessions; resume them from the deck)."
