package main

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
	"github.com/miloradowicz/online-tv-menu/server/internal/auth"
	"github.com/miloradowicz/online-tv-menu/server/internal/config"
	"github.com/miloradowicz/online-tv-menu/server/internal/db/dbtest"
	"github.com/miloradowicz/online-tv-menu/server/internal/db/queries"
	"github.com/miloradowicz/online-tv-menu/server/internal/fakeidp"
)

// The fake provider's accounts in these tests: every role combination of SPEC §4.1.
const (
	adminID   = "00000000-0000-4000-8000-00000000c001"
	managerID = "00000000-0000-4000-8000-00000000c002"
	bothID    = "00000000-0000-4000-8000-00000000c003"
	noRoleID  = "00000000-0000-4000-8000-00000000c004"
)

// signInSetup is a server signing in with a fake provider.
type signInSetup struct {
	cfg config.Config
	s   *server
	idp *fakeidp.Provider
}

// startSignIn starts a fake provider with the four accounts, signing in as the Admin without its
// page, and a server using it.
func startSignIn(t *testing.T) signInSetup {
	t.Helper()
	idp := fakeidp.Start(t, fakeidp.Config{RedirectURIs: []string{testGUIOrigin + callbackPath}})
	idp.AddUser(fakeidp.User{ID: adminID, Name: "Ada Admin", Roles: []string{fakeidp.RoleAdmin}})
	idp.AddUser(fakeidp.User{ID: managerID, Name: "Max Manager", Roles: []string{fakeidp.RoleMenuManager}})
	idp.AddUser(fakeidp.User{ID: bothID, Name: "Bo Both", Roles: []string{fakeidp.RoleMenuManager, fakeidp.RoleAdmin}})
	idp.AddUser(fakeidp.User{ID: noRoleID, Name: "Nora None"})
	idp.SignInAs(adminID)

	url, pw := dbtest.New(t)
	cfg, s := startServerWith(t, envFor(t, secretsFor(t, idp.Issuer()), url, passwordFile(t, pw)))
	return signInSetup{cfg: cfg, s: s, idp: idp}
}

// browser plays a browser: it keeps cookies and hands redirects back instead of following them.
// (net/http's cookie jar sends no Secure cookie over http, and the tests' server is http.)
type browser struct {
	t       *testing.T
	admin   string // the admin listener, standing in for the GUI's origin
	cookies map[string]*http.Cookie
	set     []*http.Cookie // the last answer's cookies
	header  http.Header    // sent to the admin listener: the CSRF token, an Origin
}

func newBrowser(t *testing.T, st signInSetup) *browser {
	return &browser{t: t, admin: "http://" + st.cfg.AdminAddr, cookies: map[string]*http.Cookie{}, header: http.Header{}}
}

// session asks GET /api/session, as the GUI does, and returns the answer.
func (b *browser) session() adminapi.Session {
	b.t.Helper()
	resp, body := b.do(http.MethodGet, b.admin+"/api/session")
	if resp.StatusCode != http.StatusOK {
		b.t.Fatalf("GET /api/session = %d %s, want 200", resp.StatusCode, body)
	}
	var s adminapi.Session
	if err := json.Unmarshal([]byte(body), &s, json.RejectUnknownMembers(true)); err != nil {
		b.t.Fatalf("GET /api/session answered %q: %v", body, err)
	}
	return s
}

// takeToken sets the CSRF token of the browser's session, from GET /api/session, to be sent with every
// request.
func (b *browser) takeToken() {
	b.t.Helper()
	b.header.Set(csrfHeader, b.session().CsrfToken)
}

