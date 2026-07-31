# mcp-apple — EventKit substrate

Date: 2026-07-30
Status: approved
Supersedes: 2026-07-30-mcp-apple-script-reminders-design.md

## Why this replaces the AppleScript design

The AppleScript implementation works and is tested, but it cannot do what this server is
for. Reminders' scripting dictionary has 13 properties on a reminder and none of them
concern recurrence, so "remind me every other Monday" is unreachable through AppleScript at
any level of effort. It is also slow in a way that no amount of careful scripting fixes,
because cost scales with the number of items the bridge touches.

Measured against the same store, per operation:

| Operation | AppleScript | EventKit |
| --- | --- | --- |
| Fetch all lists | ~0.5-1s | 12ms |
| Fetch one list's reminders | 13-17s at 369 items | 6ms at 10 items |
| Create and return the new id | 1-15s, sometimes never | 69ms |
| Look up a reminder by id | 2-75s, often never | 15ms |
| Write four fields | 1s to never | 57ms |
| Delete | ~1s | 23ms |

The fetch rows are not a like-for-like comparison: the store shrank between measurements.
The lookup and write rows are, and they went from not returning at all to tens of
milliseconds.

The superseded document keeps its Scripting constraints section because it records why
AppleScript behaves this way. Nothing in it applies to the code described here.

## Goals

Manage Apple Reminders over MCP with enough fidelity to track client work: lists, reminders,
due dates, priorities, notes, completion, and recurrence.

## Non-goals

- No subtasks, tags, locations, attachments, or shared-list administration.
- No stored state. Every call reads through to EventKit, which is fast enough that caching
  would only add staleness.
- No transports beyond stdio. The server drives a local user's own store.

## Naming

The module becomes `github.com/eduardvoiculescu/mcp-apple` and the binary `mcp-apple`,
leaving room for Notes and Calendar domains later — none of which would be AppleScript
either. The repository directory keeps its current name; only the module path, binary, and
docs change.

## Layout

```
cmd/mcp-apple/main.go            wire domains onto a server, run stdio transport
internal/eventkit/helper.go      Go side: locate the helper, exchange one JSON request
internal/eventkit/helper/        Swift sources for that helper
    main.swift                   read a request, dispatch, write a response
    Store.swift                  EventKit access: the eight operations
    Model.swift                  Codable request and response types
    Info.plist                   consent string, linked into __TEXT,__info_plist
internal/reminders/reminder.go   Reminder, List, Priority, Recurrence
internal/reminders/service.go    the eight operations, over the helper
internal/reminders/tools.go      Register(s, svc): tool definitions
Makefile                         builds the Swift helper and the Go binary together
```

A further domain is a new `internal/<domain>/` package plus one line in main.
`internal/eventkit` is the only shared piece.

## The helper and why it is a separate process

Go cannot call EventKit without cgo and a hand-written Objective-C bridge. A small Swift
binary is less code and far less to get wrong, and it isolates the framework dependency.

The Go server sends one JSON request on the helper's stdin and reads one JSON response from
its stdout, one process per call. Spawn costs roughly 40ms, which does not matter against
operations that used to take seconds, and it avoids managing a long-lived process's
lifecycle and error recovery. If profiling ever shows the spawn dominating, the same
protocol works over a persistent process without changing anything above the seam.

Request and response are single JSON objects:

```json
{"op": "create_reminder", "args": {"name": "Call the doctor", "list_name": "Work"}}
{"ok": true, "data": {"id": "…", "name": "Call the doctor", …}}
{"ok": false, "error": {"kind": "list_not_found", "message": "no list named \"Work\""}}
```

`kind` is a stable machine-readable slug so the Go side can react to specific failures
(`permission_denied`, `list_not_found`, `reminder_not_found`, `invalid_request`) without
matching on prose.

The argv-passing discipline the AppleScript version needed is gone: JSON carries arbitrary
text, and there is no script source for a value to escape into. Absent versus cleared is
just as direct — an omitted key leaves a field alone, an explicit `null` or empty value
clears it.

## Consent

EventKit requires the calling process to declare `NSRemindersFullAccessUsageDescription`.
A CLI has no bundle, so it is linked into the binary's `__TEXT,__info_plist` section; a
spike confirmed macOS accepts this and grants access.

