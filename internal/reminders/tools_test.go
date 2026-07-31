package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func newToolSession(t *testing.T, caller *fakeCaller) *mcp.ClientSession {
	t.Helper()

	server := mcp.NewServer(&mcp.Implementation{Name: "test-server", Version: "test"}, nil)
	Register(server, NewService(caller, montreal))

	serverTransport, clientTransport := mcp.NewInMemoryTransports()
	ctx := context.Background()
	go func() {
		if err := server.Run(ctx, serverTransport); err != nil {
			t.Logf("server stopped: %v", err)
		}
	}()

	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatalf("connecting to server: %v", err)
	}
	t.Cleanup(func() { session.Close() })

	return session
}

func callTool(t *testing.T, session *mcp.ClientSession, name string, args map[string]any) *mcp.CallToolResult {
	t.Helper()

	result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("CallTool(%s) failed at the protocol level: %v", name, err)
	}

	return result
}

func decodeStructured[T any](t *testing.T, result *mcp.CallToolResult) T {
	t.Helper()

	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshalling structured content: %v", err)
	}

	var out T
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshalling structured content %s: %v", raw, err)
	}

	return out
}

func TestRegisterExposesTheDocumentedTools(t *testing.T) {
	session := newToolSession(t, &fakeCaller{})

	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	got := make([]string, 0, len(result.Tools))
	for _, tool := range result.Tools {
		got = append(got, tool.Name)
		if tool.Description == "" {
			t.Errorf("tool %q has no description", tool.Name)
		}
	}
	slices.Sort(got)

	want := []string{
		"create_list", "create_reminder",
		"delete_list", "delete_reminder",
		"list_lists", "list_reminders",
		"update_list", "update_reminder",
	}
	if !slices.Equal(got, want) {
		t.Errorf("tools = %q, want %q", got, want)
	}
}

func TestToolAnnotationsMarkReadsAndDeletes(t *testing.T) {
	session := newToolSession(t, &fakeCaller{})

	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	for _, tool := range result.Tools {
		if tool.Annotations == nil {
			t.Errorf("tool %q has no annotations", tool.Name)
			continue
		}

		wantReadOnly := strings.HasPrefix(tool.Name, "list_")
		if tool.Annotations.ReadOnlyHint != wantReadOnly {
			t.Errorf("tool %q ReadOnlyHint = %v, want %v", tool.Name, tool.Annotations.ReadOnlyHint, wantReadOnly)
		}

		wantDestructive := strings.HasPrefix(tool.Name, "delete_")
		gotDestructive := tool.Annotations.DestructiveHint != nil && *tool.Annotations.DestructiveHint
		if gotDestructive != wantDestructive {
			t.Errorf("tool %q DestructiveHint = %v, want %v", tool.Name, gotDestructive, wantDestructive)
		}
	}
}

// Mutations take an id alone. EventKit resolves identifiers directly, so the
// list_name the AppleScript version demanded is gone from the schema.
func TestMutationSchemasRequireOnlyAnID(t *testing.T) {
	session := newToolSession(t, &fakeCaller{})

	result, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("ListTools failed: %v", err)
	}

	want := map[string][]string{
		"update_reminder": {"id"},
		"delete_reminder": {"id"},
		"delete_list":     {"id"},
		"create_reminder": {"name"},
		"create_list":     {"name"},
		"update_list":     {"id", "name"},
		"list_reminders":  nil,
		"list_lists":      nil,
	}

	for _, tool := range result.Tools {
		schema, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshalling %s schema: %v", tool.Name, err)
		}
		var decoded struct {
			Required []string `json:"required"`
		}
		if err := json.Unmarshal(schema, &decoded); err != nil {
			t.Fatalf("decoding %s schema: %v", tool.Name, err)
		}
		if !slices.Equal(decoded.Required, want[tool.Name]) {
			t.Errorf("%s required = %q, want %q", tool.Name, decoded.Required, want[tool.Name])
		}
	}
}

func TestCreateReminderToolReachesTheService(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "create_reminder", map[string]any{
		"name":      "Call the doctor",
		"list_name": "Work",
		"notes":     "ring twice",
		"due_date":  "2026-08-15T09:30:00",
		"priority":  "high",
	})
	if result.IsError {
		t.Fatalf("create_reminder reported an error: %+v", result.Content)
	}

	args := caller.onlyCall(t).args
	if args["name"] != "Call the doctor" || args["list_name"] != "Work" {
		t.Errorf("args = %#v, want the name and list passed through", args)
	}
	if args["priority"] != float64(1) {
		t.Errorf("args[priority] = %#v, want 1 for high", args["priority"])
	}

	got := decodeStructured[Reminder](t, result)
	if got.ID != "ABC" || got.Priority != PriorityHigh {
		t.Errorf("reminder = %+v, want the created reminder with high priority", got)
	}
}

func TestCreateReminderToolAcceptsRecurrence(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "create_reminder", map[string]any{
		"name": "standup",
		"recurrence": map[string]any{
			"frequency":    "weekly",
			"interval":     2,
			"days_of_week": []any{"monday", "wednesday"},
			"end":          map[string]any{"after_occurrences": 10},
		},
	})
	if result.IsError {
		t.Fatalf("create_reminder reported an error: %+v", result.Content)
	}

	rule, ok := caller.onlyCall(t).args["recurrence"].(map[string]any)
	if !ok {
		t.Fatalf("args[recurrence] = %#v, want an object", caller.calls[0].args["recurrence"])
	}
	if rule["frequency"] != "weekly" || rule["interval"] != float64(2) {
		t.Errorf("recurrence = %#v, want weekly every 2", rule)
	}
	days, _ := rule["days_of_week"].([]any)
	if len(days) != 2 {
		t.Errorf("days_of_week = %#v, want two days", rule["days_of_week"])
	}
}