var noFollow = &http.Client{
	Timeout:       10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// do sends a request, with the cookies, to addr; an address on the GUI's origin goes to the admin
// listener. It returns the answer with its body read.
func (b *browser) do(method, addr string) (*http.Response, string) {
	b.t.Helper()
	return b.doBody(method, addr, "")
}

// doBody is do with a JSON body ("" for none).
func (b *browser) doBody(method, addr, sent string) (*http.Response, string) {
	b.t.Helper()
	addr = strings.Replace(addr, testGUIOrigin, b.admin, 1)
	var reader io.Reader
	if sent != "" {
		reader = strings.NewReader(sent)
	}
	req, err := http.NewRequest(method, addr, reader)
	if err != nil {
		b.t.Fatal(err)
	}
	if sent != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if strings.HasPrefix(addr, b.admin) {
		for _, c := range b.cookies {
			req.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
		for k, vs := range b.header {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
	}
	resp, err := noFollow.Do(req)
	if err != nil {
		b.t.Fatalf("%s %s: %v", method, addr, err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		b.t.Fatal(err)
	}
	if strings.HasPrefix(addr, b.admin) {
		b.set = resp.Cookies()
		for _, c := range b.set {
			if c.MaxAge < 0 {
				delete(b.cookies, c.Name)
			} else {
				b.cookies[c.Name] = c
			}
		}
	}
	return resp, string(body)
}

// startSignIn opens /api/sign-in and returns where it sends the browser.
func (b *browser) startSignIn(returnTo string) string {
	b.t.Helper()
	addr := b.admin + "/api/sign-in"
	if returnTo != "" {
		addr += "?returnTo=" + url.QueryEscape(returnTo)
	}
	resp, _ := b.do(http.MethodGet, addr)
	return resp.Header.Get("Location")
}

// atProvider follows the address to the provider and returns where the provider sends the browser
// back: the callback.
func (b *browser) atProvider(addr string) string {
	b.t.Helper()
	resp, _ := b.do(http.MethodGet, addr)
	if resp.StatusCode != http.StatusFound {
		b.t.Fatalf("the provider answered %d at %s, want a redirect to the callback", resp.StatusCode, addr)
	}
	return resp.Header.Get("Location")
}

// signIn goes through the whole sign-in and returns where the callback lands.
func (b *browser) signIn(returnTo string) string {
	b.t.Helper()
	resp, _ := b.do(http.MethodGet, b.atProvider(b.startSignIn(returnTo)))
	if resp.StatusCode != http.StatusSeeOther {
		b.t.Fatalf("the callback answered %d, want 303", resp.StatusCode)
	}
	return resp.Header.Get("Location")
}

// sessions returns every session row.
// userName is the name the users table holds for the user with object ID id ("" if none).
func userName(t *testing.T, s *server, id string) string {
	t.Helper()
	var name string
	err := s.pool.QueryRow(t.Context(), "SELECT name FROM users WHERE id = $1", id).Scan(&name)
	if err != nil && err != pgx.ErrNoRows {
		t.Fatal(err)
	}
	return name
}

func sessions(t *testing.T, s *server) []queries.Session {
	t.Helper()
	rows, err := s.pool.Query(t.Context(), "SELECT * FROM sessions ORDER BY created_at")
	if err != nil {
		t.Fatal(err)
	}
	all, err := pgx.CollectRows(rows, pgx.RowToStructByPos[queries.Session])
	if err != nil {
		t.Fatal(err)
	}
	return all
}

// count returns the number of rows in table.
func count(t *testing.T, s *server, table string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(t.Context(), "SELECT count(*) FROM "+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// checkCookie checks that cookie was set as SPEC §4.3 asks, for maxAge seconds.
func checkCookie(t *testing.T, set []*http.Cookie, name string, maxAge int) *http.Cookie {
	t.Helper()
	for _, c := range set {
		if c.Name != name {
			continue
		}
		if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" || c.MaxAge != maxAge {
			t.Errorf("cookie %s: %v; want Secure, HttpOnly, SameSite=Lax, Path=/, no Domain, Max-Age=%d", name, c, maxAge)
		}
		return c
	}
	t.Fatalf("no %s cookie set; set: %v", name, set)
	return nil
}

func TestSignIn(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)

	to := b.startSignIn("/franchises?page=2")
	attempt := checkCookie(t, b.set, auth.SignInCookie, int(auth.AttemptLifetime.Seconds()))
	if !strings.HasPrefix(to, st.idp.Issuer()+"/authorize?") {
		t.Fatalf("/api/sign-in sends the browser to %q, want the provider's authorization endpoint", to)
	}
	var hash []byte
	if err := st.s.pool.QueryRow(t.Context(), "SELECT binding_hash FROM sign_in_attempts").Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(hash, auth.Hash(attempt.Value)) {
		t.Error("the attempt isn't stored under the SHA-256 of its cookie")
	}

	resp, _ := b.do(http.MethodGet, b.atProvider(to))
	q := st.idp.LastAuthorize()
	if q.Get("prompt") != "select_account" || q.Get("redirect_uri") != testGUIOrigin+callbackPath {
		t.Errorf("authorization request: prompt %q, redirect_uri %q; want select_account and the callback", q.Get("prompt"), q.Get("redirect_uri"))
	}
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/franchises?page=2" {
		t.Fatalf("callback = %d to %q, want 303 to the requested page", resp.StatusCode, resp.Header.Get("Location"))
	}
	if gone := checkCookie(t, b.set, auth.SignInCookie, -1); gone.Value != "" {
		t.Error("the attempt's cookie isn't cleared")
	}
	cookie := checkCookie(t, b.set, auth.SessionCookie, int(auth.SessionLifetime.Seconds()))
	if n := count(t, st.s, "sign_in_attempts"); n != 0 {
		t.Errorf("%d sign-in attempts left, want 0: an attempt is used once", n)
	}

	all := sessions(t, st.s)
	if len(all) != 1 {
		t.Fatalf("%d sessions, want 1", len(all))
	}
	got := all[0]
	if !bytes.Equal(got.TokenHash, auth.Hash(cookie.Value)) {
		t.Error("the session isn't stored under the SHA-256 of its cookie")
	}
	if got.ID.Version() != 7 {
		t.Errorf("session id %s is UUID version %d, want 7", got.ID, got.ID.Version())
	}
	if name := userName(t, st.s, got.UserID.String()); got.UserID.String() != adminID || name != "Ada Admin" || deref(got.Role) != auth.RoleAdmin {
		t.Errorf("session user %s %q role %q, want the Admin", got.UserID, name, deref(got.Role))
	}
	if len(got.CsrfToken) < 26 {
		t.Errorf("CSRF token %q, want 128 random bits", got.CsrfToken)
	}
	if !got.ExpiresAt.Equal(got.CreatedAt.Add(auth.SessionLifetime)) || !got.RoleCheckedAt.Equal(got.CreatedAt) ||
		!got.RefreshDueAt.Equal(got.CreatedAt.Add(auth.RefreshInterval)) || time.Since(got.CreatedAt) > time.Minute {
		t.Errorf("times: created %v, expires %v, role checked %v, refresh due %v; want now, +7 days, now, +1 hour",
			got.CreatedAt, got.ExpiresAt, got.RoleCheckedAt, got.RefreshDueAt)
	}
	sealer, err := auth.NewSealer(testTokenKey)
	if err != nil {
		t.Fatal(err)
	}
	if token, err := sealer.Open(got.RefreshToken, got.ID); err != nil || token == "" {
		t.Errorf("the stored refresh token doesn't decrypt with the key and the session id: %v", err)
	}
}

// TestSignInRoles checks the role each account's session gets (SPEC §4.1).
func TestSignInRoles(t *testing.T) {
	st := startSignIn(t)
	for _, tt := range []struct{ user, role string }{
		{adminID, auth.RoleAdmin}, {managerID, auth.RoleManager}, {bothID, auth.RoleAdmin}, {noRoleID, ""},
	} {
		st.idp.SignInAs(tt.user)
		newBrowser(t, st).signIn("")
		all := sessions(t, st.s)
		last := all[len(all)-1]
		if last.UserID.String() != tt.user || deref(last.Role) != tt.role {
			t.Errorf("user %s: session of %s with role %q, want role %q", tt.user, last.UserID, deref(last.Role), tt.role)
		}
	}
}

// TestSignInReturnTo checks that a sign-in lands only on a page of our own (SPEC §4.3).
func TestSignInReturnTo(t *testing.T) {
	st := startSignIn(t)
	for returnTo, want := range map[string]string{
		"":                     "/",
		"/tvs":                 "/tvs",
		"//evil.example/x":     "/",
		"/\\evil.example":      "/",
		"https://evil.example": "/",
	} {
		if got := newBrowser(t, st).signIn(returnTo); got != want {
			t.Errorf("returnTo %q lands on %q, want %q", returnTo, got, want)
		}
	}
}

// loginError returns the SignInError of a redirect to the login page, or fails.
func loginError(t *testing.T, resp *http.Response) adminapi.SignInError {
	t.Helper()
	loc, err := url.Parse(resp.Header.Get("Location"))
	if resp.StatusCode != http.StatusSeeOther || err != nil || loc.Path != "/login" {
		t.Fatalf("answer %d to %q, want 303 to /login", resp.StatusCode, resp.Header.Get("Location"))
	}
	code := adminapi.SignInError(loc.Query().Get("signInError"))
	if !code.Valid() {
		t.Errorf("signInError %q isn't a SignInError", code)
	}
	return code
}

// TestSignInFails checks every way a sign-in fails, and that none leaves a session (SPEC §4.3).
func TestSignInFails(t *testing.T) {
	tests := []struct {
		name string
		run  func(t *testing.T, st signInSetup, b *browser) *http.Response
		want adminapi.SignInError
	}{
		{"cancelled at Microsoft", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			st.idp.SetDeclining(true)
			resp, _ := b.do(http.MethodGet, b.atProvider(b.startSignIn("")))
			return resp
		}, adminapi.SignInErrorCancelled},
		{"Microsoft answers another error", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := callbackWith(t, b, url.Values{"error": {"server_error"}, "error_description": {"AADSTS50000"}})
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorFailed},
		{"no code", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			resp, _ := b.do(http.MethodGet, callbackWith(t, b, url.Values{}))
			return resp
		}, adminapi.SignInErrorFailed},
		{"a forged code", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			resp, _ := b.do(http.MethodGet, callbackWith(t, b, url.Values{"code": {"forged"}}))
			return resp
		}, adminapi.SignInErrorFailed},
		{"the account is disabled before the exchange", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			st.idp.SetDisabled(adminID, true)
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorFailed},
		{"no attempt cookie", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			delete(b.cookies, auth.SignInCookie)
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorExpired},
		{"another browser's callback", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			resp, _ := newBrowser(t, st).do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorExpired},
		{"a replayed callback", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			attempt := b.cookies[auth.SignInCookie]
			b.do(http.MethodGet, back) // signs in
			delete(b.cookies, auth.SessionCookie)
			b.cookies[auth.SignInCookie] = attempt
			_, err := st.s.pool.Exec(t.Context(), "DELETE FROM sessions")
			if err != nil {
				t.Fatal(err)
			}
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorExpired},
		{"over 10 minutes", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			if _, err := st.s.pool.Exec(t.Context(), "UPDATE sign_in_attempts SET expires_at = now() - interval '1 second'"); err != nil {
				t.Fatal(err)
			}
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorExpired},
		{"Microsoft can't be reached at the start", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			st.idp.SetOutage(true)
			resp, _ := b.do(http.MethodGet, b.admin+"/api/sign-in")
			return resp
		}, adminapi.SignInErrorUnavailable},
		{"Microsoft can't be reached at the exchange", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			st.idp.SetOutage(true)
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorUnavailable},
		{"the database doesn't answer at the start", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			b.startSignIn("") // the discovery is done: only the database fails below
			st.s.pool.Close()
			resp, _ := b.do(http.MethodGet, b.admin+"/api/sign-in")
			return resp
		}, adminapi.SignInErrorUnavailable},
		{"the database doesn't answer at the callback", func(t *testing.T, st signInSetup, b *browser) *http.Response {
			back := b.atProvider(b.startSignIn(""))
			st.s.pool.Close()
			resp, _ := b.do(http.MethodGet, back)
			return resp
		}, adminapi.SignInErrorUnavailable},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			st := startSignIn(t)
			b := newBrowser(t, st)
			resp := tt.run(t, st, b)
			if got := loginError(t, resp); got != tt.want {
				t.Errorf("signInError %q, want %q", got, tt.want)
			}
			if _, ok := b.cookies[auth.SessionCookie]; ok {
				t.Error("a failed sign-in set a session cookie")
			}
			if strings.Contains(tt.name, "database") {
				return
			}
			if n := count(t, st.s, "sessions"); n != 0 {
				t.Errorf("%d sessions after a failed sign-in, want 0", n)
			}
		})
	}
}