Consent is remembered per binary path and signature, so the helper must be installed at a
stable location. It is therefore never extracted from an embedded copy at runtime, which
would present a new identity — and a new prompt — on every call. `make install` places the
helper next to the server binary.

The server locates the helper by `MCP_APPLE_HELPER` if set, otherwise beside its own
executable, otherwise on `PATH`. A missing helper is reported as a setup error naming the
paths that were tried, not as a failed reminder operation.

## Tools

Unchanged in name and shape from the AppleScript version, so no client reconfiguration is
needed beyond the new binary:

| Tool | Input | Output |
| --- | --- | --- |
| `create_reminder` | `name`\*, `list_name`, `notes`, `due_date`, `priority`, `recurrence` | created reminder |
| `update_reminder` | `id`\*, `name`, `notes`, `due_date`, `priority`, `completed`, `recurrence` | updated reminder |
| `delete_reminder` | `id`\* | `id`, `deleted` |
| `list_reminders` | `list_name`, `include_completed`, `limit` | reminders |
| `create_list` | `name`\* | created list |
| `update_list` | `id`\*, `name`\* | updated list |
| `delete_list` | `id`\* | `id`, `deleted` |
| `list_lists` | — | lists |

\* required.

Two changes fall out of the substrate:

`list_name` is no longer required on mutation. EventKit looks a reminder up by identifier in
15ms through `calendarItem(withIdentifier:)`, so the composite addressing the AppleScript
version needed is dead weight. `id` alone is enough.

`limit` keeps its 100 default and 500 cap, applied in the helper after the fetch. It exists
now to bound how much output a model has to read, not to keep the store from timing out.

A reminder gains `recurrence`, and is otherwise unchanged:
`{id, name, notes, list_name, due_date, priority, completed, recurrence}`.

## Recurrence

```json
"recurrence": {
  "frequency": "weekly",
  "interval": 2,
  "days_of_week": ["monday"],
  "end": {"after_occurrences": 10}
}
```

- `frequency` is `daily`, `weekly`, `monthly` or `yearly`. Required within the object.
- `interval` defaults to 1, must be positive.
- `days_of_week` applies to weekly recurrence, named in full and lowercase.
- `end` is `{"after_occurrences": n}` or `{"until": "2026-12-31"}`, or omitted for a rule
  that never ends. Both forms together is an error, since EventKit accepts only one.

The Go side validates the object and rejects a bad rule before the helper is spawned, so the
model gets a precise message rather than an EventKit exception. Reading back maps
`EKRecurrenceRule` into the same shape; a rule using features this schema cannot express is
returned with `"unsupported": "<the RRULE>"` rather than being silently dropped.

On `update_reminder`, omitting `recurrence` leaves any existing rule alone and passing `null`
removes it.

## Errors

The helper returns a typed failure; the Go side turns it into a tool error so the model can
act on it, not a protocol error. Denied Reminders access is rewritten into the fix: System
Settings › Privacy & Security › Reminders, enabling the client application. The prompt and
the setting name the app that launched the server — Claude Desktop, or the terminal running
Claude Code — not the helper binary.

Under the stdio transport stdout is the JSON-RPC stream, so all logging goes to stderr. The
helper's stderr is captured by the Go side and folded into the error rather than inherited,
which would corrupt the stream.

A per-call timeout still applies, defaulting to 30s and overridable with
`MCP_APPLE_TIMEOUT`. EventKit operations take milliseconds, so the timeout now guards
against a wedged helper rather than routine slowness.

## Testing

Unit tests replace the helper with a fake that asserts the JSON request and returns canned
responses. They cover recurrence validation and mapping, absent-versus-cleared handling,
priority mapping, limit clamping, and error translation. They need no macOS permissions and
no Swift toolchain.

Integration tests behind `-tags integration` build the real helper and drive the real store
inside a scratch list named `MCP Test <pid> <test>`, deleted afterwards. They cover the CRUD
lifecycle, recurrence written and read back, unicode and multi-line text, end-of-month due
dates, and lookup by identifier. They never touch an existing list.

## Migration

`internal/osascript`, `internal/reminders/scripts/`, and the argv, sentinel and separator
machinery are deleted rather than kept behind a flag. Two substrates would double the
testing surface to preserve a path that measurably cannot do the job.

## Code style

Comments annotate; they do not narrate. Prefer code that does not need one. Where EventKit
behaves surprisingly, the comment records the measurement.
