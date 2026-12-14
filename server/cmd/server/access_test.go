package main

import (
	"context"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
	"github.com/miloradowicz/online-tv-menu/server/internal/auth"
)

// wantRoles is every operation's role as SPEC §4.2 gives it: the test of the table generated from
// api/admin.yaml. Each new endpoint adds its line, with the row of §4.2 it follows.
var wantRoles = map[string]adminapi.OperationRole{
	"GetHealth":      adminapi.OperationRoleNone, // the host's health check (§3), not the GUI's
	"GetSession":     adminapi.OperationRoleNone, // §4.3: any session, so the GUI can show Not authorized
	"SignIn":         adminapi.OperationRoleNone, // §4.3: before a session exists
	"SignInCallback": adminapi.OperationRoleNone, // §4.3
	"SignOut":        adminapi.OperationRoleNone, // §4.3: any session, also one without a role

	"ListFranchises":     adminapi.OperationRoleManager, // §4.2: both roles see all franchises
	"GetFranchise":       adminapi.OperationRoleManager,
	"CreateFranchise":    adminapi.OperationRoleManager, // franchises & stores: create, edit
	"EditFranchise":      adminapi.OperationRoleManager,
	"ArchiveFranchise":   adminapi.OperationRoleManager, // archive / un-archive anything
	"UnarchiveFranchise": adminapi.OperationRoleManager,
	"DeleteFranchise":    adminapi.OperationRoleAdmin, // delete anything: Admin only
}

func TestOperationRoles(t *testing.T) {
	if !maps.Equal(adminapi.OperationRoles, wantRoles) {
		t.Errorf("api/admin.yaml's roles:\n%v\nSPEC §4.2's (wantRoles):\n%v", adminapi.OperationRoles, wantRoles)
	}
	// The table's names must be those the strict server hands its middleware: its methods' names.
	iface := reflect.TypeFor[adminapi.StrictServerInterface]()
	var methods []string
	for i := range iface.NumMethod() {
		methods = append(methods, iface.Method(i).Name)
	}
	if ops := slices.Sorted(maps.Keys(adminapi.OperationRoles)); !slices.Equal(ops, methods) {
		t.Errorf("operations with a role: %v; the generated interface's: %v", ops, methods)
	}
}

func TestAllows(t *testing.T) {
	for _, tt := range []struct {
		op   adminapi.OperationRole
		role string
		want bool
	}{
		{adminapi.OperationRoleManager, auth.RoleManager, true},
		{adminapi.OperationRoleManager, auth.RoleAdmin, true},
		{adminapi.OperationRoleManager, "", false},
		{adminapi.OperationRoleAdmin, auth.RoleAdmin, true},
		{adminapi.OperationRoleAdmin, auth.RoleManager, false},
		{adminapi.OperationRoleAdmin, "", false},
		{adminapi.OperationRoleNone, auth.RoleAdmin, false}, // never asked: none passes before
		{"unknown", auth.RoleAdmin, false},
	} {
		if got := allows(tt.op, tt.role); got != tt.want {
			t.Errorf("allows(%q, %q) = %v, want %v", tt.op, tt.role, got, tt.want)
		}
	}
}

// probeRoles are stand-in operations of each role, to test the checks apart from any endpoint.
var probeRoles = map[string]adminapi.OperationRole{
	"Open": adminapi.OperationRoleNone, "Manage": adminapi.OperationRoleManager, "Administer": adminapi.OperationRoleAdmin,
}

// probe calls operation through h's access check with the session cookie (none for ""). It returns
// the answer and, when the handler was reached, the session it found.
func probe(t *testing.T, h *adminHandlers, operation, cookie string) (*httptest.ResponseRecorder, *session) {
	t.Helper()
	return probeWith(t, h, http.MethodGet, operation, cookie, nil)
}

// probeWith is probe with another method and headers.
func probeWith(t *testing.T, h *adminHandlers, method, operation, cookie string, header http.Header) (*httptest.ResponseRecorder, *session) {
	t.Helper()
	var reached *session
	handler := func(ctx context.Context, w http.ResponseWriter, _ *http.Request, _ any) (any, error) {
		s, _ := sessionFrom(ctx)
		reached = &s
		w.WriteHeader(http.StatusOK)
		return nil, nil
	}
	r := httptest.NewRequest(method, "/api/probe", nil)
	for k, vs := range header {
		for _, v := range vs {
			r.Header.Add(k, v) // canonical, as a header read off the wire is
		}
	}
	if cookie != "" {
		r.AddCookie(&http.Cookie{Name: auth.SessionCookie, Value: cookie})
	}
	w := httptest.NewRecorder()
	resp, err := h.access(probeRoles)(handler, operation)(r.Context(), w, r, nil)
	if resp != nil || err != nil {
		t.Fatalf("%s: the middleware returned %v, %v; want nil, nil (the answer is written)", operation, resp, err)
	}
	return w, reached
}