// callbackWith starts a sign-in and returns its callback address with the attempt's state and the
// parameters in q, as if Microsoft had sent them.
func callbackWith(t *testing.T, b *browser, q url.Values) string {
	t.Helper()
	to, err := url.Parse(b.startSignIn(""))
	if err != nil {
		t.Fatal(err)
	}
	q.Set("state", to.Query().Get("state"))
	return testGUIOrigin + callbackPath + "?" + q.Encode()
}

// TestSignInTwoTabs checks that of two sign-ins started in one browser, the later one wins: the
// earlier one's callback fails without spending the later one's attempt.
func TestSignInTwoTabs(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)
	first := b.atProvider(b.startSignIn("/first"))
	second := b.atProvider(b.startSignIn("/second"))

	resp, _ := b.do(http.MethodGet, first)
	if got := loginError(t, resp); got != adminapi.SignInErrorExpired {
		t.Errorf("the first tab's callback: %q, want %q", got, adminapi.SignInErrorExpired)
	}
	for _, c := range b.set {
		if c.Name == auth.SignInCookie {
			t.Errorf("the first tab's failed callback touched the attempt cookie: %v", c)
		}
	}
	resp, _ = b.do(http.MethodGet, second)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/second" {
		t.Errorf("the second tab's callback = %d to %q, want 303 to /second", resp.StatusCode, resp.Header.Get("Location"))
	}
	if n := count(t, st.s, "sessions"); n != 1 {
		t.Errorf("%d sessions, want the second tab's", n)
	}
}

