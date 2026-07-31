package reminders

import (
	"context"
	"slices"
	"testing"
)

const twoRemindersJSON = `[
	{"id":"A","name":"one","notes":"","list_name":"Work","due_date":"","priority":0,"completed":false},
	{"id":"B","name":"two","notes":"note","list_name":"Work","due_date":"2026-01-15T09:30:00-05:00",
	 "priority":5,"completed":true,"recurrence":{"frequency":"daily","interval":1}}
]`

func TestListRemindersDecodesEveryRecord(t *testing.T) {
	svc, caller := newTestService(twoRemindersJSON)

	got, err := svc.ListReminders(context.Background(), ListRemindersInput{ListName: "Work"})
	if err != nil {
		t.Fatalf("ListReminders returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opListReminders {
		t.Errorf("op = %q, want %q", call.op, opListReminders)
	}
	if len(got) != 2 {
		t.Fatalf("reminders = %+v, want 2", got)
	}

	if got[0].ID != "A" || got[0].Priority != PriorityNone || got[0].Recurrence != nil {
		t.Errorf("first reminder = %+v, want the plain one", got[0])
	}
	if got[1].Priority != PriorityMedium || !got[1].Completed {
		t.Errorf("second reminder = %+v, want medium and completed", got[1])
	}
	if got[1].Recurrence == nil || got[1].Recurrence.Frequency != FrequencyDaily {
		t.Errorf("second reminder recurrence = %+v, want a daily rule", got[1].Recurrence)
	}
}

func TestListRemindersPassesFilterAndLimit(t *testing.T) {
	tests := []struct {
		name             string
		input            ListRemindersInput
		wantLimit        float64
		wantCompleted    bool
		wantListNameSent bool
	}{
		{"defaults", ListRemindersInput{}, 100, false, false},
		{"completed included", ListRemindersInput{IncludeCompleted: true}, 100, true, false},
		{"explicit limit", ListRemindersInput{Limit: 7}, 7, false, false},
		{"negative limit falls back", ListRemindersInput{Limit: -3}, 100, false, false},
		{"oversized limit is capped", ListRemindersInput{Limit: 5000}, 500, false, false},
		{"named list", ListRemindersInput{ListName: "Work"}, 100, false, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, caller := newTestService("[]")
			if _, err := svc.ListReminders(context.Background(), tt.input); err != nil {
				t.Fatalf("ListReminders returned error: %v", err)
			}

			args := caller.onlyCall(t).args
			if args["limit"] != tt.wantLimit {
				t.Errorf("args[limit] = %#v, want %v", args["limit"], tt.wantLimit)
			}
			if args["include_completed"] != tt.wantCompleted {
				t.Errorf("args[include_completed] = %#v, want %v", args["include_completed"], tt.wantCompleted)
			}
			if _, present := args["list_name"]; present != tt.wantListNameSent {
				t.Errorf("args carried list_name = %v, want %v", present, tt.wantListNameSent)
			}
		})
	}
}

func TestListRemindersOnEmptyOutput(t *testing.T) {
	svc, _ := newTestService("[]")

	got, err := svc.ListReminders(context.Background(), ListRemindersInput{})
	if err != nil {
		t.Fatalf("ListReminders returned error: %v", err)
	}
	if len(got) != 0 {
		t.Errorf("reminders = %+v, want none", got)
	}
}

func TestLists(t *testing.T) {
	svc, caller := newTestService(`[{"id":"UUID-1","name":"Work"},{"id":"UUID-2","name":"Personal"}]`)

	got, err := svc.Lists(context.Background())
	if err != nil {
		t.Fatalf("Lists returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opListLists {
		t.Errorf("op = %q, want %q", call.op, opListLists)
	}
	if len(call.args) != 0 {
		t.Errorf("args = %#v, want none", call.args)
	}

	want := []List{{ID: "UUID-1", Name: "Work"}, {ID: "UUID-2", Name: "Personal"}}
	if !slices.Equal(got, want) {
		t.Errorf("lists = %+v, want %+v", got, want)
	}
}

func TestListsOnEmptyStoreReturnsNoLists(t *testing.T) {
	svc, _ := newTestService("[]")

	got, err := svc.Lists(context.Background())
	if err != nil {
		t.Fatalf("Lists returned error: %v", err)
	}
	if got == nil {
		t.Error("Lists returned nil, want an empty slice so it marshals as [] rather than null")
	}
}

func TestCreateList(t *testing.T) {
	svc, caller := newTestService(`{"id":"UUID-9","name":"Groceries"}`)

	got, err := svc.CreateList(context.Background(), "Groceries")
	if err != nil {
		t.Fatalf("CreateList returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opCreateList {
		t.Errorf("op = %q, want %q", call.op, opCreateList)
	}
	if call.args["name"] != "Groceries" {
		t.Errorf("args[name] = %#v, want Groceries", call.args["name"])
	}
	if want := (List{ID: "UUID-9", Name: "Groceries"}); got != want {
		t.Errorf("list = %+v, want %+v", got, want)
	}
}

func TestUpdateList(t *testing.T) {
	svc, caller := newTestService(`{"id":"UUID-9","name":"Renamed"}`)

	got, err := svc.UpdateList(context.Background(), "UUID-9", "Renamed")
	if err != nil {
		t.Fatalf("UpdateList returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opUpdateList {
		t.Errorf("op = %q, want %q", call.op, opUpdateList)
	}
	if call.args["id"] != "UUID-9" || call.args["name"] != "Renamed" {
		t.Errorf("args = %#v, want the id and new name", call.args)
	}
	if want := (List{ID: "UUID-9", Name: "Renamed"}); got != want {
		t.Errorf("list = %+v, want %+v", got, want)
	}
}

func TestDeleteList(t *testing.T) {
	svc, caller := newTestService("")

	if err := svc.DeleteList(context.Background(), "UUID-9"); err != nil {
		t.Fatalf("DeleteList returned error: %v", err)
	}

	call := caller.onlyCall(t)
	if call.op != opDeleteList {
		t.Errorf("op = %q, want %q", call.op, opDeleteList)
	}
	if call.args["id"] != "UUID-9" {
		t.Errorf("args[id] = %#v, want UUID-9", call.args["id"])
	}
}

func TestListOperationsValidateInput(t *testing.T) {
	tests := []struct {
		name string
		call func(*Service) error
	}{
		{"create without name", func(s *Service) error {
			_, err := s.CreateList(context.Background(), "  ")
			return err
		}},
		{"update without id", func(s *Service) error {
			_, err := s.UpdateList(context.Background(), "", "Renamed")
			return err
		}},
		{"update without name", func(s *Service) error {
			_, err := s.UpdateList(context.Background(), "UUID-9", "")
			return err
		}},
		{"delete without id", func(s *Service) error {
			return s.DeleteList(context.Background(), "")
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			svc, caller := newTestService("")
			if err := tt.call(svc); err == nil {
				t.Fatal("expected an error")
			}
			if len(caller.calls) != 0 {
				t.Errorf("caller was used %d times, want 0", len(caller.calls))
			}
		})
	}
}