func TestCreateReminderToolRejectsABadRule(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "create_reminder", map[string]any{
		"name":       "standup",
		"recurrence": map[string]any{"frequency": "fortnightly"},
	})
	if !result.IsError {
		t.Fatal("create_reminder accepted an unknown frequency")
	}
	if len(caller.calls) != 0 {
		t.Errorf("caller was used %d times, want 0", len(caller.calls))
	}
}

func TestUpdateReminderToolClearsRecurrence(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "update_reminder", map[string]any{
		"id":               "ABC",
		"clear_recurrence": true,
	})
	if result.IsError {
		t.Fatalf("update_reminder reported an error: %+v", result.Content)
	}

	args := caller.onlyCall(t).args
	value, present := args["recurrence"]
	if !present || value != nil {
		t.Errorf("args[recurrence] = %#v present=%v, want an explicit null", value, present)
	}
}

func TestUpdateReminderToolRejectsBothRecurrenceForms(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "update_reminder", map[string]any{
		"id":               "ABC",
		"clear_recurrence": true,
		"recurrence":       map[string]any{"frequency": "daily"},
	})
	if !result.IsError {
		t.Fatal("update_reminder accepted both recurrence and clear_recurrence")
	}
	if len(caller.calls) != 0 {
		t.Errorf("caller was used %d times, want 0", len(caller.calls))
	}
}

func TestUpdateReminderToolDistinguishesAbsentFromEmpty(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "update_reminder", map[string]any{
		"id":    "ABC",
		"notes": "",
	})
	if result.IsError {
		t.Fatalf("update_reminder reported an error: %+v", result.Content)
	}

	args := caller.onlyCall(t).args
	if _, present := args["name"]; present {
		t.Error("args carried name, want it omitted so the helper leaves it alone")
	}
	if notes, present := args["notes"]; !present || notes != "" {
		t.Errorf("args[notes] = %#v present=%v, want an explicit empty string", notes, present)
	}
}

func TestUpdateReminderToolRejectsAMissingID(t *testing.T) {
	caller := &fakeCaller{data: oneReminderJSON}
	session := newToolSession(t, caller)

	result := callTool(t, session, "update_reminder", map[string]any{"name": "renamed"})
	if !result.IsError {
		t.Fatal("update_reminder accepted a call with no id")
	}
	if len(caller.calls) != 0 {
		t.Errorf("caller was used %d times, want 0", len(caller.calls))
	}
}

func TestListRemindersToolReturnsRecords(t *testing.T) {
	session := newToolSession(t, &fakeCaller{data: twoRemindersJSON})

	result := callTool(t, session, "list_reminders", map[string]any{"list_name": "Work"})
	if result.IsError {
		t.Fatalf("list_reminders reported an error: %+v", result.Content)
	}

	got := decodeStructured[RemindersResult](t, result)
	if len(got.Reminders) != 2 {
		t.Fatalf("reminders = %+v, want 2", got.Reminders)
	}
	if got.Reminders[1].Name != "two" || !got.Reminders[1].Completed {
		t.Errorf("second reminder = %+v, want the completed one named two", got.Reminders[1])
	}
	if got.Reminders[1].Recurrence == nil || got.Reminders[1].Recurrence.Frequency != "daily" {
		t.Errorf("second reminder recurrence = %+v, want the daily rule", got.Reminders[1].Recurrence)
	}
}

func TestDeleteReminderToolReportsWhatItDeleted(t *testing.T) {
	session := newToolSession(t, &fakeCaller{})

	result := callTool(t, session, "delete_reminder", map[string]any{"id": "ABC"})
	if result.IsError {
		t.Fatalf("delete_reminder reported an error: %+v", result.Content)
	}

	got := decodeStructured[DeletionResult](t, result)
	if got.ID != "ABC" || !got.Deleted {
		t.Errorf("result = %+v, want the deleted id and deleted true", got)
	}
}

func TestListsToolReturnsLists(t *testing.T) {
	session := newToolSession(t, &fakeCaller{data: `[{"id":"UUID-1","name":"Work"}]`})

	result := callTool(t, session, "list_lists", map[string]any{})
	if result.IsError {
		t.Fatalf("list_lists reported an error: %+v", result.Content)
	}

	got := decodeStructured[ListsResult](t, result)
	if len(got.Lists) != 1 || got.Lists[0].Name != "Work" {
		t.Errorf("lists = %+v, want one list named Work", got.Lists)
	}
}

func TestHelperFailureBecomesToolErrorNotProtocolError(t *testing.T) {
	session := newToolSession(t, &fakeCaller{err: errors.New("no reminders list named Nope")})

	result := callTool(t, session, "create_reminder", map[string]any{
		"name":      "x",
		"list_name": "Nope",
	})
	if !result.IsError {
		t.Fatal("a failing helper did not produce a tool error")
	}

	text, _ := json.Marshal(result.Content)
	if !strings.Contains(string(text), "Nope") {
		t.Errorf("tool error content = %s, want it to carry the helper's message", text)
	}
}