// TestSignInReplacesSession checks that signing in again in the same browser ends the session it
// held.
func TestSignInReplacesSession(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)
	b.signIn("")
	first := sessions(t, st.s)[0].ID
	st.idp.SignInAs(managerID)
	b.signIn("")
	all := sessions(t, st.s)
	if len(all) != 1 || all[0].ID == first || all[0].UserID.String() != managerID {
		t.Errorf("sessions after a second sign-in: %d, want only the new one", len(all))
	}
}

// errorIn decodes an Error answer strictly.
func errorIn(t *testing.T, body string) adminapi.Error {
	t.Helper()
	var e adminapi.Error
	if err := json.Unmarshal([]byte(body), &e, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf("answer %q isn't an Error: %v", body, err)
	}
	return e
}

func TestSignOut(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)
	b.signIn("")
	kept := newBrowser(t, st)
	kept.signIn("") // another browser's session stays
	b.takeToken()

	stale := b.cookies[auth.SessionCookie]
	resp, body := b.do(http.MethodDelete, b.admin+"/api/session")
	if resp.StatusCode != http.StatusNoContent || body != "" {
		t.Errorf("DELETE /api/session = %d %q, want 204", resp.StatusCode, body)
	}
	checkCookie(t, b.set, auth.SessionCookie, -1)
	if n := count(t, st.s, "sessions"); n != 1 {
		t.Errorf("%d sessions after signing out, want the other browser's only", n)
	}

	b.cookies[auth.SessionCookie] = stale // the browser didn't drop it: the session is gone anyway
	resp, body = b.do(http.MethodDelete, b.admin+"/api/session")
	if resp.StatusCode != http.StatusUnauthorized || errorIn(t, body).Code != adminapi.ErrorCodeSessionNone {
		t.Errorf("DELETE with an ended session = %d %s, want 401 session.none", resp.StatusCode, body)
	}
	checkCookie(t, b.set, auth.SessionCookie, -1)

	resp, body = newBrowser(t, st).do(http.MethodDelete, b.admin+"/api/session")
	if resp.StatusCode != http.StatusUnauthorized || errorIn(t, body).Code != adminapi.ErrorCodeSessionNone {
		t.Errorf("DELETE without a cookie = %d %s, want 401 session.none", resp.StatusCode, body)
	}
}

