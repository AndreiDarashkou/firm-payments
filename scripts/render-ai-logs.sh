#!/usr/bin/env bash
# Renders the raw Claude Code transcripts in ai-logs/raw/*.jsonl into readable Markdown in
# ai-logs/rendered/ (same base name, .md). The raw files stay the unedited source of truth.
#
# Shown: user prompts (also those sent mid-turn), Claude's replies, its visible reasoning, every
# tool call with its input and result (collapsed; long ones truncated, the full text is in raw/).
# Skipped: harness bookkeeping (hook output, tool listings, snapshots, request metadata).
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
raw_dir="$root/ai-logs/raw"
out_dir="$root/ai-logs/rendered"
mkdir -p "$out_dir"

# shellcheck disable=SC2016 # $vars below are jq's, not the shell's
render='
def cut($n): if length > $n then .[0:$n] + "\n… [truncated: \(length - $n) more characters, see the raw log]" else . end;
def fence: "`````\n" + . + "\n`````";
def time: if . then .[11:16] + " UTC" else "" end;
def text_of: if type == "string" then . else ([.[]? | select(.type == "text") | .text] | join("\n")) end;
def tool_title:
  .name + (
    if .input.description then ": " + .input.description
    elif .input.file_path then ": " + (.input.file_path | sub(".*/firm-payments/"; ""))
    elif .input.command then ": " + (.input.command | split("\n")[0] | .[0:100])
    elif .input.skill then ": " + .input.skill
    else "" end);
# A tool input shown the way it reads best: shell commands and file contents as text.
def tool_input:
  if .name == "Bash" then .input.command | cut(3000) | fence
  elif .name == "Write" then .input.content | cut(3000) | fence
  elif .name == "Edit" then
    "Replace:\n\n\(.input.old_string | cut(1500) | fence)\n\nWith:\n\n\(.input.new_string | cut(1500) | fence)"
  else .input | tojson | cut(3000) | fence end;
def user_prompt:
  if test("^<command-name>") then
    "`" + (capture("<command-name>(?<c>[^<]*)</command-name>").c) + "` _(slash command)_"
  elif test("^<local-command-stdout>") then empty
  else . end;

# Results by tool call id, so each call is shown together with its result.
([.[] | select(.type == "user") | .message.content | arrays | .[]
  | select(.type == "tool_result") | {key: .tool_use_id, value: (.content | text_of)}]
 | from_entries) as $results
| ([.[] | .timestamp // empty] | sort) as $times
| ([.[] | select(.type == "assistant") | .message.model // empty] | unique | join(", ")) as $models

| "# AI session log `\($session)`\n\n"
+ "Claude Code transcript rendered from [`raw/\($file)`](../raw/\($file)) (the unedited source). "
+ "Times are UTC, \($times[0][0:10]) \($times[0] | time) – \($times[-1][0:10]) \($times[-1] | time). Model: \($models).\n\n"
+ "Tool calls are collapsed: click to see the input and the result.\n",

(.[]
 | select(.isSidechain != true)
 | if .type == "user" and (.isMeta | not) and (.message.content | type == "string") then
     (.message.content | user_prompt) as $p
     | "\n---\n\n## 👤 User · \(.timestamp | time)\n\n\($p)\n"
   elif .type == "user" and (.isMeta | not) and (.message.content | type == "array")
        and ([.message.content[] | select(.type == "text")] | length > 0) then
     "\n---\n\n## 👤 User · \(.timestamp | time)\n\n\(.message.content | text_of)\n"
   elif .type == "attachment" and .attachment.type == "queued_command" then
     "\n---\n\n## 👤 User (sent while Claude was working) · \(.attachment.timestamp | time)\n\n\(.attachment.prompt)\n"
   elif .type == "assistant" then
     .timestamp as $ts
     | .message.content[]
     | if .type == "text" and (.text | length > 0) then
         "\n### 🤖 Claude · \($ts | time)\n\n\(.text)\n"
       elif .type == "thinking" and (.thinking | length > 0) then
         "\n<details><summary>💭 Thinking</summary>\n\n\(.thinking | cut(4000) | fence)\n\n</details>\n"
       elif .type == "tool_use" then
         "\n<details><summary>🔧 \(tool_title | gsub("<"; "&lt;"))</summary>\n\n"
         + "**Input**\n\n\(tool_input)\n\n"
         + "**Result**\n\n\(($results[.id] // "(no result recorded)") | cut(3000) | fence)\n\n</details>\n"
       else empty end
   else empty end)
'

# The first prompt of a session that isn't a slash command: a one-line summary for the index.
first_prompt='[.[] | select(.type == "user" and (.isMeta | not) and (.message.content | type == "string"))
  | .message.content | select(test("^<") | not)][0] // "" | split("\n")[0] | .[0:150] | gsub("\\|"; "\\|")'

index="$out_dir/README.md"
{
  echo "# AI session logs"
  echo
  echo "Claude Code sessions of this assignment, oldest first, rendered by \`scripts/render-ai-logs.sh\`"
  echo "(\`make ai-logs\`). The unedited transcripts are in [\`../raw/\`](../raw/)."
  echo
  echo "| Session | Started | First prompt |"
  echo "|---|---|---|"
} >"$index"

# Oldest first by the first timestamp in each file (file names start with the date only).
for raw in $(for f in "$raw_dir"/*.jsonl; do
  printf '%s %s\n' "$(jq -r 'select(.timestamp) | .timestamp' "$f" | sort | head -n1)" "$f"
done | sort | cut -d' ' -f2-); do
  file="$(basename "$raw")"
  name="${file%.jsonl}"
  session="${name:11}" # drop the YYYY-MM-DD- prefix
  jq -rs --arg file "$file" --arg session "$session" "$render" "$raw" >"$out_dir/$name.md"
  started="$(jq -r 'select(.timestamp) | .timestamp' "$raw" | sort | head -n1)"
  echo "| [\`${session:0:8}\`]($name.md) | ${started:0:10} ${started:11:5} UTC | $(jq -rs "$first_prompt" "$raw") |" >>"$index"
  echo "rendered ai-logs/rendered/$name.md"
done
