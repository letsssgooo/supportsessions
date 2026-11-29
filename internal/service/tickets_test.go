package service

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestValidateTicketInput(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	valid := CreateTicketInput{
		Subject: "  Печать  ", Description: "Принтер не печатает",
		ProposedStart: "2026-11-29T15:00:00+03:00", ProposedEnd: "2026-11-29T15:15:00+03:00",
	}
	ticket, err := validateTicketInput(valid, now)
	if err != nil {
		t.Fatalf("valid input: %v", err)
	}
	if ticket.Subject != "Печать" || ticket.ProposedStart != now || ticket.ProposedEnd.Sub(ticket.ProposedStart) != 15*time.Minute {
		t.Fatalf("incorrectly normalized ticket: %#v", ticket)
	}
	_, err = validateTicketInput(CreateTicketInput{}, now)
	var fields FieldErrors
	if !errors.As(err, &fields) || len(fields) != 4 {
		t.Fatalf("empty input must reject all four fields, got %#v", err)
	}

	for _, test := range []struct {
		name  string
		edit  func(*CreateTicketInput)
		field string
	}{
		{"short subject", func(in *CreateTicketInput) { in.Subject = "  Тест " }, "subject"},
		{"long subject", func(in *CreateTicketInput) { in.Subject = strings.Repeat("я", 121) }, "subject"},
		{"short description", func(in *CreateTicketInput) { in.Description = strings.Repeat("я", 9) }, "description"},
		{"long description", func(in *CreateTicketInput) { in.Description = strings.Repeat("я", 1001) }, "description"},
		{"date missing offset", func(in *CreateTicketInput) { in.ProposedStart = "2026-11-29T15:00:00" }, "proposedStart"},
		{"single-digit hour", func(in *CreateTicketInput) { in.ProposedStart = "2026-11-30T9:00:00Z" }, "proposedStart"},
		{"out-of-range offset minute", func(in *CreateTicketInput) { in.ProposedStart = "2026-11-29T16:00:00+02:60" }, "proposedStart"},
		{"out-of-range offset hour", func(in *CreateTicketInput) { in.ProposedEnd = "2026-11-30T15:15:00+24:00" }, "proposedEnd"},
		{"decimal comma in time", func(in *CreateTicketInput) { in.ProposedEnd = "2026-11-29T15:15:00,125+03:00" }, "proposedEnd"},
		{"invalid end", func(in *CreateTicketInput) { in.ProposedEnd = "dinner" }, "proposedEnd"},
		{"past start", func(in *CreateTicketInput) { in.ProposedStart = "2026-11-29T14:59:00+03:00" }, "proposedStart"},
		{"14 minutes", func(in *CreateTicketInput) { in.ProposedEnd = "2026-11-29T15:14:00+03:00" }, "proposedEnd"},
	} {
		t.Run(test.name, func(t *testing.T) {
			in := valid
			test.edit(&in)
			_, err := validateTicketInput(in, now)
			var errorsByField FieldErrors
			if !errors.As(err, &errorsByField) || errorsByField[test.field] == "" {
				t.Fatalf("want error for %s, got %#v", test.field, err)
			}
		})
	}
	for _, limits := range [][2]int{{5, 10}, {120, 1000}} {
		in := valid
		in.Subject = strings.Repeat("я", limits[0])
		in.Description = strings.Repeat("я", limits[1])
		if _, err := validateTicketInput(in, now); err != nil {
			t.Fatalf("limits %v should pass: %#v", limits, err)
		}
	}
}