// TestGetSession checks what GET /api/session answers for every role combination (SPEC §4.1, §4.3),
// that a refresh's role shows at the next ask, and when it answers 401 or 503.
func TestGetSession(t *testing.T) {
	st := startSignIn(t)
	role := func(r adminapi.Role) *adminapi.Role { return &r }
	browsers := map[string]*browser{}
	for _, tt := range []struct {
		user, name string
		role       *adminapi.Role
	}{
		{adminID, "Ada Admin", role(adminapi.RoleAdmin)},
		{managerID, "Max Manager", role(adminapi.RoleManager)},
		{bothID, "Bo Both", role(adminapi.RoleAdmin)},
		{noRoleID, "Nora None", nil}, // left out: the Not authorized page
	} {
		st.idp.SignInAs(tt.user)
		b := newBrowser(t, st)
		b.signIn("")
		browsers[tt.user] = b
		s := b.session()
		if s.User.ID.String() != tt.user || s.User.Name != tt.name || (s.Role == nil) != (tt.role == nil) || (s.Role != nil && *s.Role != *tt.role) {
			t.Errorf("%s: %+v (role %v), want %s with role %v", tt.name, s, deref((*string)(s.Role)), tt.user, tt.role)
		}
		if row, _ := sessionOf(t, st.s, b.cookies[auth.SessionCookie].Value); s.CsrfToken == "" || s.CsrfToken != row.CsrfToken {
			t.Errorf("%s: CSRF token %q, want the session's", tt.name, s.CsrfToken)
		}
	}

	// A refresh's role shows at the next ask.
	st.idp.SetRoles(managerID, fakeidp.RoleAdmin)
	manager := browsers[managerID]
	makeDue(t, st.s, manager.cookies[auth.SessionCookie].Value)
	st.s.refresher.round(t.Context())
	if s := manager.session(); s.Role == nil || *s.Role != adminapi.RoleAdmin {
		t.Errorf("after the refresh: role %v, want admin", s.Role)
	}

	// No session: 401, the cookie cleared.
	expired := browsers[adminID]
	exec(t, st.s, "UPDATE sessions SET expires_at = now() - interval '1 second' WHERE token_hash = $1", auth.Hash(expired.cookies[auth.SessionCookie].Value))
	unknown := newBrowser(t, st)
	token, _ := auth.NewToken()
	unknown.cookies[auth.SessionCookie] = &http.Cookie{Name: auth.SessionCookie, Value: token}
	for name, b := range map[string]*browser{"no cookie": newBrowser(t, st), "an unknown session": unknown, "an expired session": expired} {
		resp, body := b.do(http.MethodGet, b.admin+"/api/session")
		if resp.StatusCode != http.StatusUnauthorized || errorIn(t, body).Code != adminapi.ErrorCodeSessionNone {
			t.Errorf("%s: %d %s, want 401 session.none", name, resp.StatusCode, body)
		}
		checkCookie(t, b.set, auth.SessionCookie, -1)
	}

	// The database down: 503, the cookie kept.
	st.s.pool.Close()
	b := browsers[bothID]
	resp, body := b.do(http.MethodGet, b.admin+"/api/session")
	if resp.StatusCode != http.StatusServiceUnavailable || errorIn(t, body).Code != adminapi.ErrorCodeUnavailable || len(b.set) != 0 {
		t.Errorf("with the database down: %d %s, cookies %v; want 503 unavailable, none set", resp.StatusCode, body, b.set)
	}
}

