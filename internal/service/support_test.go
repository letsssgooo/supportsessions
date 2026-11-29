package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestConfirmSession(t *testing.T) {
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	engineer := User{ID: "eng_1", Role: RoleEngineer}
	cancelled := &SupportSession{CancelledAt: &start, CancelledByEngineerID: &engineer.ID}
	otherConfirmation := &SupportSession{ConfirmedByEngineerID: "eng_2"}
	for _, tc := range []struct {
		name    string
		now     time.Time
		closed  bool
		session *SupportSession
		wantErr error
	}{
		{name: "before the window", now: start.Add(-5 * time.Minute)},
		{name: "at the start", now: start},
		{name: "during the window", now: start.Add(10 * time.Minute)},
		{name: "exactly at the end", now: end, wantErr: ErrSessionExpired},
		{name: "after the end", now: end.Add(time.Minute), wantErr: ErrSessionExpired},
		{name: "closed ticket", now: start, closed: true, wantErr: ErrTicketClosed},
		{name: "new confirmation after cancellation", now: start, session: cancelled},
		{name: "another engineer's confirmation", now: start, session: otherConfirmation, wantErr: ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ticket := Ticket{
				ID: 104, Status: TicketInProgress, AssignedEngineerID: &engineer.ID,
				ProposedStart: start, ProposedEnd: end,
			}
			if tc.closed {
				ticket.Status = TicketClosed
			}
			repo := &lockedSupportFixture{ticket: ticket, session: tc.session}
			support := NewSupport(repo, func() time.Time {
				if !repo.locked {
					t.Fatal("confirmation evaluated time before acquiring its locks")
				}
				return tc.now
			})
			got, err := support.Confirm(t.Context(), engineer, ticket.Number())
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Confirm error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if repo.writes != 0 {
					t.Fatal("rejected confirmation changed the session")
				}
				return
			}
			if got.ID != 901 || got.TicketID != ticket.ID || !got.Start.Equal(start) || !got.End.Equal(end) ||
				!got.ConfirmedAt.Equal(tc.now) || got.ConfirmedByEngineerID != engineer.ID || repo.writes != 1 {
				t.Fatalf("unexpected confirmation: %#v, writes: %d", got, repo.writes)
			}
		})
	}
}

func TestCancelSession(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	engineer := User{ID: "eng_1", Role: RoleEngineer}
	for _, tc := range []struct {
		name        string
		now         time.Time
		status      TicketStatus
		unconfirmed bool
		wantErr     error
	}{
		{name: "before the window", now: start.Add(-time.Minute)},
		{name: "at the start", now: start},
		{name: "in the window", now: start.Add(10 * time.Minute)},
		{name: "exactly at the end", now: end, wantErr: ErrSessionExpired},
		{name: "after the end", now: end.Add(time.Minute), wantErr: ErrSessionExpired},
		{name: "closed ticket", now: start, status: TicketClosed, wantErr: ErrTicketClosed},
		{name: "no matching session", now: start, unconfirmed: true, wantErr: ErrForbidden},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status := TicketInProgress
			if tc.status != "" {
				status = tc.status
			}
			repo := &lockedSupportFixture{ticket: Ticket{ID: 104, Status: status, AssignedEngineerID: &engineer.ID}}
			if !tc.unconfirmed {
				repo.session = &SupportSession{
					ID: 104, TicketID: 104, Start: start, End: end,
					ConfirmedAt: start.Add(-time.Hour), ConfirmedByEngineerID: engineer.ID,
				}
			}
			support := NewSupport(repo, func() time.Time {
				if !repo.locked {
					t.Fatal("cancellation evaluated time before acquiring its locks")
				}
				return tc.now
			})
			got, err := support.Cancel(ctx, engineer, "HD-104", 104)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("Cancel error = %v, want %v", err, tc.wantErr)
			}
			if tc.wantErr != nil {
				if repo.writes != 0 {
					t.Fatal("rejected cancellation changed the session")
				}
				return
			}
			if got.CancelledAt == nil || !got.CancelledAt.Equal(tc.now) ||
				got.CancelledByEngineerID == nil || *got.CancelledByEngineerID != engineer.ID || repo.writes != 1 {
				t.Fatalf("unexpected cancellation result: %#v, writes: %d", got, repo.writes)
			}
		})
	}
}

