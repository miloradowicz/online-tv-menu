package main

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
	"github.com/miloradowicz/online-tv-menu/server/internal/db/queries"
	"github.com/miloradowicz/online-tv-menu/server/internal/history"
	"github.com/miloradowicz/online-tv-menu/server/internal/names"
)

// The franchise operations (SPEC §6.7, api/admin.yaml). TV events of a rename come with the TVs (M7);
// the menu plan with the update plans (T5.7).

// pageSize is the entity lists' page size (SPEC §12.1).
const pageSize = 50

// The statuses, as the tables store them.
const (
	active   = string(adminapi.StatusActive)
	archived = string(adminapi.StatusArchived)
)

// The database's codes and constraints the operations read (PostgreSQL's SQLSTATE).
const (
	uniqueViolation    = "23505"
	franchiseNameIndex = "franchises_name_key"
)

// ListFranchises answers a page of franchises (SPEC §12.4).
func (h *adminHandlers) ListFranchises(ctx context.Context, req adminapi.ListFranchisesRequestObject) (adminapi.ListFranchisesResponseObject, error) {
	p := req.Params
	page, sort := 1, adminapi.ListFranchisesParamsSortName
	if p.Page != nil {
		page = *p.Page
	}
	if p.Sort != nil {
		sort = *p.Sort
	}
	if page < 1 || !sort.Valid() {
		return nil, errMalformed
	}
	pattern := "%"
	if p.Search != nil {
		pattern = "%" + likeEscape(names.SearchKey(*p.Search)) + "%"
	}
	includeArchived := p.IncludeArchived != nil && *p.IncludeArchived

	q := queries.New(h.pool)
	total, err := q.CountFranchises(ctx, queries.CountFranchisesParams{IncludeArchived: includeArchived, Pattern: pattern})
	if err != nil {
		return nil, err
	}
	answer := adminapi.ListFranchises200JSONResponse{Items: []adminapi.Franchise{}, Page: page, Total: int(total)}
	skip := (int64(page) - 1) * pageSize
	if skip >= total || skip > math.MaxInt32 {
		return answer, nil // past the end: an empty page
	}
	rows, err := q.ListFranchises(ctx, queries.ListFranchisesParams{
		IncludeArchived: includeArchived, Pattern: pattern, Descending: sort == adminapi.ListFranchisesParamsSortMinusName,
		Skip: int32(skip), PageSize: pageSize,
	})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		answer.Items = append(answer.Items, franchiseOf(r.Franchise, queries.StoreCountsRow{Active: r.ActiveStores, Archived: r.ArchivedStores}))
	}
	return answer, nil
}

// likeEscape escapes LIKE's wildcards and its escape character, so s is matched as typed.
func likeEscape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// GetFranchise answers one franchise, active or archived.
func (h *adminHandlers) GetFranchise(ctx context.Context, req adminapi.GetFranchiseRequestObject) (adminapi.GetFranchiseResponseObject, error) {
	q := queries.New(h.pool)
	f, err := q.GetFranchise(ctx, req.ID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	} else if err != nil {
		return nil, err
	}
	counts, err := q.StoreCounts(ctx, f.ID)
	if err != nil {
		return nil, err
	}
	return adminapi.GetFranchise200JSONResponse(franchiseOf(f, counts)), nil
}