// TestSignOutCSRF checks that sign-out, like every DELETE, needs the session's CSRF token and a page
// of our own (SPEC §4.4), and that a refusal leaves the session and its cookie.
func TestSignOutCSRF(t *testing.T) {
	st := startSignIn(t)
	other := newBrowser(t, st)
	other.signIn("")
	other.takeToken()
	st.idp.SignInAs(noRoleID) // any session may sign out, also one without a role
	b := newBrowser(t, st)
	b.signIn("")
	b.takeToken()
	token := b.header.Get(csrfHeader)

	for _, tt := range []struct {
		name   string
		header http.Header
	}{
		{"no token", http.Header{}},
		{"a wrong token", http.Header{csrfHeader: {"wrong"}}},
		{"another session's token", http.Header{csrfHeader: {other.header.Get(csrfHeader)}}},
		{"from another site", http.Header{csrfHeader: {token}, "Sec-Fetch-Site": {"cross-site"}}},
		{"from another origin", http.Header{csrfHeader: {token}, "Origin": {"https://elsewhere.example"}}},
	} {
		b.header = tt.header
		resp, body := b.do(http.MethodDelete, b.admin+"/api/session")
		if resp.StatusCode != http.StatusForbidden || errorIn(t, body).Code != adminapi.ErrorCodeCsrfInvalid {
			t.Errorf("%s: DELETE = %d %s, want 403 csrf.invalid", tt.name, resp.StatusCode, body)
		}
		if len(b.set) != 0 || count(t, st.s, "sessions") != 2 {
			t.Errorf("%s: cookies set %v, %d sessions; want the session and its cookie kept", tt.name, b.set, count(t, st.s, "sessions"))
		}
	}

	// From our own page: the browser says same-origin and names our origin.
	b.header = http.Header{csrfHeader: {token}, "Sec-Fetch-Site": {"same-origin"}, "Origin": {b.admin}}
	if resp, body := b.do(http.MethodDelete, b.admin+"/api/session"); resp.StatusCode != http.StatusNoContent {
		t.Errorf("DELETE with the token from our page = %d %s, want 204", resp.StatusCode, body)
	}
	if n := count(t, st.s, "sessions"); n != 1 {
		t.Errorf("%d sessions, want the other browser's only", n)
	}
}

