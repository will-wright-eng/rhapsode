#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

label=dev.rhapsode.server
url=http://127.0.0.1:7337
plist="$HOME/Library/LaunchAgents/$label.plist"
data="${XDG_CONFIG_HOME:-$HOME/.config}/rhapsode"
log="$data/rhapsode.log"
bin=$(go env GOBIN)
bin=${bin:-$(go env GOPATH)/bin}

go install ./cmd/rhap ./cmd/rhapsode-server
mkdir -p "$data" "$(dirname "$plist")"
chmod 700 "$data"

domain="gui/$(id -u)"
if launchctl print "$domain/$label" >/dev/null 2>&1; then
  launchctl bootout "$domain/$label"
  while launchctl print "$domain/$label" >/dev/null 2>&1; do sleep 0.2; done
fi

plutil -create xml1 "$plist"
plutil -insert Label -string "$label" "$plist"
plutil -insert ProgramArguments -array "$plist"
for arg in "$bin/rhapsode-server" -db "$data/rhapsode.db"; do
  plutil -insert ProgramArguments -string "$arg" -append "$plist"
done
plutil -insert RunAtLoad -bool true "$plist"
plutil -insert KeepAlive -bool true "$plist"
plutil -insert StandardOutPath -string "$log" "$plist"
plutil -insert StandardErrorPath -string "$log" "$plist"

launchctl bootstrap "$domain" "$plist"

for _ in $(seq 50); do
  if "$bin/rhap" --server "$url" kinds >/dev/null 2>&1; then
    "$bin/rhap" --server "$url" doctor
    exit 0
  fi
  sleep 0.2
done
echo "The server did not start. See $log" >&2
exit 1
