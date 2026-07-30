# mcp-apple-script — Reminders domain

Date: 2026-07-30
Status: approved

## Purpose

A local MCP server that lets an MCP client manage Apple Reminders on macOS by driving
Reminders.app through AppleScript. Reminders is the first domain; the layout is built so
later domains (Notes, Calendar, Messages) are added as sibling packages without editing
existing ones.

## Non-goals

- No recurrence rules, subtasks, tags, locations, or shared-list management.
- No remote transport. stdio only — the server drives a GUI app on the local machine.
- No caching or local mirror of Reminders data. Every call hits Reminders.app.

## Runtime

- Go 1.25, module `github.com/eduardvoiculescu/mcp-apple-script`.
- `github.com/modelcontextprotocol/go-sdk` v1.7.0.
- Tools registered with the generic `mcp.AddTool[In, Out]`, so input and output JSON
  Schemas are inferred from Go structs and property descriptions come from `jsonschema`
  struct tags. No hand-written schemas.

## Layout

```
cmd/mcp-apple-script/main.go        wire domains onto a server, run stdio transport
internal/osascript/runner.go        Runner interface + exec-backed implementation
internal/reminders/tools.go         Register(s, svc): tool defs, In/Out structs
internal/reminders/service.go       the eight operations
internal/reminders/reminder.go      Reminder, List, Priority
internal/reminders/scripts.go       go:embed of scripts/, script name constants
internal/reminders/scripts/*.applescript
```

A new domain is a new `internal/<domain>/` package exposing its own `Register`, plus one
line in `main.go`. `internal/osascript` is shared; nothing else is.

## Runner seam

```go
type Runner interface {
    Run(ctx context.Context, script string, args ...string) (string, error)
}
```

The exec implementation writes the script to `osascript -` on stdin and appends `args` as
process arguments, which AppleScript receives as `on run argv`. User values therefore
never appear in script source, so a reminder name containing quotes, backslashes, or
newlines cannot break parsing or inject AppleScript. This is the single reason the design
uses static embedded scripts rather than templates.

Unit tests substitute a fake Runner that asserts the script name and argv and returns
canned stdout. `internal/reminders` never imports `os/exec`.

Every call runs under a 30s context. On expiry the process is killed: `osascript` blocks
indefinitely while macOS shows an Automation permission prompt.

## Tools

| Tool | Input | Output |
| --- | --- | --- |
| `create_reminder` | `name`\*, `list_name`, `notes`, `due_date`, `priority` | created reminder |
| `update_reminder` | `id`\*, `name`, `notes`, `due_date`, `priority`, `completed` | updated reminder |
| `delete_reminder` | `id`\* | `id`, `deleted` |
| `list_reminders` | `list_name`, `include_completed` (false), `limit` (100) | reminders |
| `create_list` | `name`\* | created list |
| `update_list` | `id`\*, `name`\* | updated list |
| `delete_list` | `id`\* | `id`, `deleted` |
| `list_lists` | — | lists |

\* required.

A reminder is `{id, name, notes, list_name, due_date, priority, completed}`. A list is
`{id, name}`. `id` is the Reminders identifier (`x-apple-reminderkit://...`); mutations
address reminders by `id` only, never by name, so duplicate names are never ambiguous.
Callers discover ids through `list_reminders` / `list_lists`.

`list_name` omitted on create means `default list`.

`priority` is `none` | `low` | `medium` | `high`, mapped to AppleScript `0` | `9` | `5` |
`1`. The mapping lives in Go; the magic numbers never reach the tool schema.

Annotations: `ReadOnlyHint` on both `list_*` tools, `DestructiveHint` on both `delete_*`
tools.

## Dates

`due_date` is RFC 3339 on the wire. Go parses it and passes year, month, day, hour, and
minute as separate argv items; the script rebuilds an AppleScript `date` by assigning
those components numerically. `date "…"` string coercion is never used — it resolves
against the machine's locale and silently misreads unfamiliar formats.

A naive RFC 3339 timestamp (no offset) is interpreted as machine-local time, matching what
Reminders.app displays. An explicit offset is converted to local time before the split.

Gotcha to encode in the scripts: set `day` to 1 before setting `month`. Assigning a month
while `day` is 29–31 rolls the date into the following month.

## Absent versus cleared

argv carries only strings, so `update_reminder` cannot distinguish "leave `notes` alone"
from "make `notes` empty". Fields that were not supplied are sent as the sentinel
`~~unset~~`, a constant shared between Go and the scripts; a script skips any field equal
to the sentinel and assigns every other field, including the empty string. Passing
`notes: ""` therefore clears the note.

## List output

List scripts emit records joined by `\x1e`, fields within a record joined by `\x1f`, in a
fixed field order. Go splits on those separators. AppleScript has no JSON or string-escape
primitives, so assembling JSON there would reintroduce the quoting problem the argv design
eliminates; the separators cannot occur in Reminders text.

## Errors

A non-zero `osascript` exit becomes a tool error (`CallToolResult.IsError`) carrying the
stderr text, not a transport error, so the model sees the failure and can react. Two cases
get a rewritten message:

- Automation permission denied (`-1743`) → names the fix: System Settings › Privacy &
  Security › Automation → enable Reminders for the client app.
- A named list that does not exist → scripts raise `error "list \"X\" not found" number
  -1728`; the service surfaces it verbatim.

Under the stdio transport, stdout is the JSON-RPC stream. All logging goes to stderr; a
stray `fmt.Println` corrupts the protocol.

## Testing

Unit tests (default build, hermetic, no macOS permissions) use the fake Runner and cover
argv construction, the date component split including the month-rollover guard, sentinel
handling, priority mapping, and stdout parsing — including malformed and empty output.

Integration tests (`-tags integration`) drive the real Reminders.app: they create a scratch
list named `MCP Test <pid>`, run the create/update/list/delete cycle inside it, and delete
it in cleanup. They exist to prove the `.applescript` files parse and that every property
name is real, which the fake Runner cannot show. The user's own lists are never touched.

## Code style

Comments annotate; they do not narrate. A comment is justified only where the code cannot
speak for itself — the month-rollover guard, the sentinel contract, the stdout-is-protocol
constraint. Exported identifiers get doc comments per Go convention. Nothing else.