func TestSignOutExpired(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)
	b.signIn("")
	if _, err := st.s.pool.Exec(t.Context(), "UPDATE sessions SET expires_at = now() - interval '1 second'"); err != nil {
		t.Fatal(err)
	}
	resp, body := b.do(http.MethodDelete, b.admin+"/api/session")
	if resp.StatusCode != http.StatusUnauthorized || errorIn(t, body).Code != adminapi.ErrorCodeSessionNone {
		t.Errorf("DELETE with an expired session = %d %s, want 401 session.none", resp.StatusCode, body)
	}
	if n := count(t, st.s, "sessions"); n != 0 {
		t.Errorf("%d sessions, want the expired one deleted", n)
	}
}

func TestSignOutDatabaseDown(t *testing.T) {
	st := startSignIn(t)
	b := newBrowser(t, st)
	b.signIn("")
	st.s.pool.Close()
	resp, body := b.do(http.MethodDelete, b.admin+"/api/session")
	if resp.StatusCode != http.StatusServiceUnavailable || errorIn(t, body).Code != adminapi.ErrorCodeUnavailable {
		t.Errorf("DELETE with the database down = %d %s, want 503 unavailable", resp.StatusCode, body)
	}
	if _, ok := b.cookies[auth.SessionCookie]; !ok {
		t.Error("the cookie was cleared although the session may still be there")
	}
}

// TestSessionSurvivesRestart checks the M2 acceptance criterion: a server restart signs no one out.
func TestSessionSurvivesRestart(t *testing.T) {
	idp := fakeidp.Start(t, fakeidp.Config{RedirectURIs: []string{testGUIOrigin + callbackPath}})
	idp.AddUser(fakeidp.User{ID: adminID, Name: "Ada Admin", Roles: []string{fakeidp.RoleAdmin}})
	idp.SignInAs(adminID)
	url, pw := dbtest.New(t)
	getenv := envFor(t, secretsFor(t, idp.Issuer()), url, passwordFile(t, pw))

	cfg, err := config.Load(getenv)
	if err != nil {
		t.Fatal(err)
	}
	first, err := start(t.Context(), cfg, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- first.serve(ctx) }()
	b := &browser{t: t, admin: "http://" + first.adminLn.Addr().String(), cookies: map[string]*http.Cookie{}, header: http.Header{}}
	b.signIn("")
	b.takeToken()
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}

	cfg, second := startServerWith(t, getenv)
	b.admin = "http://" + cfg.AdminAddr
	if resp, body := b.do(http.MethodDelete, b.admin+"/api/session"); resp.StatusCode != http.StatusNoContent {
		t.Errorf("signing out after a restart = %d %s, want 204: the session should have survived", resp.StatusCode, body)
	}
	if n := count(t, second, "sessions"); n != 0 {
		t.Errorf("%d sessions after signing out, want 0", n)
	}
}
