package main

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
	"github.com/miloradowicz/online-tv-menu/server/internal/db/queries"
	"github.com/miloradowicz/online-tv-menu/server/internal/history"
	"github.com/miloradowicz/online-tv-menu/server/internal/names"
)

// change is an operation's transaction: its queries, and the time and user of the history entries it
// writes (SPEC §8.3). Its rows are locked parent before children (SPEC §14.3).
type change struct {
	ctx  context.Context
	q    *queries.Queries
	at   time.Time
	user *history.User
}

// log writes an entry of the change, answering its id for the entries it causes.
func (c change) log(e history.Entry) (uuid.UUID, error) {
	return history.Write(c.ctx, c.q, c.at, c.user, e)
}

// inChange runs f as one transaction by the request's user: f's error, a refusal too, undoes it all.
func (h *adminHandlers) inChange(ctx context.Context, f func(c change) error) error {
	s, _ := sessionFrom(ctx) // every changing operation has a role, so a session
	user := &history.User{ID: s.UserID, Name: s.UserName}
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		return f(change{ctx: ctx, q: queries.New(tx), at: h.now(), user: user})
	})
}

// checkRevision refuses a revision that isn't positive as malformed: the definition requires one, and
// the decoder makes a missing one 0.
func checkRevision(revision int) error {
	if revision < 1 {
		return errMalformed
	}
	return nil
}

// fields collects the invalid fields of a request, for one 422 validation answer with all of them.
type fields []adminapi.FieldError

// add records a field's problems from the name rules (SPEC §5.1).
func (f *fields) add(field string, problems []names.Problem) {
	for _, p := range problems {
		e := adminapi.FieldError{Field: field, Code: adminapi.FieldErrorCode(p.Code)}
		switch p.Code {
		case names.TooLong:
			e.Params = map[string]any{"max": p.Max}
		case names.InvalidCharacter:
			e.Params = map[string]any{"character": p.CharParam()}
		}
		*f = append(*f, e)
	}
}

// err is the 422 validation refusal, or nil when every field is valid.
func (f fields) err() error {
	if len(f) == 0 {
		return nil
	}
	r := refuse(http.StatusUnprocessableEntity, adminapi.ErrorCodeValidation, nil)
	r.body.Fields = f
	return r
}

// optional is s as an optional value: nil for "", which is none.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
