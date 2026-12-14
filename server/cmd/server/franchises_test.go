package main

import (
	"cmp"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/puddle/v2"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
	"github.com/miloradowicz/online-tv-menu/server/internal/auth"
	"github.com/miloradowicz/online-tv-menu/server/internal/db/queries"
	"github.com/miloradowicz/online-tv-menu/server/internal/names"
)

// franchiseSetup is a server with a manager and an Admin signed in, each with their CSRF token.
type franchiseSetup struct {
	st             signInSetup
	manager, admin *browser
}

func startFranchises(t *testing.T) franchiseSetup {
	t.Helper()
	st := startSignIn(t)
	signIn := func(account string) *browser {
		st.idp.SignInAs(account)
		b := newBrowser(t, st)
		b.signIn("")
		b.takeToken()
		return b
	}
	return franchiseSetup{st: st, manager: signIn(managerID), admin: signIn(adminID)}
}

// call sends a request to the admin API with body as JSON (nil for none) and returns the status and
// the answer's body.
func (b *browser) call(method, path string, body any) (int, string) {
	b.t.Helper()
	text := ""
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			b.t.Fatal(err)
		}
		text = string(data)
	}
	resp, answer := b.doBody(method, b.admin+path, text)
	return resp.StatusCode, answer
}

// decoded decodes an answer strictly: a name the definition doesn't have fails the test.
func decoded[T any](t *testing.T, body string) T {
	t.Helper()
	var v T
	if err := json.Unmarshal([]byte(body), &v, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf("answer %q: %v", body, err)
	}
	return v
}

// wantFranchise checks a 2xx answer holding a franchise and returns it.
func wantFranchise(t *testing.T, what string, status int, body string, wantStatus int) adminapi.Franchise {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("%s: %d %s, want %d", what, status, body, wantStatus)
	}
	return decoded[adminapi.Franchise](t, body)
}

// wantError checks an error answer's status and code and returns it.
func wantError(t *testing.T, what string, status int, body string, wantStatus int, code adminapi.ErrorCode) adminapi.Error {
	t.Helper()
	if status != wantStatus {
		t.Fatalf("%s: %d %s, want %d %s", what, status, body, wantStatus, code)
	}
	e := decoded[adminapi.Error](t, body)
	if e.Code != code {
		t.Fatalf("%s: code %s (%s), want %s", what, e.Code, body, code)
	}
	return e
}

// create creates a franchise as b and returns it.
func (b *browser) create(name string) adminapi.Franchise {
	b.t.Helper()
	status, body := b.call(http.MethodPost, "/api/franchises", map[string]any{"name": name})
	return wantFranchise(b.t, "create "+name, status, body, http.StatusCreated)
}

// franchisePath is a franchise's path, with an action ("" for none).
func franchisePath(id uuid.UUID, action string) string {
	p := "/api/franchises/" + id.String()
	if action != "" {
		p += "/" + action
	}
	return p
}

// entry is a history entry as the tests compare it: references by name, values as their JSON.
type entry struct {
	Action, Type, Entity, Franchise, User, Old, New string
	CausedBy                                        *uuid.UUID
	ID                                              uuid.UUID
}

