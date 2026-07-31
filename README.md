# mcp-apple

An MCP server for Apple Reminders on macOS, recurring reminders included. Lets an MCP client
read and manage your lists and reminders.

## Install

```sh
make install    # builds and installs mcp-apple and mcp-apple-helper to ~/bin
```

Register it, for Claude Code:

```sh
claude mcp add -s user apple ~/bin/mcp-apple
```

Or Claude Desktop, in `~/Library/Application Support/Claude/claude_desktop_config.json`:

```json
{ "mcpServers": { "apple": { "command": "/Users/you/bin/mcp-apple" } } }
```

macOS asks for Reminders access on the first call, naming the app that launched the server.
Denied by accident: System Settings › Privacy & Security › Reminders.

## Tools

| Tool | Arguments |
| --- | --- |
| `create_reminder` | `name`\*, `list_name`, `notes`, `due_date`, `priority`, `recurrence` |
| `update_reminder` | `id`\*, `name`, `notes`, `due_date`, `priority`, `completed`, `recurrence`, `clear_recurrence` |
| `delete_reminder` | `id`\* |
| `list_reminders` | `list_name`, `include_completed`, `limit` |
| `create_list` / `update_list` / `delete_list` | `name`\* / `id`\* `name`\* / `id`\* |
| `list_lists` | — |

\* required. Mutations take an `id` alone — read a list first, or reuse what `create_reminder`
returned.

`due_date` is RFC 3339 or a bare date, local time when it carries no offset. `priority` is
`none`, `low`, `medium` or `high`. On update, an omitted field is left alone and an explicit
empty one is written, so `notes: ""` clears the note.

```json
"recurrence": {"frequency": "weekly", "interval": 2, "days_of_week": ["monday"],
               "end": {"after_occurrences": 10}}
```

`frequency` is `daily`, `weekly`, `monthly` or `yearly`; `end` takes `after_occurrences` or
`until`, or is omitted to repeat forever. `clear_recurrence: true` stops a reminder repeating.

## How it works

```
cmd/mcp-apple/              the server: stdio transport, domain wiring
internal/reminders/         the domain: operations, types, tool registration
internal/eventkit/          the helper seam
internal/eventkit/helper/   Swift sources for that helper
```

Reminders is reached through EventKit, the framework Reminders.app itself uses. Go cannot
call EventKit without an Objective-C bridge, so a small Swift helper owns it and the two
exchange one JSON request per call, one process per call.

An earlier version drove Reminders.app with AppleScript. It was replaced because AppleScript
exposes no recurrence property at all, and was between 100x and unboundedly slower — a
lookup by id never returned, against 15ms here. `docs/superpowers/specs/` has the numbers.

Unit tests fake the helper seam, so they need no permissions and no Swift toolchain.
Integration tests use a scratch list they delete afterwards, and never touch an existing one.

```sh
make test                # unit
make test-integration    # drives the real store
```

| Variable | Default | Meaning |
| --- | --- | --- |
| `MCP_APPLE_HELPER` | — | Path to the helper; otherwise beside the server, then `PATH`. |
| `MCP_APPLE_TIMEOUT` | `30s` | How long one helper call may run before it is killed. |

A new Apple domain is a new `internal/<domain>/` package exposing `Register`, plus one line
in `main`.