// testCSRF checks the CSRF token and the cross-origin check on state-changing calls (SPEC §4.4), in
// their place between the session and the role.
func testCSRF(t *testing.T, st signInSetup, h *adminHandlers, cookie map[string]string) {
	token := func(c string) string {
		s, _ := sessionOf(t, st.s, c)
		return s.CsrfToken
	}
	manager, admin, noRole := cookie[managerID], cookie[adminID], cookie[noRoleID]
	with := func(token string, more ...string) http.Header {
		h := http.Header{csrfHeader: {token}}
		for i := 0; i < len(more); i += 2 {
			h.Set(more[i], more[i+1])
		}
		return h
	}
	for _, tt := range []struct {
		name, method, operation, cookie string
		header                          http.Header
		status                          int
		code                            adminapi.ErrorCode
	}{
		{"GET needs no token", http.MethodGet, "Manage", manager, nil, http.StatusOK, ""},
		{"HEAD needs no token", http.MethodHead, "Manage", manager, nil, http.StatusOK, ""},
		{"no token", http.MethodDelete, "Manage", manager, nil, http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"an empty token", http.MethodPost, "Manage", manager, with(""), http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"a wrong token", http.MethodPatch, "Manage", manager, with("wrong"), http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"another session's token", http.MethodPut, "Manage", manager, with(token(admin)), http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"from another site", http.MethodPost, "Manage", manager, with(token(manager), "Sec-Fetch-Site", "cross-site"), http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"from another origin", http.MethodPost, "Manage", manager, with(token(manager), "Origin", "https://elsewhere.example"), http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"POST", http.MethodPost, "Manage", manager, with(token(manager)), http.StatusOK, ""},
		{"PUT", http.MethodPut, "Manage", manager, with(token(manager)), http.StatusOK, ""},
		{"PATCH from our page", http.MethodPatch, "Manage", manager, with(token(manager), "Sec-Fetch-Site", "same-origin", "Origin", "http://example.com"), http.StatusOK, ""},
		{"DELETE, Admin's", http.MethodDelete, "Administer", admin, with(token(admin)), http.StatusOK, ""},
		{"the session comes first", http.MethodDelete, "Manage", "", nil, http.StatusUnauthorized, adminapi.ErrorCodeSessionNone},
		{"the token before the role", http.MethodDelete, "Administer", manager, nil, http.StatusForbidden, adminapi.ErrorCodeCsrfInvalid},
		{"then the role", http.MethodDelete, "Administer", manager, with(token(manager)), http.StatusForbidden, adminapi.ErrorCodeRoleNotAllowed},
		{"no role, with its token", http.MethodDelete, "Manage", noRole, with(token(noRole)), http.StatusForbidden, adminapi.ErrorCodeRoleNotAllowed},
		{"none needs no token", http.MethodDelete, "Open", "", nil, http.StatusOK, ""},
	} {
		w, reached := probeWith(t, h, tt.method, tt.operation, tt.cookie, tt.header)
		if w.Code != tt.status {
			t.Errorf("%s: %d %s, want %d", tt.name, w.Code, w.Body, tt.status)
			continue
		}
		if tt.code != "" && (errorIn(t, w.Body.String()).Code != tt.code || reached != nil) {
			t.Errorf("%s: %s, handler reached %v; want %s, not reached", tt.name, w.Body, reached != nil, tt.code)
		}
	}
}

