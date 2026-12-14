package main

import (
	"context"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/puddle/v2"
	"github.com/oapi-codegen/runtime"

	"github.com/miloradowicz/online-tv-menu/server/internal/adminapi"
	"github.com/miloradowicz/online-tv-menu/server/internal/auth"
)

// The admin API's JSON is read strictly (api/admin.yaml, conventions): an unknown, repeated or wrongly
// cased name is refused, as in the configuration file. The generated code decodes and encodes through
// oapi-codegen's runtime, which takes this codec for the whole process.
func init() { runtime.SetJSONCodec(strictJSON{}) }

// strictJSON is encoding/json/v2 with unknown names refused. v2 already refuses repeated names and
// matches names case-sensitively.
type strictJSON struct{}

var strict = json.RejectUnknownMembers(true)

func (strictJSON) Marshal(v any) ([]byte, error)          { return json.Marshal(v) }
func (strictJSON) Unmarshal(data []byte, v any) error     { return json.Unmarshal(data, v, strict) }
func (strictJSON) MarshalWrite(w io.Writer, v any) error  { return json.MarshalWrite(w, v) }
func (strictJSON) UnmarshalRead(r io.Reader, v any) error { return json.UnmarshalRead(r, v, strict) }

// adminHandlers implements the admin API's generated interface.
type adminHandlers struct {
	log      *slog.Logger
	pool     *pgxpool.Pool
	version  string
	provider *auth.Provider   // Entra, or the fake provider in development
	sealer   *auth.Sealer     // encrypts refresh tokens
	now      func() time.Time // the clock; tests move it
}

var _ adminapi.StrictServerInterface = (*adminHandlers)(nil)

// adminHandler returns the admin API's routes on mux, each behind its role's check (access), with
// error answers that are codes, never text (SPEC §11.13).
func adminHandler(h *adminHandlers, mux *http.ServeMux) http.Handler {
	middlewares := []adminapi.StrictMiddlewareFunc{withCookies, h.access(adminapi.OperationRoles)} // the last runs first
	strictHandler := adminapi.NewStrictHandlerWithOptions(h, middlewares, adminapi.StrictHTTPServerOptions{
		RequestErrorHandlerFunc:  badRequest,
		ResponseErrorHandlerFunc: h.responseError,
	})
	routes := adminapi.HandlerWithOptions(strictHandler, adminapi.StdHTTPServerOptions{
		BaseRouter: mux, ErrorHandlerFunc: badRequest,
	})
	mux.HandleFunc(apiPrefix, apiNotFound(mux))
	return apiHeaders(routes)
}

// apiPrefix is the admin API's part of the site: all Caddy forwards (api/admin.yaml).
const apiPrefix = "/api/"

// apiHeaders sets the headers every /api/ answer carries (SPEC §4.4): never cached, never read as
// another type than it says. The CSP and the frame ban protect the GUI's pages, so Caddy sets them.
func apiHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, apiPrefix) || r.URL.Path == strings.TrimSuffix(apiPrefix, "/") {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
		}
		next.ServeHTTP(w, r)
	})
}

// apiNotFound answers a request under /api/ that no endpoint takes, instead of the mux's text: 404
// notFound for a path no endpoint has; 405 with Allow and no body for one that exists with other
// methods.
func apiNotFound(mux *http.ServeMux) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var allow []string
		for _, m := range []string{http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			other := r.Clone(r.Context())
			other.Method = m
			if _, pattern := mux.Handler(other); pattern != "" && pattern != apiPrefix {
				allow = append(allow, m)
			}
		}
		if len(allow) > 0 {
			w.Header().Set("Allow", strings.Join(allow, ", "))
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		writeError(w, http.StatusNotFound, adminapi.Error{Code: adminapi.ErrorCodeNotFound})
	}
}

