#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/.."

dry_run=
case "${1:-}" in
  "") ;;
  --dry-run) dry_run=1 ;;
  *) echo "usage: $0 [--dry-run]" >&2; exit 2 ;;
esac

claude=${CLAUDE_CONFIG_DIR:-$HOME/.claude}
codex=${CODEX_HOME:-$HOME/.codex}
skills=$HOME/.agents/skills
rhap=${RHAP_BIN:-$(command -v rhap || true)}
stamp=$(date +%Y%m%dT%H%M%S)
begin='<!-- rhapsode:begin -->'
end='<!-- rhapsode:end -->'
changes=0

fail() { echo "$*" >&2; exit 1; }
command -v jq >/dev/null || fail "jq is required"
[ -x "$rhap" ] || fail "rhap is not on PATH. Run make install first"
instructions=$("$rhap" instructions)
"$rhap" context --hook </dev/null >/dev/null 2>&1 || fail "rhap is out of date. Run make install first"

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

# Writes through symlinks and keeps permissions, so linked dotfiles survive.
apply() {
  local target=$1 candidate=$2 current=$1
  [ -e "$target" ] || current=/dev/null
  if [ "$current" != /dev/null ] && cmp -s "$target" "$candidate"; then
    echo "unchanged  $target"
    return
  fi
  changes=$((changes + 1))
  echo "update     $target"
  diff -u "$current" "$candidate" | sed '1,2d; s/^/    /' || true
  [ -z "$dry_run" ] || return 0
  mkdir -p "$(dirname "$target")"
  [ "$current" = /dev/null ] || cp -p "$target" "$target.rhapsode-backup-$stamp"
  cat "$candidate" > "$target"
}

plan_instruction() {
  local file=$1 out=$2
  [ -e "$file" ] || file=/dev/null
  local begins ends
  begins=$(grep -cxF "$begin" "$file" || true)
  ends=$(grep -cxF "$end" "$file" || true)
  if [ "$begins" = 1 ] && [ "$ends" = 1 ]; then
    BLOCK=$instructions awk -v begin="$begin" -v end="$end" '
      $0 == begin { print; print ENVIRON["BLOCK"]; skip = 1; next }
      $0 == end { skip = 0; closed = 1 }
      !skip { print }
      END { exit !closed || skip }' "$file" > "$out" || fail "Rhapsode markers are out of order in $1"
  elif [ "$begins$ends" != 00 ]; then
    fail "Rhapsode markers are incomplete in $1. Fix or remove them first"
  elif grep -qF 'Projects are tracked in Rhapsode' "$file"; then
    echo "keep       $1 already has a hand-pasted Rhapsode instruction"
    cat "$file" > "$out"
  else
    cat "$file" > "$out"
    [ ! -s "$out" ] || [ -z "$(tail -c 1 "$out")" ] || echo >> "$out"
    [ ! -s "$out" ] || echo >> "$out"
    printf '%s\n' "$begin" "$instructions" "$end" >> "$out"
  fi
}

plan_settings() {
  local file=$1 out=$2 permissions=${3:-} source=$1
  if [ ! -s "$file" ]; then
    source=$work/empty.json
    echo '{}' > "$source"
  fi
  jq --arg command "$(printf '%q' "$rhap") context --hook" --slurpfile snippet agents/hooks.json '
    def ours: (.command? // "") | test("(^|/)rhap context( --hook)?$");
    reduce ($snippet[0].hooks | to_entries[]) as $event (.;
      ($event.value[0].hooks[0] + {command: $command}) as $hook |
      if any(.hooks[$event.key][]?.hooks[]?; ours)
      then (.hooks[$event.key][].hooks[]? | select(ours)) += $hook
      else .hooks[$event.key] += [{hooks: [$hook]}]
      end)' "$source" > "$out" || fail "Could not read $file as hook settings. Nothing was changed"
  if [ -n "$permissions" ]; then
    jq --slurpfile ours "$permissions" '
      .permissions.allow = ((.permissions.allow // []) | . + ($ours[0].permissions.allow - .))
      ' "$out" > "$out.allowed" || fail "Could not read permissions in $file. Nothing was changed"
    mv "$out.allowed" "$out"
  fi
  if [ -s "$file" ] && [ "$(jq -S . "$file")" = "$(jq -S . "$out")" ]; then
    cat "$file" > "$out"
  fi
}

[ -d "$claude" ] || [ -d "$codex" ] || fail "Found neither $claude nor $codex"
for agent in "$claude" "$codex"; do
  if [ ! -d "$agent" ]; then
    echo "skip       $agent does not exist"
  elif [ "$agent" = "$claude" ]; then
    plan_instruction "$claude/CLAUDE.md" "$work/claude.md"
    plan_settings "$claude/settings.json" "$work/claude.json" agents/claude/permissions.json
  else
    plan_instruction "$codex/AGENTS.md" "$work/codex.md"
    plan_settings "$codex/hooks.json" "$work/codex.json"
  fi
done

apply "$skills/rhapsode-sweep/SKILL.md" agents/skills/rhapsode-sweep/SKILL.md
if [ -d "$claude" ]; then
  apply "$claude/CLAUDE.md" "$work/claude.md"
  apply "$claude/settings.json" "$work/claude.json"
  link=$claude/skills/rhapsode-sweep
  if [ -L "$link" ] && [ "$(readlink "$link")" = "$skills/rhapsode-sweep" ] || [ "$link" -ef "$skills/rhapsode-sweep" ]; then
    echo "unchanged  $link"
  elif [ -e "$link" ] || [ -L "$link" ]; then
    echo "keep       $link exists and is not the Rhapsode link"
  else
    changes=$((changes + 1))
    echo "link       $link -> $skills/rhapsode-sweep"
    [ -n "$dry_run" ] || { mkdir -p "$claude/skills"; ln -s "$skills/rhapsode-sweep" "$link"; }
  fi
fi
if [ -d "$codex" ]; then
  apply "$codex/AGENTS.md" "$work/codex.md"
  apply "$codex/rules/rhapsode.rules" agents/codex/rhapsode.rules
  hooks_changed=
  cmp -s "$codex/hooks.json" "$work/codex.json" || hooks_changed=1
  [ -z "$dry_run" ] || hooks_changed=
  apply "$codex/hooks.json" "$work/codex.json"
  if [ -n "$hooks_changed" ]; then
    echo "Open /hooks in Codex and trust these hooks. Codex skips new or changed hooks until then."
    jq -r --arg command "$(printf '%q' "$rhap") context --hook" '
      .hooks | to_entries[] | "    \(.key): \(.value[0].hooks[0].statusMessage)\n        \($command)"' agents/hooks.json
  fi
fi

if [ "$changes" = 0 ]; then
  echo "Everything is already installed."
elif [ -n "$dry_run" ]; then
  echo "$changes changes planned. Nothing was written."
else
  echo "$changes changes made. Replaced files have a .rhapsode-backup-$stamp copy beside them."
fi