// entries returns the history log's entries for entity (all with uuid.Nil), oldest first.
func entries(t *testing.T, st signInSetup, entity uuid.UUID) []entry {
	t.Helper()
	rows, err := st.s.pool.Query(t.Context(), `SELECT action, entity_type, entity_name, coalesce(franchise_name, ''),
		coalesce(user_name, ''), coalesce(old_value::text, ''), coalesce(new_value::text, ''), caused_by, id
		FROM history WHERE $1 = '00000000-0000-0000-0000-000000000000'::uuid OR entity_id = $1 ORDER BY id`, entity)
	if err != nil {
		t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[entry])
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// actions is what each entry did and to whom, by whom: "created franchise Burger by Max Manager".
func actions(es []entry) []string {
	var out []string
	for _, e := range es {
		s := fmt.Sprintf("%s %s %s by %s", e.Action, e.Type, e.Entity, e.User)
		if e.Old != "" || e.New != "" {
			s += fmt.Sprintf(": %s -> %s", cmp.Or(e.Old, "none"), cmp.Or(e.New, "none"))
		}
		out = append(out, s)
	}
	return out
}

func wantActions(t *testing.T, what string, got []entry, want ...string) {
	t.Helper()
	if g := actions(got); !slices.Equal(g, want) {
		t.Errorf("%s: history\n%s\nwant\n%s", what, strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
}

// addStore adds a store to a franchise directly, with no history: store operations come with T3.5.
func addStore(t *testing.T, st signInSetup, franchise uuid.UUID, name, status string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7()) // in the order added, as the delete locks them
	exec(t, st.s, "INSERT INTO stores (id, franchise_id, name, name_key, status) VALUES ($1, $2, $3, $4, $5)",
		id, franchise, name, names.Key(name), status)
	return id
}

func TestCreateFranchise(t *testing.T) {
	fs := startFranchises(t)
	got := fs.manager.create("  Burger " + string(rune(0xa0)) + "  King ") // a no-break space among them
	want := adminapi.Franchise{ID: got.ID, Name: "Burger King", Status: adminapi.StatusActive, Revision: 1}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("created %+v, want %+v", got, want)
	}
	if v, err := uuid.Parse(got.ID.String()); err != nil || v.Version() != 7 {
		t.Errorf("id %s, want a UUIDv7", got.ID)
	}
	wantActions(t, "create", entries(t, fs.st, got.ID), "created franchise Burger King by Max Manager")

	status, body := fs.admin.call(http.MethodPost, "/api/franchises", map[string]any{"name": "Pizza", "description": "  Thin crust\nsince 1990 "})
	pizza := wantFranchise(t, "with a description", status, body, http.StatusCreated)
	if pizza.Description == nil || *pizza.Description != "Thin crust\nsince 1990" {
		t.Errorf("description %v, want it trimmed, its line break kept", pizza.Description)
	}
	status, body = fs.admin.call(http.MethodPost, "/api/franchises", map[string]any{"name": "Sushi", "description": "   "})
	if f := wantFranchise(t, "a blank description", status, body, http.StatusCreated); f.Description != nil {
		t.Errorf("a blank description gave %q, want none", *f.Description)
	}
	status, body = fs.admin.call(http.MethodGet, franchisePath(pizza.ID, ""), nil)
	if f := wantFranchise(t, "get", status, body, http.StatusOK); !reflect.DeepEqual(f, pizza) {
		t.Errorf("get %+v, want %+v", f, pizza)
	}

	t.Run("invalid fields", func(t *testing.T) {
		for _, tt := range []struct {
			name string
			body map[string]any
			want []adminapi.FieldError
		}{
			{"no name", map[string]any{}, []adminapi.FieldError{{Field: "name", Code: adminapi.FieldErrorCodeRequired}}},
			{"a blank name", map[string]any{"name": " \t "}, []adminapi.FieldError{{Field: "name", Code: adminapi.FieldErrorCodeRequired}}},
			{"everything wrong at once", map[string]any{
				"name":        "a" + string(rune(0x200b)) + strings.Repeat("n", 100),
				"description": strings.Repeat("d", 2001) + string(rune(7)),
			}, []adminapi.FieldError{
				{Field: "name", Code: adminapi.FieldErrorCodeInvalidCharacter, Params: map[string]any{"character": "U+200B"}},
				{Field: "name", Code: adminapi.FieldErrorCodeTooLong, Params: map[string]any{"max": float64(100)}},
				{Field: "description", Code: adminapi.FieldErrorCodeInvalidCharacter, Params: map[string]any{"character": "U+0007"}},
				{Field: "description", Code: adminapi.FieldErrorCodeTooLong, Params: map[string]any{"max": float64(2000)}},
			}},
		} {
			status, body := fs.manager.call(http.MethodPost, "/api/franchises", tt.body)
			e := wantError(t, tt.name, status, body, http.StatusUnprocessableEntity, adminapi.ErrorCodeValidation)
			if !reflect.DeepEqual(e.Fields, tt.want) {
				t.Errorf("%s: fields %+v, want %+v", tt.name, e.Fields, tt.want)
			}
		}
	})

	t.Run("name taken", func(t *testing.T) {
		exec(t, fs.st.s, "UPDATE franchises SET status = 'archived' WHERE id = $1", got.ID)
		status, body := fs.manager.call(http.MethodPost, "/api/franchises", map[string]any{"name": "BURGER KING"})
		e := wantError(t, "a name taken by an archived franchise, in other case", status, body, http.StatusConflict, adminapi.ErrorCodeNameTaken)
		wantExisting := map[string]any{"existing": map[string]any{"id": got.ID.String(), "name": "Burger King"}}
		if !reflect.DeepEqual(e.Params, wantExisting) {
			t.Errorf("params %v, want %v", e.Params, wantExisting)
		}
	})

	t.Run("refused requests", func(t *testing.T) {
		status, body := fs.manager.call(http.MethodPost, "/api/franchises", map[string]any{"name": "Tacos", "colour": "red"})
		wantError(t, "an unknown field", status, body, http.StatusBadRequest, adminapi.ErrorCodeRequestUnknownField)
		status, body = fs.manager.call(http.MethodPost, "/api/franchises", nil)
		wantError(t, "no body", status, body, http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed)
		token := fs.manager.header.Get(csrfHeader)
		fs.manager.header.Del(csrfHeader)
		status, body = fs.manager.call(http.MethodPost, "/api/franchises", map[string]any{"name": "Tacos"})
		fs.manager.header.Set(csrfHeader, token)
		wantError(t, "no CSRF token", status, body, http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid)
		if n := count(t, fs.st.s, "franchises WHERE name = 'Tacos'"); n != 0 {
			t.Errorf("%d franchises Tacos after refused requests, want none", n)
		}
	})
}

func TestEditFranchise(t *testing.T) {
	fs := startFranchises(t)
	f := fs.manager.create("Burger")
	other := fs.manager.create("Pizza")
	edit := func(b *browser, revision int, fields map[string]any) (int, string) {
		body := map[string]any{"revision": revision}
		for k, v := range fields {
			body[k] = v
		}
		return b.call(http.MethodPatch, franchisePath(f.ID, ""), body)
	}

	status, body := edit(fs.manager, 1, map[string]any{"name": "Burger House"})
	got := wantFranchise(t, "rename", status, body, http.StatusOK)
	if got.Name != "Burger House" || got.Revision != 2 {
		t.Errorf("renamed %+v, want Burger House at revision 2", got)
	}
	status, body = edit(fs.admin, 2, map[string]any{"name": "BURGER house", "description": "Since 1990"})
	got = wantFranchise(t, "case only, and a description", status, body, http.StatusOK)
	if got.Name != "BURGER house" || deref(got.Description) != "Since 1990" || got.Revision != 3 {
		t.Errorf("edited %+v, want BURGER house, Since 1990, revision 3: both changes, one revision", got)
	}
	status, body = edit(fs.manager, 3, map[string]any{"name": " BURGER  house ", "description": "Since 1990"})
	if got = wantFranchise(t, "nothing changed", status, body, http.StatusOK); got.Revision != 3 {
		t.Errorf("an edit changing nothing gave revision %d, want 3 kept", got.Revision)
	}
	status, body = edit(fs.manager, 3, map[string]any{"description": ""})
	if got = wantFranchise(t, "clear the description", status, body, http.StatusOK); got.Description != nil || got.Revision != 4 {
		t.Errorf("cleared %+v, want no description, revision 4", got)
	}
	wantActions(t, "edits", entries(t, fs.st, f.ID),
		"created franchise Burger by Max Manager",
		`renamed franchise Burger House by Max Manager: "Burger" -> "Burger House"`,
		`renamed franchise BURGER house by Ada Admin: "Burger House" -> "BURGER house"`,
		`description_changed franchise BURGER house by Ada Admin: none -> "Since 1990"`,
		`description_changed franchise BURGER house by Max Manager: "Since 1990" -> none`,
	)

	for _, tt := range []struct {
		name     string
		revision int
		fields   map[string]any
		status   int
		code     adminapi.ErrorCode
	}{
		{"no revision", 0, map[string]any{"name": "X"}, http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed},
		{"an invalid name, before the revision", 1, map[string]any{"name": ""}, http.StatusUnprocessableEntity, adminapi.ErrorCodeValidation},
		{"a stale revision", 3, map[string]any{"name": "X"}, http.StatusConflict, adminapi.ErrorCodeRevisionConflict},
		{"a stale revision, changing nothing", 3, nil, http.StatusConflict, adminapi.ErrorCodeRevisionConflict},
		{"another's name", 4, map[string]any{"name": "pizza"}, http.StatusConflict, adminapi.ErrorCodeNameTaken},
	} {
		status, body := edit(fs.manager, tt.revision, tt.fields)
		wantError(t, tt.name, status, body, tt.status, tt.code)
	}
	status, body = fs.manager.call(http.MethodPatch, franchisePath(uuid.New(), ""), map[string]any{"revision": 1})
	wantError(t, "no such franchise", status, body, http.StatusNotFound, adminapi.ErrorCodeNotFound)
	status, body = fs.manager.call(http.MethodPatch, "/api/franchises/not-an-id", map[string]any{"revision": 1})
	wantError(t, "not an id", status, body, http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed)

	status, body = fs.manager.call(http.MethodPost, franchisePath(f.ID, "archive"), map[string]any{"revision": 4})
	wantFranchise(t, "archive", status, body, http.StatusOK)
	status, body = edit(fs.manager, 5, map[string]any{"description": "X"})
	wantError(t, "archived", status, body, http.StatusConflict, adminapi.ErrorCodeEntityArchived)
	if n := len(entries(t, fs.st, f.ID)); n != 6 {
		t.Errorf("%d entries after the refused edits, want 6", n)
	}
	if n := len(entries(t, fs.st, other.ID)); n != 1 {
		t.Errorf("the other franchise has %d entries, want 1", n)
	}
}

func TestArchiveFranchise(t *testing.T) {
	fs := startFranchises(t)
	f := fs.manager.create("Burger")
	addStore(t, fs.st, f.ID, "Downtown", active)
	addStore(t, fs.st, f.ID, "Airport", archived)
	action := func(name string, revision int) (int, string) {
		return fs.manager.call(http.MethodPost, franchisePath(f.ID, name), map[string]any{"revision": revision})
	}

	status, body := fs.manager.call(http.MethodGet, franchisePath(f.ID, ""), nil)
	got := wantFranchise(t, "get", status, body, http.StatusOK)
	if got.Counts.Stores != (adminapi.StatusCounts{Active: 1, Archived: 1}) {
		t.Errorf("counts %+v, want 1 active, 1 archived store: the archive warning's", got.Counts)
	}
	status, body = action("unarchive", 1)
	wantError(t, "un-archive an active one", status, body, http.StatusConflict, adminapi.ErrorCodeEntityActive)
	status, body = action("archive", 1)
	if got = wantFranchise(t, "archive", status, body, http.StatusOK); got.Status != adminapi.StatusArchived || got.Revision != 2 {
		t.Errorf("archived %+v, want archived at revision 2", got)
	}
	var storeStatus string
	if err := fs.st.s.pool.QueryRow(t.Context(), "SELECT status FROM stores WHERE name = 'Downtown'").Scan(&storeStatus); err != nil || storeStatus != active {
		t.Errorf("the active store is %q, %v after archiving its franchise, want active: no cascade", storeStatus, err)
	}
	status, body = action("archive", 2)
	wantError(t, "archive an archived one", status, body, http.StatusConflict, adminapi.ErrorCodeEntityArchived)
	status, body = action("unarchive", 1)
	wantError(t, "a stale revision", status, body, http.StatusConflict, adminapi.ErrorCodeRevisionConflict)
	status, body = action("unarchive", 2)
	if got = wantFranchise(t, "un-archive", status, body, http.StatusOK); got.Status != adminapi.StatusActive || got.Revision != 3 {
		t.Errorf("un-archived %+v, want active at revision 3", got)
	}
	status, body = fs.manager.call(http.MethodPost, franchisePath(uuid.New(), "archive"), map[string]any{"revision": 1})
	wantError(t, "no such franchise", status, body, http.StatusNotFound, adminapi.ErrorCodeNotFound)
	status, body = fs.manager.call(http.MethodPost, franchisePath(f.ID, "archive"), map[string]any{})
	wantError(t, "no revision", status, body, http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed)
	wantActions(t, "archive", entries(t, fs.st, f.ID),
		"created franchise Burger by Max Manager",
		"archived franchise Burger by Max Manager",
		"unarchived franchise Burger by Max Manager",
	)
}

func TestDeleteFranchise(t *testing.T) {
	fs := startFranchises(t)
	f := fs.manager.create("Burger")
	keep := fs.manager.create("Pizza")
	keepStore := addStore(t, fs.st, keep.ID, "Downtown", archived)
	downtown := addStore(t, fs.st, f.ID, "Downtown", active)
	addStore(t, fs.st, f.ID, "Airport", archived)
	del := func(b *browser, id uuid.UUID, revision int) (int, string) {
		return b.call(http.MethodDelete, franchisePath(id, "")+fmt.Sprintf("?revision=%d", revision), nil)
	}

	status, body := del(fs.admin, f.ID, 1)
	wantError(t, "active", status, body, http.StatusConflict, adminapi.ErrorCodeEntityActive)
	status, body = fs.manager.call(http.MethodPost, franchisePath(f.ID, "archive"), map[string]any{"revision": 1})
	wantFranchise(t, "archive", status, body, http.StatusOK)
	status, body = del(fs.manager, f.ID, 2)
	wantError(t, "a manager", status, body, http.StatusForbidden, adminapi.ErrorCodeRoleNotAllowed)
	status, body = del(fs.admin, f.ID, 1)
	wantError(t, "a stale revision", status, body, http.StatusConflict, adminapi.ErrorCodeRevisionConflict)
	status, body = del(fs.admin, f.ID, 2)
	e := wantError(t, "an active store", status, body, http.StatusConflict, adminapi.ErrorCodeDeleteBlocked)
	if !reflect.DeepEqual(e.Params, map[string]any{"stores": float64(1)}) {
		t.Errorf("blocked by %v, want 1 store", e.Params)
	}
	status, body = fs.admin.call(http.MethodDelete, franchisePath(f.ID, ""), nil)
	wantError(t, "no revision", status, body, http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed)

	exec(t, fs.st.s, "UPDATE stores SET status = 'archived' WHERE id = $1", downtown)
	if status, body = del(fs.admin, f.ID, 2); status != http.StatusNoContent || body != "" {
		t.Fatalf("delete: %d %s, want 204 and no body", status, body)
	}
	status, body = fs.admin.call(http.MethodGet, franchisePath(f.ID, ""), nil)
	wantError(t, "get a deleted one", status, body, http.StatusNotFound, adminapi.ErrorCodeNotFound)
	status, body = del(fs.admin, f.ID, 2)
	wantError(t, "delete a deleted one", status, body, http.StatusNotFound, adminapi.ErrorCodeNotFound)
	if n := count(t, fs.st.s, "stores"); n != 1 {
		t.Errorf("%d stores left, want 1: the other franchise's", n)
	}
	if n := count(t, fs.st.s, fmt.Sprintf("stores WHERE id = '%s'", keepStore)); n != 1 {
		t.Error("the other franchise's store was deleted")
	}

	all := entries(t, fs.st, uuid.Nil)
	wantActions(t, "delete", all,
		"created franchise Burger by Max Manager",
		"created franchise Pizza by Max Manager",
		"archived franchise Burger by Max Manager",
		"deleted franchise Burger by Ada Admin",
		"deleted store Downtown by Ada Admin", // the stores in their lock order, by id
		"deleted store Airport by Ada Admin",
	)
	if len(all) == 6 {
		cause := all[3].ID
		for _, s := range all[4:] {
			if s.CausedBy == nil || *s.CausedBy != cause || s.Franchise != "Burger" {
				t.Errorf("store entry %+v, want caused by the franchise's %s, in franchise Burger", s, cause)
			}
		}
	}
}

func TestListFranchises(t *testing.T) {
	fs := startFranchises(t)
	q := queries.New(fs.st.s.pool)
	add := func(name, status string) uuid.UUID {
		t.Helper()
		f, err := q.CreateFranchise(t.Context(), queries.CreateFranchiseParams{ID: uuid.New(), Name: name, NameKey: names.Key(name)})
		if err != nil {
			t.Fatal(err)
		}
		if status == archived {
			exec(t, fs.st.s, "UPDATE franchises SET status = 'archived' WHERE id = $1", f.ID)
		}
		return f.ID
	}
	list := func(query string) adminapi.FranchisePage {
		t.Helper()
		status, body := fs.manager.call(http.MethodGet, "/api/franchises"+query, nil)
		if status != http.StatusOK {
			t.Fatalf("list %s: %d %s", query, status, body)
		}
		return decoded[adminapi.FranchisePage](t, body)
	}
	namesOf := func(p adminapi.FranchisePage) []string {
		var out []string
		for _, f := range p.Items {
			out = append(out, f.Name)
		}
		return out
	}

	if status, body := fs.manager.call(http.MethodGet, "/api/franchises", nil); status != http.StatusOK || body != `{"items":[],"page":1,"total":0}` {
		t.Errorf("an empty list: %d %s, want an empty items list, page 1, total 0", status, body)
	}
	byName := []string{"Apple", "banana", "Éclair", "Zoo", "Ёж", "жук", "я"} // ICU's root order, not the bytes'
	for _, i := range []int{3, 6, 1, 4, 0, 5, 2} {
		add(byName[i], active)
	}
	add("Old", archived)
	burger := add("100% Burger", active)
	add("1000 Burger", active)
	addStore(t, fs.st, burger, "A", active)
	addStore(t, fs.st, burger, "B", archived)
	addStore(t, fs.st, burger, "C", archived)

	p := list("")
	if got := namesOf(p)[2:]; !slices.Equal(got, byName) || p.Total != 9 {
		t.Errorf("by name: %v of %d, want the burgers, then %v, of 9 (the archived one left out)", namesOf(p), p.Total, byName)
	}
	p = list("?sort=-name&includeArchived=true")
	if got := namesOf(p); len(got) != 10 || got[0] != "я" || got[4] != "Old" || p.Total != 10 {
		t.Errorf("descending, archived too: %v of %d", got, p.Total)
	}
	for search, want := range map[string][]string{
		"0%":    {"100% Burger"}, // % is a character, not a wildcard
		"ЁЖ":    {"Ёж"},
		" zOO ": {"Zoo"},
		"_":     nil,
		"old":   nil, // archived
	} {
		p = list("?search=" + url.QueryEscape(search))
		if got := namesOf(p); !slices.Equal(got, want) || p.Total != len(want) {
			t.Errorf("search %q: %v of %d, want %v", search, got, p.Total, want)
		}
	}
	p = list("?search=burger&sort=-name")
	if len(p.Items) != 2 || p.Items[0].Name != "1000 Burger" || p.Items[1].Counts.Stores != (adminapi.StatusCounts{Active: 1, Archived: 2}) {
		t.Errorf("descending, with counts: %+v, want 1000 Burger, then 100%% Burger with 1 active, 2 archived stores", p.Items)
	}

	for i := range 51 {
		add(fmt.Sprintf("Page %02d", i+1), active)
	}
	for _, tt := range []struct {
		query string
		first string
		n     int
	}{
		{"?search=page", "Page 01", 50},
		{"?search=page&page=2", "Page 51", 1},
		{"?search=page&page=2&sort=-name", "Page 01", 1},
		{"?search=page&page=3", "", 0},
		{"?search=page&page=99999999", "", 0},
	} {
		p = list(tt.query)
		if len(p.Items) != tt.n || p.Total != 51 || tt.n > 0 && p.Items[0].Name != tt.first {
			t.Errorf("%s: %d items from %v of %d, want %d from %q of 51", tt.query, len(p.Items), namesOf(p), p.Total, tt.n, tt.first)
		}
	}
	for _, query := range []string{"?page=0", "?page=x", "?sort=size", "?includeArchived=maybe"} {
		status, body := fs.manager.call(http.MethodGet, "/api/franchises"+query, nil)
		wantError(t, query, status, body, http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed)
	}
}

// TestFranchiseNameRace: of eight creates racing for one name, one wins and the others are told whose
// it is; none is a fault.
func TestFranchiseNameRace(t *testing.T) {
	fs := startFranchises(t)
	cookie := fs.manager.cookies[auth.SessionCookie].Value
	token := fs.manager.header.Get(csrfHeader)
	const racers = 8
	statuses := make([]int, racers)
	bodies := make([]string, racers)
	var wg sync.WaitGroup
	for i := range racers {
		wg.Go(func() {
			req, err := http.NewRequest(http.MethodPost, fs.manager.admin+"/api/franchises", strings.NewReader(fmt.Sprintf(`{"name": "Burger %c"}`, "kK"[i%2])))
			if err != nil {
				t.Error(err)
				return
			}
			req.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: cookie})
			req.Header.Set(csrfHeader, token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Error(err)
				return
			}
			defer resp.Body.Close()
			data, _ := io.ReadAll(resp.Body)
			statuses[i], bodies[i] = resp.StatusCode, string(data)
		})
	}
	wg.Wait()
	created := 0
	for i := range racers {
		switch statuses[i] {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			wantError(t, "a racer", statuses[i], bodies[i], http.StatusConflict, adminapi.ErrorCodeNameTaken)
		default:
			t.Errorf("racer %d: %d %s, want 201 or 409", i, statuses[i], bodies[i])
		}
	}
	if created != 1 || count(t, fs.st.s, "franchises") != 1 || count(t, fs.st.s, "history") != 1 {
		t.Errorf("%d created, %d rows, %d entries; want one of each", created, count(t, fs.st.s, "franchises"), count(t, fs.st.s, "history"))
	}
}

