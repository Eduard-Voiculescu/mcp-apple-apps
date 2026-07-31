package reminders

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// DeleteReminderInput identifies one reminder to remove.
type DeleteReminderInput struct {
	ID string `json:"id" jsonschema:"the reminder's id, as returned by list_reminders or create_reminder"`
}

// CreateListInput names a list to add.
type CreateListInput struct {
	Name string `json:"name" jsonschema:"the new list's name"`
}

// UpdateListInput renames a list.
type UpdateListInput struct {
	ID   string `json:"id" jsonschema:"the list's id, as returned by list_lists"`
	Name string `json:"name" jsonschema:"the list's new name"`
}

// DeleteListInput identifies a list to remove.
type DeleteListInput struct {
	ID string `json:"id" jsonschema:"the list's id, as returned by list_lists"`
}

// ListListsInput takes no arguments.
type ListListsInput struct{}

// DeletionResult reports what a delete removed.
type DeletionResult struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

// RemindersResult wraps the reminders a read returned.
type RemindersResult struct {
	Reminders []Reminder `json:"reminders"`
}

// ListsResult wraps the lists a read returned.
type ListsResult struct {
	Lists []List `json:"lists"`
}

// Register adds this domain's tools to s. Every domain registers itself the same
// way, so wiring a new one touches only main.
func Register(s *mcp.Server, svc *Service) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_reminder",
		Description: "Add a reminder to Apple Reminders, optionally repeating. Returns the reminder as stored, including the id needed to update or delete it later.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CreateReminderInput) (*mcp.CallToolResult, Reminder, error) {
		reminder, err := svc.CreateReminder(ctx, in)
		return nil, reminder, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_reminder",
		Description: "Change fields on an existing reminder. Omitted fields are left alone; an empty notes string clears the note, and clear_recurrence stops it repeating. Returns the reminder as stored.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateReminderInput) (*mcp.CallToolResult, Reminder, error) {
		reminder, err := svc.UpdateReminder(ctx, in)
		return nil, reminder, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_reminder",
		Description: "Delete one reminder by id. This cannot be undone.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in DeleteReminderInput) (*mcp.CallToolResult, DeletionResult, error) {
		if err := svc.DeleteReminder(ctx, in.ID); err != nil {
			return nil, DeletionResult{}, err
		}
		return nil, DeletionResult{ID: in.ID, Deleted: true}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_reminders",
		Description: "Read reminders, with their ids and any recurrence, from one list or from every list. Completed reminders are excluded unless asked for.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ListRemindersInput) (*mcp.CallToolResult, RemindersResult, error) {
		reminders, err := svc.ListReminders(ctx, in)
		if err != nil {
			return nil, RemindersResult{}, err
		}
		return nil, RemindersResult{Reminders: reminders}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_list",
		Description: "Create an empty reminders list.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false)},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CreateListInput) (*mcp.CallToolResult, List, error) {
		list, err := svc.CreateList(ctx, in.Name)
		return nil, list, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_list",
		Description: "Rename a reminders list.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(false), IdempotentHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateListInput) (*mcp.CallToolResult, List, error) {
		list, err := svc.UpdateList(ctx, in.ID, in.Name)
		return nil, list, err
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_list",
		Description: "Delete a reminders list and every reminder in it. This cannot be undone.",
		Annotations: &mcp.ToolAnnotations{DestructiveHint: ptr(true), IdempotentHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in DeleteListInput) (*mcp.CallToolResult, DeletionResult, error) {
		if err := svc.DeleteList(ctx, in.ID); err != nil {
			return nil, DeletionResult{}, err
		}
		return nil, DeletionResult{ID: in.ID, Deleted: true}, nil
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_lists",
		Description: "Read every reminders list with its id and name.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ ListListsInput) (*mcp.CallToolResult, ListsResult, error) {
		lists, err := svc.Lists(ctx)
		if err != nil {
			return nil, ListsResult{}, err
		}
		return nil, ListsResult{Lists: lists}, nil
	})
}
