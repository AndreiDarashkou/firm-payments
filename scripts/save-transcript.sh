#!/usr/bin/env bash
# Claude Code hook (Stop / SessionEnd): copies the raw session transcript into ai-logs/raw/.
# Hook input arrives as JSON on stdin; we only need session_id and transcript_path.
set -euo pipefail

input="$(cat)"
session_id="$(jq -r '.session_id // empty' <<<"$input")"
transcript="$(jq -r '.transcript_path // empty' <<<"$input")"
[[ -n "$session_id" && -f "$transcript" ]] || exit 0

dest_dir="${CLAUDE_PROJECT_DIR:-$(pwd)}/ai-logs/raw"
mkdir -p "$dest_dir"

# Keep one file per session: reuse the existing name (date of first copy) on later hooks.
existing="$(ls "$dest_dir"/*-"$session_id".jsonl 2>/dev/null | head -n1 || true)"
dest="${existing:-$dest_dir/$(date +%Y-%m-%d)-$session_id.jsonl}"

cp "$transcript" "$dest"
