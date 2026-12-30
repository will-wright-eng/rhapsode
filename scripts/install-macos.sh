#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

label=dev.rhapsode.server
plist="$HOME/Library/LaunchAgents/$label.plist"
data="$HOME/Library/Application Support/rhapsode"
log="$HOME/Library/Logs/rhapsode.log"
bin=$(go env GOBIN)
bin=${bin:-$(go env GOPATH)/bin}

go install ./cmd/rhap ./cmd/rhapsode-server
mkdir -p "$data" "$(dirname "$plist")" "$(dirname "$log")"
chmod 700 "$data"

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

domain="gui/$(id -u)"
if launchctl print "$domain/$label" >/dev/null 2>&1; then
  launchctl bootout "$domain/$label"
  while launchctl print "$domain/$label" >/dev/null 2>&1; do sleep 0.2; done
fi
launchctl bootstrap "$domain" "$plist"

for _ in $(seq 50); do
  if "$bin/rhap" kinds >/dev/null 2>&1; then
    "$bin/rhap" doctor
    exit 0
  fi
  sleep 0.2
done
echo "The server did not start. See $log" >&2
exit 1