// TestAccess checks the order of checks of SPEC §4.4 and the roles of §4.2, with sessions signed in
// through the fake provider.
func TestAccess(t *testing.T) {
	st := startSignIn(t)
	cookie := map[string]string{} // by account
	for _, id := range []string{adminID, managerID, bothID, noRoleID} {
		st.idp.SignInAs(id)
		b := newBrowser(t, st) // a browser each: a new sign-in replaces the browser's session
		b.signIn("")
		cookie[id] = b.cookies[auth.SessionCookie].Value
	}
	expired := newBrowser(t, st)
	st.idp.SignInAs(adminID)
	expired.signIn("")
	if _, err := st.s.pool.Exec(t.Context(), "UPDATE sessions SET expires_at = now() - interval '1 second' WHERE token_hash = $1",
		auth.Hash(expired.cookies[auth.SessionCookie].Value)); err != nil {
		t.Fatal(err)
	}
	unknown, _ := auth.NewToken()

	h := &adminHandlers{log: slog.New(slog.DiscardHandler), pool: st.s.pool, now: time.Now}
	for _, tt := range []struct {
		name, operation, cookie string
		status                  int
		code                    adminapi.ErrorCode
		user, role              string // the session the handler finds
	}{
		{"none needs no session", "Open", "", http.StatusOK, "", "", ""},
		{"none ignores the role", "Open", cookie[noRoleID], http.StatusOK, "", "", ""},
		{"no cookie", "Manage", "", http.StatusUnauthorized, adminapi.ErrorCodeSessionNone, "", ""},
		{"unknown session", "Manage", unknown, http.StatusUnauthorized, adminapi.ErrorCodeSessionNone, "", ""},
		{"expired session", "Administer", expired.cookies[auth.SessionCookie].Value, http.StatusUnauthorized, adminapi.ErrorCodeSessionNone, "", ""},
		{"no role: manager's", "Manage", cookie[noRoleID], http.StatusForbidden, adminapi.ErrorCodeRoleNotAllowed, "", ""},
		{"no role: admin's", "Administer", cookie[noRoleID], http.StatusForbidden, adminapi.ErrorCodeRoleNotAllowed, "", ""},
		{"manager: manager's", "Manage", cookie[managerID], http.StatusOK, "", managerID, auth.RoleManager},
		{"manager: admin's", "Administer", cookie[managerID], http.StatusForbidden, adminapi.ErrorCodeRoleNotAllowed, "", ""},
		{"admin: manager's", "Manage", cookie[adminID], http.StatusOK, "", adminID, auth.RoleAdmin},
		{"admin: admin's", "Administer", cookie[adminID], http.StatusOK, "", adminID, auth.RoleAdmin},
		{"both: admin's", "Administer", cookie[bothID], http.StatusOK, "", bothID, auth.RoleAdmin},
		{"operation without a role", "Forgotten", cookie[adminID], http.StatusInternalServerError, adminapi.ErrorCodeInternal, "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w, reached := probe(t, h, tt.operation, tt.cookie)
			if w.Code != tt.status {
				t.Fatalf("status %d %s, want %d", w.Code, w.Body, tt.status)
			}
			if tt.code != "" {
				if got := errorIn(t, w.Body.String()).Code; got != tt.code {
					t.Errorf("code %s, want %s", got, tt.code)
				}
				if reached != nil {
					t.Error("the handler ran for a refused request")
				}
			}
			if tt.code == adminapi.ErrorCodeSessionNone {
				checkCookie(t, w.Result().Cookies(), auth.SessionCookie, -1) // cleared
			} else if len(w.Result().Cookies()) != 0 {
				t.Errorf("cookies set: %v, want none", w.Result().Cookies())
			}
			if tt.user != "" {
				if reached == nil || reached.UserID.String() != tt.user || reached.Role != tt.role || reached.UserName == "" || reached.CSRFToken == "" {
					t.Errorf("the handler found %+v, want the session of %s with role %s", reached, tt.user, tt.role)
				}
			} else if tt.status == http.StatusOK && reached != nil && *reached != (session{}) {
				t.Errorf("the handler found a session %+v on an operation of role none", *reached)
			}
		})
	}

	t.Run("CSRF", func(t *testing.T) { testCSRF(t, st, h, cookie) })

	// The database down: 503 unavailable, and the cookie kept, since the session may still be there.
	st.s.pool.Close()
	w, reached := probe(t, h, "Manage", cookie[adminID])
	if w.Code != http.StatusServiceUnavailable || errorIn(t, w.Body.String()).Code != adminapi.ErrorCodeUnavailable || reached != nil {
		t.Errorf("with the database down: %d %s, want 503 unavailable", w.Code, w.Body)
	}
	if len(w.Result().Cookies()) != 0 {
		t.Errorf("cookies set with the database down: %v, want none", w.Result().Cookies())
	}
}