func TestCompleteSession(t *testing.T) {
	engineer := User{ID: "eng_1", Role: RoleEngineer}
	confirmed := SupportSession{ID: 203, TicketID: 104, ConfirmedByEngineerID: engineer.ID}
	saved := confirmed
	repo := &lockedSupportFixture{
		ticket:  Ticket{ID: 104, Status: TicketInProgress, AssignedEngineerID: &engineer.ID},
		session: &confirmed,
	}
	support := NewSupport(repo, func() time.Time {
		t.Fatal("completion must be independent of the agreed interval")
		return time.Time{}
	})
	if err := support.Complete(t.Context(), engineer, "HD-104", 204); !errors.Is(err, ErrForbidden) || repo.writes != 0 {
		t.Fatalf("complete a different session: error %v, writes %d", err, repo.writes)
	}
	for range 2 {
		if err := support.Complete(t.Context(), engineer, "HD-104", confirmed.ID); err != nil {
			t.Fatalf("complete session: %v", err)
		}
	}
	if repo.ticket.Status != TicketClosed || !assignedTo(repo.ticket, engineer.ID) || repo.writes != 1 || *repo.session != saved {
		t.Fatalf("unexpected completion state: ticket %#v, session %#v, writes %d", repo.ticket, repo.session, repo.writes)
	}
}

func TestSessionResult(t *testing.T) {
	start := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	end := start.Add(30 * time.Minute)
	engineer := "eng_1"
	ticket := Ticket{Status: TicketInProgress, AssignedEngineerID: &engineer}
	newTicket := Ticket{Status: TicketNew}
	closedTicket := Ticket{Status: TicketClosed, AssignedEngineerID: &engineer}
	confirmed := SupportSession{Start: start, End: end, ConfirmedByEngineerID: engineer}
	otherConfirmation := confirmed
	otherConfirmation.ConfirmedByEngineerID = "eng_2"
	cancelled := confirmed
	cancelledAt := start.Add(5 * time.Minute)
	cancelled.CancelledAt = &cancelledAt

	for _, tc := range []struct {
		name           string
		ticket         Ticket
		session        *SupportSession
		now            time.Time
		want           SessionStatus
		wantExpiration time.Duration
	}{
		{"no engineer", newTicket, nil, start, SessionNoEngineer, 0},
		{"unconfirmed", ticket, nil, start, SessionUnconfirmed, 0},
		{"different engineer confirmed", ticket, &otherConfirmation, start, SessionUnconfirmed, 0},
		{"closed", closedTicket, &confirmed, start, SessionClosed, 0},
		{"upcoming", ticket, &confirmed, start.Add(-time.Second), SessionUpcoming, 30*time.Minute + time.Second},
		{"starts now", ticket, &confirmed, start, SessionConfirmed, 30 * time.Minute},
		{"during the window", ticket, &confirmed, start.Add(10 * time.Minute), SessionConfirmed, 20 * time.Minute},
		{"ends now", ticket, &confirmed, end, SessionExpired, 0},
		{"after the end", ticket, &confirmed, end.Add(time.Second), SessionExpired, 0},
		{"cancelled during the window", ticket, &cancelled, start.Add(11 * time.Minute), SessionCancelled, 0},
		{"cancelled after the end", ticket, &cancelled, end.Add(time.Hour), SessionCancelled, 0},
		{"cancelled and closed", closedTicket, &cancelled, end.Add(time.Hour), SessionCancelled, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := sessionResult(tc.ticket, tc.session, tc.now)
			if got.Status != tc.want || got.ExpiresIn != tc.wantExpiration {
				t.Fatalf("sessionResult = %#v, want status %s and time until expiry %v", got, tc.want, tc.wantExpiration)
			}
		})
	}
}

type lockedSupportFixture struct {
	SupportRepository
	ticket  Ticket
	session *SupportSession
	locked  bool
	writes  int
}

func (f *lockedSupportFixture) WithLockedSession(_ context.Context, _, sessionID int64, update func(Ticket, *SupportSession, SessionWriter) (SupportSession, error)) (SupportSession, error) {
	f.locked = true
	defer func() { f.locked = false }()
	if sessionID != 0 && f.session != nil && f.session.ID != sessionID {
		return update(f.ticket, nil, f)
	}
	return update(f.ticket, f.session, f)
}

func (f *lockedSupportFixture) Confirm(session SupportSession) (SupportSession, error) {
	f.writes++
	session.ID = 901
	f.session = &session
	return session, nil
}

func (f *lockedSupportFixture) Cancel(_ int64, at time.Time, engineerID string) (SupportSession, error) {
	f.writes++
	f.session.CancelledAt = &at
	f.session.CancelledByEngineerID = &engineerID
	return *f.session, nil
}

func (f *lockedSupportFixture) Complete(engineerID string) error {
	if !assignedTo(f.ticket, engineerID) {
		return ErrForbidden
	}
	f.writes++
	f.ticket.Status = TicketClosed
	return nil
}