// GetHealth answers the health endpoint: 200 when the database answers, 503 when it doesn't. The
// server keeps running meanwhile, and the pool reconnects by itself when the database is back.
func (h *adminHandlers) GetHealth(ctx context.Context, _ adminapi.GetHealthRequestObject) (adminapi.GetHealthResponseObject, error) {
	ctx, cancel := context.WithTimeout(ctx, databaseCheckTimeout)
	defer cancel()
	if err := h.pool.Ping(ctx); err != nil {
		h.log.Warn("health: the database doesn't answer", "err", err)
		return adminapi.GetHealth503JSONResponse{
			Status: adminapi.HealthStatusUnavailable, Version: h.version,
			Failing: []adminapi.HealthFailing{adminapi.HealthFailingDatabase},
		}, nil
	}
	return adminapi.GetHealth200JSONResponse{Status: adminapi.HealthStatusOk, Version: h.version}, nil
}

// writeError writes an error answer.
func writeError(w http.ResponseWriter, status int, e adminapi.Error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.MarshalWrite(w, e)
}

// badRequest answers a request the generated code couldn't read: 400 request.unknownField with the
// field, or 400 request.malformed. The decoder's message isn't sent: it is text.
func badRequest(w http.ResponseWriter, _ *http.Request, err error) {
	var se *json.SemanticError
	if errors.Is(err, json.ErrUnknownName) && errors.As(err, &se) {
		field := strings.ReplaceAll(strings.TrimPrefix(string(se.JSONPointer), "/"), "/", ".")
		writeError(w, http.StatusBadRequest, adminapi.Error{Code: adminapi.ErrorCodeRequestUnknownField, Params: map[string]any{"field": field}})
		return
	}
	writeError(w, http.StatusBadRequest, adminapi.Error{Code: adminapi.ErrorCodeRequestMalformed})
}

// refusal is an error answer a handler returns as its error, for the strict server to hand to
// responseError: one way to refuse, whatever the operation's generated answers.
type refusal struct {
	status int
	body   adminapi.Error
}

func (r *refusal) Error() string { return fmt.Sprintf("%d %s", r.status, r.body.Code) }

// refuse returns the refusal with status, code and params (nil for none).
func refuse(status int, code adminapi.ErrorCode, params map[string]any) *refusal {
	return &refusal{status: status, body: adminapi.Error{Code: code, Params: params}}
}

// The refusals without params.
var (
	errMalformed = refuse(http.StatusBadRequest, adminapi.ErrorCodeRequestMalformed, nil)
	errNotFound  = refuse(http.StatusNotFound, adminapi.ErrorCodeNotFound, nil)
	errRevision  = refuse(http.StatusConflict, adminapi.ErrorCodeRevisionConflict, nil)
	errArchived  = refuse(http.StatusConflict, adminapi.ErrorCodeEntityArchived, nil)
	errActive    = refuse(http.StatusConflict, adminapi.ErrorCodeEntityActive, nil)
)

// responseError answers the error a handler returned: a refusal as it says; the database not
// answering, 503 unavailable; anything else is a fault, 500 internal.
func (h *adminHandlers) responseError(w http.ResponseWriter, r *http.Request, err error) {
	var refused *refusal
	switch {
	case errors.As(err, &refused):
		writeError(w, refused.status, refused.body)
	case unanswered(err):
		h.log.Warn("admin API: the database doesn't answer", "method", r.Method, "path", r.URL.Path, "err", err)
		writeError(w, http.StatusServiceUnavailable, adminapi.Error{Code: adminapi.ErrorCodeUnavailable})
	default:
		h.internalError(w, r, err)
	}
}

// unanswered says whether err means the database couldn't be reached or the connection broke, rather
// than that the database refused a statement (a fault in the server) or anything else went wrong.
func unanswered(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return false
	}
	var connectErr *pgconn.ConnectError
	var netErr net.Error
	return errors.As(err, &connectErr) || errors.As(err, &netErr) || errors.Is(err, puddle.ErrClosedPool) ||
		errors.Is(err, io.ErrUnexpectedEOF) || pgconn.Timeout(err) || pgconn.SafeToRetry(err)
}

// internalError answers a fault in the server: 500 internal with a request ID, which is logged with
// the fault so an admin can find it. Nothing about the fault is sent.
func (h *adminHandlers) internalError(w http.ResponseWriter, r *http.Request, err error) {
	id := rand.Text()
	h.log.Error("admin API: internal error", "requestId", id, "method", r.Method, "path", r.URL.Path, "err", err)
	writeError(w, http.StatusInternalServerError, adminapi.Error{Code: adminapi.ErrorCodeInternal, Params: map[string]any{"requestId": id}})
}
