#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

label=dev.rhapsode.server
plist="$HOME/Library/LaunchAgents/$label.plist"
data="${XDG_CONFIG_HOME:-$HOME/.config}/rhapsode"
ledger="$data/rhapsode.db"
log="$data/rhapsode.log"
bin=$(go env GOBIN)
bin=${bin:-$(go env GOPATH)/bin}

go install ./cmd/rhap ./cmd/rhapsode-server
mkdir -p "$data" "$(dirname "$plist")"
chmod 700 "$data"

previous=$(plutil -extract ProgramArguments.2 raw -o - "$plist" 2>/dev/null) || previous="$PWD/.rhapsode/rhapsode.db"

domain="gui/$(id -u)"
if launchctl print "$domain/$label" >/dev/null 2>&1; then
  launchctl bootout "$domain/$label"
  while launchctl print "$domain/$label" >/dev/null 2>&1; do sleep 0.2; done
fi

# Earlier installs kept the ledger in a checkout. The original is left in place.
if [ ! -e "$ledger" ] && [ -f "$previous" ]; then
  rm -f "$ledger.partial"
  (cd "$data" && sqlite3 "$previous" ".backup rhapsode.db.partial")
  mv "$ledger.partial" "$ledger"
  echo "Copied the ledger from $previous to $ledger"
fi

plutil -create xml1 "$plist"
plutil -insert Label -string "$label" "$plist"
plutil -insert ProgramArguments -array "$plist"
for arg in "$bin/rhapsode-server" -db "$ledger"; do
  plutil -insert ProgramArguments -string "$arg" -append "$plist"
done
plutil -insert RunAtLoad -bool true "$plist"
plutil -insert KeepAlive -bool true "$plist"
plutil -insert StandardOutPath -string "$log" "$plist"
plutil -insert StandardErrorPath -string "$log" "$plist"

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
