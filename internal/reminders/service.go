package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// The helper operations this package invokes.
const (
	opCreateReminder = "create_reminder"
	opUpdateReminder = "update_reminder"
	opDeleteReminder = "delete_reminder"
	opListReminders  = "list_reminders"
	opCreateList     = "create_list"
	opUpdateList     = "update_list"
	opDeleteList     = "delete_list"
	opListLists      = "list_lists"
)

// A Caller runs one helper operation, decoding its response into out when out is
// not nil.
type Caller interface {
	Call(ctx context.Context, op string, args any, out any) error
}

// Service manages reminders and lists.
type Service struct {
	caller Caller
	loc    *time.Location
}

// NewService returns a Service that resolves due dates against loc.
func NewService(caller Caller, loc *time.Location) *Service {
	return &Service{caller: caller, loc: loc}
}

// CreateReminderInput describes a reminder to add.
type CreateReminderInput struct {
	Name       string      `json:"name" jsonschema:"the reminder's title"`
	ListName   string      `json:"list_name,omitempty" jsonschema:"the list to add it to; omit for the default list"`
	Notes      string      `json:"notes,omitempty" jsonschema:"free-form note attached to the reminder"`
	DueDate    string      `json:"due_date,omitempty" jsonschema:"when it is due, RFC 3339 (2026-08-15T09:30:00) or a bare date (2026-08-15) for midnight; no offset means local time"`
	Priority   string      `json:"priority,omitempty" jsonschema:"one of none, low, medium, high"`
	Recurrence *Recurrence `json:"recurrence,omitempty" jsonschema:"how the reminder repeats; omit for a one-off"`
}

// UpdateReminderInput describes changes to one reminder. An omitted field is
// left alone, so an empty Notes clears the note while a nil Notes does not.
type UpdateReminderInput struct {
	ID              string      `json:"id" jsonschema:"the reminder's id, as returned by list_reminders or create_reminder"`
	Name            *string     `json:"name,omitempty" jsonschema:"new title"`
	Notes           *string     `json:"notes,omitempty" jsonschema:"new note; pass an empty string to clear it"`
	DueDate         *string     `json:"due_date,omitempty" jsonschema:"new due date, RFC 3339 or a bare date"`
	Priority        *string     `json:"priority,omitempty" jsonschema:"one of none, low, medium, high"`
	Completed       *bool       `json:"completed,omitempty" jsonschema:"whether the reminder is done"`
	Recurrence      *Recurrence `json:"recurrence,omitempty" jsonschema:"replace how the reminder repeats"`
	ClearRecurrence bool        `json:"clear_recurrence,omitempty" jsonschema:"stop the reminder repeating; cannot be combined with recurrence"`
}

type createReminderArgs struct {
	Name       string      `json:"name"`
	ListName   string      `json:"list_name,omitempty"`
	Notes      string      `json:"notes,omitempty"`
	DueDate    string      `json:"due_date,omitempty"`
	Priority   int         `json:"priority"`
	Recurrence *Recurrence `json:"recurrence,omitempty"`
}

type updateReminderArgs struct {
	ID        string  `json:"id"`
	Name      *string `json:"name,omitempty"`
	Notes     *string `json:"notes,omitempty"`
	DueDate   *string `json:"due_date,omitempty"`
	Priority  *int    `json:"priority,omitempty"`
	Completed *bool   `json:"completed,omitempty"`

	// Raw so that an absent rule and an explicit null stay distinguishable: the
	// helper leaves a rule alone when the key is missing and removes it on null.
	Recurrence json.RawMessage `json:"recurrence,omitempty"`
}

type idArgs struct {
	ID string `json:"id"`
}

// reminderWire is the helper's representation of a reminder.
type reminderWire struct {
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	Notes      string      `json:"notes"`
	ListName   string      `json:"list_name"`
	DueDate    string      `json:"due_date"`
	Priority   int         `json:"priority"`
	Completed  bool        `json:"completed"`
	Recurrence *Recurrence `json:"recurrence,omitempty"`
}

func (w reminderWire) reminder() Reminder {
	return Reminder{
		ID:         w.ID,
		Name:       w.Name,
		Notes:      w.Notes,
		ListName:   w.ListName,
		DueDate:    w.DueDate,
		Priority:   priorityFromEventKitValue(w.Priority),
		Completed:  w.Completed,
		Recurrence: w.Recurrence,
	}
}

// CreateReminder adds a reminder and returns it as EventKit stored it.
func (s *Service) CreateReminder(ctx context.Context, in CreateReminderInput) (Reminder, error) {
	if strings.TrimSpace(in.Name) == "" {
		return Reminder{}, errors.New("reminder name is required")
	}

	priority, err := ParsePriority(in.Priority)
	if err != nil {
		return Reminder{}, err
	}

	args := createReminderArgs{
		Name:     in.Name,
		ListName: in.ListName,
		Notes:    in.Notes,
		Priority: priority.eventKitValue(),
	}

	if in.DueDate != "" {
		due, err := normalizeDueDate(in.DueDate, s.loc)
		if err != nil {
			return Reminder{}, err
		}
		args.DueDate = due
	}

	if in.Recurrence != nil {
		rule, err := in.Recurrence.normalized()
		if err != nil {
			return Reminder{}, err
		}
		args.Recurrence = &rule
	}

	var out reminderWire
	if err := s.caller.Call(ctx, opCreateReminder, args, &out); err != nil {
		return Reminder{}, err
	}

	return out.reminder(), nil
}

// UpdateReminder writes the supplied fields and returns the stored reminder.
func (s *Service) UpdateReminder(ctx context.Context, in UpdateReminderInput) (Reminder, error) {
	if strings.TrimSpace(in.ID) == "" {
		return Reminder{}, errors.New("reminder id is required")
	}
	if in.Recurrence != nil && in.ClearRecurrence {
		return Reminder{}, errors.New("pass either recurrence or clear_recurrence, not both")
	}

	args := updateReminderArgs{
		ID:        in.ID,
		Name:      in.Name,
		Notes:     in.Notes,
		Completed: in.Completed,
	}

	if in.Priority != nil {
		priority, err := ParsePriority(*in.Priority)
		if err != nil {
			return Reminder{}, err
		}
		args.Priority = ptr(priority.eventKitValue())
	}

	if in.DueDate != nil {
		due, err := normalizeDueDate(*in.DueDate, s.loc)
		if err != nil {
			return Reminder{}, err
		}
		args.DueDate = &due
	}

	switch {
	case in.ClearRecurrence:
		args.Recurrence = json.RawMessage("null")
	case in.Recurrence != nil:
		rule, err := in.Recurrence.normalized()
		if err != nil {
			return Reminder{}, err
		}
		encoded, err := json.Marshal(rule)
		if err != nil {
			return Reminder{}, err
		}
		args.Recurrence = encoded
	}

	var out reminderWire
	if err := s.caller.Call(ctx, opUpdateReminder, args, &out); err != nil {
		return Reminder{}, err
	}

	return out.reminder(), nil
}

// DeleteReminder removes one reminder.
func (s *Service) DeleteReminder(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("reminder id is required")
	}

	return s.caller.Call(ctx, opDeleteReminder, idArgs{ID: id}, nil)
}

func ptr[T any](v T) *T {
	return &v
}