// TestFranchisesDatabaseDown: an operation whose database doesn't answer is 503 unavailable.
func TestFranchisesDatabaseDown(t *testing.T) {
	fs := startFranchises(t)
	h := &adminHandlers{log: slog.New(slog.DiscardHandler), pool: fs.st.s.pool}
	fs.st.s.pool.Close()
	_, err := h.ListFranchises(t.Context(), adminapi.ListFranchisesRequestObject{})
	w := httptest.NewRecorder()
	h.responseError(w, httptest.NewRequest(http.MethodGet, "/api/franchises", nil), err)
	if status, e := errorOf(t, w); status != http.StatusServiceUnavailable || e.Code != adminapi.ErrorCodeUnavailable {
		t.Errorf("with the database down: %d %+v (from %v), want 503 unavailable", status, e, err)
	}
}

// TestResponseError: a refusal answers as it says; the database not answering is 503; a statement the
// database refused, or any other error, is a fault.
func TestResponseError(t *testing.T) {
	h := &adminHandlers{log: slog.New(slog.DiscardHandler)}
	for _, tt := range []struct {
		name   string
		err    error
		status int
		code   adminapi.ErrorCode
	}{
		{"a refusal", fmt.Errorf("wrapped: %w", errRevision), http.StatusConflict, adminapi.ErrorCodeRevisionConflict},
		{"the pool closed", puddle.ErrClosedPool, http.StatusServiceUnavailable, adminapi.ErrorCodeUnavailable},
		{"no connection", &pgconn.ConnectError{}, http.StatusServiceUnavailable, adminapi.ErrorCodeUnavailable},
		{"the connection broke", io.ErrUnexpectedEOF, http.StatusServiceUnavailable, adminapi.ErrorCodeUnavailable},
		{"a refused statement", &pgconn.PgError{Code: "42601"}, http.StatusInternalServerError, adminapi.ErrorCodeInternal},
		{"another error", errors.New("x"), http.StatusInternalServerError, adminapi.ErrorCodeInternal},
	} {
		w := httptest.NewRecorder()
		h.responseError(w, httptest.NewRequest(http.MethodGet, "/api/x", nil), tt.err)
		if status, e := errorOf(t, w); status != tt.status || e.Code != tt.code {
			t.Errorf("%s: %d %s, want %d %s", tt.name, status, e.Code, tt.status, tt.code)
		}
	}
}
