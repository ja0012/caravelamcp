// Package gcal provides Google Calendar tools: list calendars, list
// upcoming events, and create an event. Uses the generated
// google.golang.org/api/calendar/v3 client.
package gcal

import (
	"context"
	"fmt"

	"google.golang.org/api/calendar/v3"
	"google.golang.org/api/option"

	"caravelamcp/internal/auth"
	"caravelamcp/internal/config"
)

func service(ctx context.Context) (*calendar.Service, error) {
	ts, err := auth.TokenSource(ctx)
	if err != nil {
		return nil, err
	}
	return calendar.NewService(ctx, option.WithTokenSource(ts))
}

// ListCalendarsArgs carries only the optional account selector.
type ListCalendarsArgs struct {
	config.AccountArg
}

// ListCalendars lists every calendar this account can access.
func ListCalendars(ctx context.Context, _ ListCalendarsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	resp, err := svc.CalendarList.List().Do()
	if err != nil {
		return nil, fmt.Errorf("gcal list_calendars: %w", err)
	}
	items := resp.Items
	if items == nil {
		items = []*calendar.CalendarListEntry{}
	}
	// Wrapped, not a bare array — see AGENT NOTE in ga4.ListAccountSummaries.
	return map[string]any{"calendars": items}, nil
}

type ListEventsArgs struct {
	config.AccountArg
	CalendarID string `json:"calendar_id,omitempty" jsonschema:"defaults to 'primary'"`
	TimeMin    string `json:"time_min,omitempty" jsonschema:"RFC3339, e.g. 2026-08-01T00:00:00Z"`
	TimeMax    string `json:"time_max,omitempty" jsonschema:"RFC3339, e.g. 2026-08-01T00:00:00Z"`
	MaxResults int64  `json:"max_results,omitempty" jsonschema:"defaults to 20"`
}

// ListEvents lists upcoming events.
func ListEvents(ctx context.Context, args ListEventsArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	calendarID := args.CalendarID
	if calendarID == "" {
		calendarID = "primary"
	}
	maxResults := args.MaxResults
	if maxResults == 0 {
		maxResults = 20
	}
	call := svc.Events.List(calendarID).
		MaxResults(maxResults).
		SingleEvents(true).
		OrderBy("startTime")
	if args.TimeMin != "" {
		call = call.TimeMin(args.TimeMin)
	}
	if args.TimeMax != "" {
		call = call.TimeMax(args.TimeMax)
	}
	resp, err := call.Do()
	if err != nil {
		return nil, fmt.Errorf("gcal list_events: %w", err)
	}
	items := resp.Items
	if items == nil {
		items = []*calendar.Event{}
	}
	// Wrapped, not a bare array — see AGENT NOTE in ga4.ListAccountSummaries.
	return map[string]any{"events": items}, nil
}

type CreateEventArgs struct {
	config.AccountArg
	Summary     string `json:"summary" jsonschema:"the event title"`
	Start       string `json:"start" jsonschema:"RFC3339 datetime, e.g. 2026-08-05T15:00:00-03:00"`
	End         string `json:"end" jsonschema:"RFC3339 datetime, e.g. 2026-08-05T15:00:00-03:00"`
	CalendarID  string `json:"calendar_id,omitempty" jsonschema:"defaults to 'primary'"`
	Description string `json:"description,omitempty" jsonschema:"free-text notes for the event body"`
	Location    string `json:"location,omitempty" jsonschema:"free-text location or address"`
}

// CreateEvent creates an event.
func CreateEvent(ctx context.Context, args CreateEventArgs) (any, error) {
	svc, err := service(ctx)
	if err != nil {
		return nil, err
	}
	calendarID := args.CalendarID
	if calendarID == "" {
		calendarID = "primary"
	}
	event := &calendar.Event{
		Summary:     args.Summary,
		Description: args.Description,
		Location:    args.Location,
		Start:       &calendar.EventDateTime{DateTime: args.Start},
		End:         &calendar.EventDateTime{DateTime: args.End},
	}
	resp, err := svc.Events.Insert(calendarID, event).Do()
	if err != nil {
		return nil, fmt.Errorf("gcal create_event: %w", err)
	}
	return resp, nil
}