// CreateFranchise creates an active franchise: `created`.
func (h *adminHandlers) CreateFranchise(ctx context.Context, req adminapi.CreateFranchiseRequestObject) (adminapi.CreateFranchiseResponseObject, error) {
	var invalid fields
	name, problems := names.Name(req.Body.Name)
	invalid.add("name", problems)
	description := ""
	if req.Body.Description != nil {
		description, problems = names.Description(*req.Body.Description)
		invalid.add("description", problems)
	}
	if err := invalid.err(); err != nil {
		return nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	var f queries.Franchise
	err = h.inChange(ctx, func(c change) error {
		var err error
		f, err = c.q.CreateFranchise(c.ctx, queries.CreateFranchiseParams{
			ID: id, Name: name, NameKey: names.Key(name), Description: optional(description),
		})
		if err != nil {
			return err
		}
		_, err = c.log(history.Entry{Action: history.Created, Type: history.Franchise, Entity: franchiseRef(f)})
		return err
	})
	if err != nil {
		return nil, h.franchiseNameTaken(ctx, err, name)
	}
	return adminapi.CreateFranchise201JSONResponse(franchiseOf(f, queries.StoreCountsRow{})), nil
}

// EditFranchise renames an active franchise or changes its description, as the fields sent say:
// `renamed`, `description_changed`, each old → new.
func (h *adminHandlers) EditFranchise(ctx context.Context, req adminapi.EditFranchiseRequestObject) (adminapi.EditFranchiseResponseObject, error) {
	b := req.Body
	if err := checkRevision(b.Revision); err != nil {
		return nil, err
	}
	var invalid fields
	var name, description *string
	if b.Name != nil {
		n, problems := names.Name(*b.Name)
		invalid.add("name", problems)
		name = &n
	}
	if b.Description != nil {
		d, problems := names.Description(*b.Description)
		invalid.add("description", problems)
		description = &d
	}
	if err := invalid.err(); err != nil {
		return nil, err
	}

	answer, err := h.changeFranchise(ctx, req.ID, b.Revision, func(c change, f queries.Franchise) (queries.Franchise, error) {
		if f.Status != active {
			return f, errArchived
		}
		var entries []history.Entry
		edited := queries.UpdateFranchiseParams{ID: f.ID, Name: f.Name, NameKey: f.NameKey, Description: f.Description, Status: f.Status}
		if name != nil && *name != f.Name {
			entries = append(entries, history.Entry{Action: history.Renamed, Old: f.Name, New: *name})
			edited.Name, edited.NameKey = *name, names.Key(*name)
		}
		if description != nil && *description != deref(f.Description) {
			entries = append(entries, history.Entry{Action: history.DescriptionChanged, Old: f.Description, New: optional(*description)})
			edited.Description = optional(*description)
		}
		if len(entries) == 0 {
			return f, nil // nothing changes: no entry, the same revision
		}
		f, err := c.q.UpdateFranchise(c.ctx, edited)
		if err != nil {
			return f, err
		}
		for _, e := range entries {
			e.Type, e.Entity = history.Franchise, franchiseRef(f)
			if _, err := c.log(e); err != nil {
				return f, err
			}
		}
		return f, nil
	})
	if err != nil {
		if name != nil {
			err = h.franchiseNameTaken(ctx, err, *name)
		}
		return nil, err
	}
	return adminapi.EditFranchise200JSONResponse(answer), nil
}

// ArchiveFranchise archives an active franchise, and nothing in it (SPEC §6.3): `archived`.
func (h *adminHandlers) ArchiveFranchise(ctx context.Context, req adminapi.ArchiveFranchiseRequestObject) (adminapi.ArchiveFranchiseResponseObject, error) {
	answer, err := h.setFranchiseStatus(ctx, req.ID, req.Body.Revision, archived)
	if err != nil {
		return nil, err
	}
	return adminapi.ArchiveFranchise200JSONResponse(answer), nil
}

// UnarchiveFranchise un-archives an archived franchise: `unarchived`.
func (h *adminHandlers) UnarchiveFranchise(ctx context.Context, req adminapi.UnarchiveFranchiseRequestObject) (adminapi.UnarchiveFranchiseResponseObject, error) {
	answer, err := h.setFranchiseStatus(ctx, req.ID, req.Body.Revision, active)
	if err != nil {
		return nil, err
	}
	return adminapi.UnarchiveFranchise200JSONResponse(answer), nil
}

// setFranchiseStatus archives (to archived) or un-archives (to active) a franchise in the other
// status, with its entry.
func (h *adminHandlers) setFranchiseStatus(ctx context.Context, id uuid.UUID, revision int, to string) (adminapi.Franchise, error) {
	if err := checkRevision(revision); err != nil {
		return adminapi.Franchise{}, err
	}
	action, wrongState := history.Archived, errArchived
	if to == active {
		action, wrongState = history.Unarchived, errActive
	}
	return h.changeFranchise(ctx, id, revision, func(c change, f queries.Franchise) (queries.Franchise, error) {
		if f.Status == to {
			return f, wrongState
		}
		f, err := c.q.UpdateFranchise(c.ctx, queries.UpdateFranchiseParams{
			ID: f.ID, Name: f.Name, NameKey: f.NameKey, Description: f.Description, Status: to,
		})
		if err != nil {
			return f, err
		}
		_, err = c.log(history.Entry{Action: action, Type: history.Franchise, Entity: franchiseRef(f)})
		return f, err
	})
}

// DeleteFranchise deletes an archived franchise once nothing in it is active (SPEC §6.4), and its
// stores with it: `deleted`, then each store's `deleted`, caused by it.
func (h *adminHandlers) DeleteFranchise(ctx context.Context, req adminapi.DeleteFranchiseRequestObject) (adminapi.DeleteFranchiseResponseObject, error) {
	if err := checkRevision(req.Params.Revision); err != nil {
		return nil, err
	}
	err := h.inChange(ctx, func(c change) error {
		f, err := lockFranchise(c, req.ID, req.Params.Revision)
		if err != nil {
			return err
		}
		if f.Status != archived {
			return errActive
		}
		stores, err := c.q.LockFranchiseStores(c.ctx, f.ID)
		if err != nil {
			return err
		}
		activeStores := 0
		for _, s := range stores {
			if s.Status == active {
				activeStores++
			}
		}
		if activeStores > 0 {
			return refuse(http.StatusConflict, adminapi.ErrorCodeDeleteBlocked, map[string]any{"stores": activeStores})
		}

		cause, err := c.log(history.Entry{Action: history.Deleted, Type: history.Franchise, Entity: franchiseRef(f)})
		if err != nil {
			return err
		}
		franchise := franchiseRef(f)
		for _, s := range stores {
			if _, err := c.log(history.Entry{
				Action: history.Deleted, Type: history.Store, Entity: history.Ref{ID: s.ID, Name: s.Name},
				Franchise: &franchise, CausedBy: &cause,
			}); err != nil {
				return err
			}
			if err := c.q.DeleteStore(c.ctx, s.ID); err != nil {
				return err
			}
		}
		return c.q.DeleteFranchise(c.ctx, f.ID)
	})
	if err != nil {
		return nil, err
	}
	return adminapi.DeleteFranchise204Response{}, nil
}

// changeFranchise runs an operation on franchise id in one transaction: it locks the franchise,
// checks its revision, and lets apply change it. It answers the franchise as apply leaves it.
func (h *adminHandlers) changeFranchise(ctx context.Context, id uuid.UUID, revision int, apply func(change, queries.Franchise) (queries.Franchise, error)) (adminapi.Franchise, error) {
	var answer adminapi.Franchise
	err := h.inChange(ctx, func(c change) error {
		f, err := lockFranchise(c, id, revision)
		if err != nil {
			return err
		}
		if f, err = apply(c, f); err != nil {
			return err
		}
		counts, err := c.q.StoreCounts(c.ctx, f.ID)
		answer = franchiseOf(f, counts)
		return err
	})
	return answer, err
}

// lockFranchise locks franchise id for the change and checks that it is at revision: 404 notFound,
// 409 revision.conflict.
func lockFranchise(c change, id uuid.UUID, revision int) (queries.Franchise, error) {
	f, err := c.q.LockFranchise(c.ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return f, errNotFound
	case err != nil:
		return f, err
	case int(f.Revision) != revision:
		return f, errRevision
	}
	return f, nil
}

// franchiseNameTaken turns err, if the franchise name index refused name, into 409 name.taken with
// the franchise holding it; other errors pass. The clash is left to the index, so two requests racing
// for a name can't both have it.
func (h *adminHandlers) franchiseNameTaken(ctx context.Context, err error, name string) error {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != uniqueViolation || pgErr.ConstraintName != franchiseNameIndex {
		return err
	}
	existing, lookupErr := queries.New(h.pool).FranchiseByNameKey(ctx, names.Key(name))
	if lookupErr != nil {
		return fmt.Errorf("the franchise holding a taken name: %w", lookupErr)
	}
	return refuse(http.StatusConflict, adminapi.ErrorCodeNameTaken, map[string]any{
		"existing": adminapi.EntityRef{ID: existing.ID, Name: existing.Name},
	})
}

// franchiseOf is a franchise as the API answers it.
func franchiseOf(f queries.Franchise, stores queries.StoreCountsRow) adminapi.Franchise {
	return adminapi.Franchise{
		ID: f.ID, Name: f.Name, Description: f.Description, Status: adminapi.Status(f.Status), Revision: int(f.Revision),
		Counts: adminapi.FranchiseCounts{Stores: adminapi.StatusCounts{Active: int(stores.Active), Archived: int(stores.Archived)}},
	}
}

// franchiseRef is a franchise as history entries name it.
func franchiseRef(f queries.Franchise) history.Ref { return history.Ref{ID: f.ID, Name: f.Name} }
