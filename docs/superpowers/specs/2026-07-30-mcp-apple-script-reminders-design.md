# mcp-apple-script — Reminders domain

Date: 2026-07-30
Status: superseded by 2026-07-30-mcp-apple-eventkit-design.md

Superseded because Reminders' scripting dictionary exposes no recurrence property, so this
design cannot reach a stated goal, and because its Scripting constraints section documents
performance the substrate cannot escape. That section is kept: it records why AppleScript
behaves this way, and none of it applies to the EventKit implementation.

## Purpose

A local MCP server that lets an MCP client manage Apple Reminders on macOS by driving
Reminders.app through AppleScript. Reminders is the first domain; the layout is built so
later domains (Notes, Calendar, Messages) are added as sibling packages without editing
existing ones.

## Non-goals

- No recurrence rules, subtasks, tags, locations, or shared-list management. Recurrence is
  wanted as a follow-up, so nothing here should foreclose it: it arrives as extra fields on
  the existing create/update tools, not a new tool.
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

Every call runs under a 60s context, overridable with `MCP_APPLESCRIPT_TIMEOUT`. On expiry
the process is killed. `osascript` blocks indefinitely while macOS shows an Automation
permission prompt, and Reminders.app also stalls on its own — during design spikes a read
that normally took 1s hung past 60s, then returned instantly minutes later.

## Tools

| Tool | Input | Output |
| --- | --- | --- |
| `create_reminder` | `name`\*, `list_name`, `notes`, `due_date`, `priority` | created reminder |
| `update_reminder` | `id`\*, `list_name`\*, `name`, `notes`, `due_date`, `priority`, `completed` | updated reminder |
| `delete_reminder` | `id`\*, `list_name`\* | `id`, `deleted` |
| `list_reminders` | `list_name`, `include_completed` (false), `limit` (100) | reminders |
| `create_list` | `name`\* | created list |
| `update_list` | `id`\*, `name`\* | updated list |
| `delete_list` | `id`\* | `id`, `deleted` |
| `list_lists` | — | lists |

\* required.

A reminder is `{id, name, notes, list_name, due_date, priority, completed}`. A list is
`{id, name}`. A reminder `id` looks like `x-apple-reminder://<UUID>`; a list `id` is a bare
UUID. Mutations address a reminder by `id` *and* `list_name`, never by name, so duplicate
names are never ambiguous. Callers discover both through `list_reminders`, which returns
`list_name` on every record for exactly this reason.

`list_name` is required on mutation because a bare id has no usable lookup path: a global
`reminder id "…"` never returned within 60s against a 388-reminder store, while the
list-scoped `reminder id "…" of list "NAME"` resolves in ~2s on a small list and ~16s on
that 388-reminder list. See Scripting constraints.

`list_name` omitted on create means `default list`.

`priority` is `none` | `low` | `medium` | `high`, mapped to AppleScript `0` | `9` | `5` |
`1`. The mapping lives in Go; the magic numbers never reach the tool schema.

Annotations: `ReadOnlyHint` on both `list_*` tools, `DestructiveHint` on both `delete_*`
tools.

## Scripting constraints

Reminders' AppleScript bridge is slow and has sharp edges. All of the following was
measured during design spikes against a live store (a 388-reminder list and a small scratch
list) and dictates how the scripts must be written.

**Never hold a reminder reference and then read or write through it.** `set r to first
reminder of list "Todo"` followed by `name of r` hung past 20s, while the inline `name of
first reminder of list "Todo"` returned in 1s. The same applies to writes: four `set` calls
through a held reference exceeded 30s, while the same four restating the full `reminder id
X of list "NAME"` specifier each time took one second in total. `set properties of r to
{…}`, one event in principle, also exceeded 30s. Every script therefore restates the whole
specifier for every access.

**This includes the reference `make` returns.** `id of (make new reminder …)` measured 55s.
Creating the reminder and then reading `properties of last reminder of target` — it was
appended, so it is last — takes 3s. `create_reminder.applescript` does that and falls back
to a name search if the list came back ordered differently. Fixing this one statement took
the integration suite from 477s to 68s.

**Read all properties in one event via `properties of`.** That returns a list of records,
which is local data — subsequent field access costs nothing. Reading properties one at a
time, or evaluating a second `whose` filter for a second property, times out: two
`whose`-filtered bulk reads against the 388-reminder list exceeded 25s together.

**Reminders-specific record keys only resolve inside the `tell` block.** Outside it,
`name of rec` works because `name` is a standard AppleScript term, but `priority of rec`
fails — the record carries raw four-char codes (`«class prio»`). So the loop that reads
records stays inside `tell application "Reminders"`.

**`set text item delimiters` fails inside the `tell` block** with `-10006`. Scripts build
strings by explicit concatenation instead, which they need to do anyway.

**Records cannot be coerced to text.** `properties of reminder 1 as text` yields mojibake.

**Cost scales with the number of items touched, not list size.** 388 names took 16s; the
same list filtered by `whose completed is false` returned 3 records in 4s; the full
properties read on a two-item list took 3s. Consequences for `list_reminders`: the default
`include_completed: false` becomes a `whose completed is false` filter evaluated app-side,
and `limit` is applied app-side as `reminders 1 thru N of list "…"` — never by fetching
everything and truncating in Go.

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

A `missing value` field is emitted as the empty string, so a reminder with no due date and
no notes yields empty positions rather than a short record. Dates are emitted in the same
RFC 3339 shape they arrive in, zero-padded with `text -2 thru -1 of ("0" & n)`; a spike
confirmed `2026-08-15T09:30:00` survives the write-then-read round trip intact.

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
