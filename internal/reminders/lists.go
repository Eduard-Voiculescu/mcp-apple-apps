package reminders

import (
	"context"
	"errors"
	"strings"
)

// Bounds on how many reminders one read returns. EventKit is fast enough that
// this exists to keep a model from having to read thousands of records, not to
// keep the store from timing out.
const (
	defaultReminderLimit = 100
	maxReminderLimit     = 500
)

// ListRemindersInput selects which reminders to return.
type ListRemindersInput struct {
	ListName         string `json:"list_name,omitempty" jsonschema:"the list to read; omit to read every list"`
	IncludeCompleted bool   `json:"include_completed,omitempty" jsonschema:"include reminders already done"`
	Limit            int    `json:"limit,omitempty" jsonschema:"how many reminders to return at most; defaults to 100, capped at 500"`
}

type listRemindersArgs struct {
	ListName         string `json:"list_name,omitempty"`
	IncludeCompleted bool   `json:"include_completed"`
	Limit            int    `json:"limit"`
}

type createListArgs struct {
	Name string `json:"name"`
}

type updateListArgs struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ListReminders returns the reminders matching in.
func (s *Service) ListReminders(ctx context.Context, in ListRemindersInput) ([]Reminder, error) {
	args := listRemindersArgs{
		ListName:         in.ListName,
		IncludeCompleted: in.IncludeCompleted,
		Limit:            clampLimit(in.Limit),
	}

	var out []reminderWire
	if err := s.caller.Call(ctx, opListReminders, args, &out); err != nil {
		return nil, err
	}

	reminders := make([]Reminder, 0, len(out))
	for _, wire := range out {
		reminders = append(reminders, wire.reminder())
	}

	return reminders, nil
}

// Lists returns every reminders list.
func (s *Service) Lists(ctx context.Context) ([]List, error) {
	var out []List
	if err := s.caller.Call(ctx, opListLists, nil, &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []List{}
	}

	return out, nil
}

// CreateList adds an empty list.
func (s *Service) CreateList(ctx context.Context, name string) (List, error) {
	if strings.TrimSpace(name) == "" {
		return List{}, errors.New("list name is required")
	}

	var out List
	if err := s.caller.Call(ctx, opCreateList, createListArgs{Name: name}, &out); err != nil {
		return List{}, err
	}

	return out, nil
}

// UpdateList renames a list.
func (s *Service) UpdateList(ctx context.Context, id, name string) (List, error) {
	if strings.TrimSpace(id) == "" {
		return List{}, errors.New("list id is required")
	}
	if strings.TrimSpace(name) == "" {
		return List{}, errors.New("list name is required")
	}

	var out List
	if err := s.caller.Call(ctx, opUpdateList, updateListArgs{ID: id, Name: name}, &out); err != nil {
		return List{}, err
	}

	return out, nil
}

// DeleteList removes a list and everything in it.
func (s *Service) DeleteList(ctx context.Context, id string) error {
	if strings.TrimSpace(id) == "" {
		return errors.New("list id is required")
	}

	return s.caller.Call(ctx, opDeleteList, idArgs{ID: id}, nil)
}

func clampLimit(limit int) int {
	switch {
	case limit <= 0:
		return defaultReminderLimit
	case limit > maxReminderLimit:
		return maxReminderLimit
	default:
		return limit
	}
}
