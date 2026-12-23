// Code copied from github.com/fulldump/glue2/holaidentity@312f920 by holaidentity/sync.sh. DO NOT EDIT.

package holaidentity

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strings"
	"sync/atomic"
)

// Legacy headers set by Glue before signed identities existed.
const (
	LegacyAuthHeader   = "X-Glue-Authentication"
	LegacyTenantHeader = "X-Holacloud-Tenant-Project-Id"
	LegacyRouteHeader  = "X-Holacloud-Project-Id"
)

type ctxKey struct{}

// WithIdentity returns a copy of ctx carrying id.
func WithIdentity(ctx context.Context, id *Identity) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext returns the verified identity of the request, if any.
func FromContext(ctx context.Context) (*Identity, bool) {
	id, ok := ctx.Value(ctxKey{}).(*Identity)
	return id, ok && id != nil
}

// Error is the uniform JSON error body used by hola.cloud services. It is
// designed to be actionable by humans and AI agents alike.
type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
	// DocsURL is absolute, or a path of this installation's docs
	// ("/docs/platform/identity/") that WriteError makes absolute with
	// DocsBase.
	DocsURL string `json:"docs_url,omitempty"`
	// RequestId correlates the error with the logs of the request.
	RequestId string `json:"request_id,omitempty"`
}

// Error implements the error interface, so handlers can return it.
func (e Error) Error() string { return e.Code + ": " + e.Message }

// AsError extracts an Error from err (errors.As), for frameworks that
// translate returned errors into responses.
func AsError(err error) (Error, bool) {
	var e Error
	if errors.As(err, &e) {
		return e, true
	}
	return Error{}, false
}

// Forbidden is the standard 403 for an authenticated caller lacking access.
func Forbidden(message string) Error {
	if message == "" {
		message = "you do not have access to this resource"
	}
	return Error{Status: http.StatusForbidden, Code: "forbidden", Message: message}
}

// NotFound is the standard 404; services answer it for resources of other
// projects too, so their existence is not disclosed.
func NotFound(message string) Error {
	if message == "" {
		message = "resource not found"
	}
	return Error{Status: http.StatusNotFound, Code: "not_found", Message: message}
}

// Documentation pages linked from the standard errors. They are paths: the
// docs are served at the root domain of each installation.
const (
	DocsIdentity = "/docs/platform/identity/"
	DocsPlatform = "/docs/platform/"
)

var docsBase atomic.Value // string, see SetDocsBase

// SetDocsBase sets the base URL of the documentation of this installation,
// e.g. "https://fulldump.net" or "http://localhost:19000". Empty: resolve it
// again from the environment.
func SetDocsBase(base string) {
	docsBase.Store(strings.TrimRight(strings.TrimSpace(base), "/"))
}

// DocsBase returns the base URL of the documentation: SetDocsBase, else
// HOLA_DOCS_URL, else https://<HOLA_DOMAIN> (HOLA_PLATFORM_SCHEME and
// HOLA_PLATFORM_PORT are honoured), else the domain of the first
// HOLA_IDENTITY_AUDIENCE ("inceptiondb.fulldump.net" -> fulldump.net), else
// https://hola.cloud. Links must point at the installation that answered,
// never at another one.
func DocsBase() string {
	if b, _ := docsBase.Load().(string); b != "" {
		return b
	}
	return docsBaseFromEnv()
}

func docsBaseFromEnv() string {
	if b := strings.TrimRight(strings.TrimSpace(os.Getenv("HOLA_DOCS_URL")), "/"); b != "" {
		return b
	}
	domain := strings.ToLower(strings.TrimSpace(os.Getenv("HOLA_DOMAIN")))
	if domain == "" {
		for _, a := range strings.Split(os.Getenv("HOLA_IDENTITY_AUDIENCE"), ",") {
			a = strings.ToLower(strings.TrimSpace(a))
			// <service>.<domain>; a bare host (127.0.0.1) says nothing
			i := strings.IndexByte(a, '.')
			if i <= 0 || net.ParseIP(a) != nil {
				continue
			}
			if d := a[i+1:]; strings.Contains(d, ".") || d == "localhost" {
				domain = d
				break
			}
		}
	}
	if domain == "" {
		domain = "hola.cloud"
	}
	scheme := strings.TrimSpace(os.Getenv("HOLA_PLATFORM_SCHEME"))
	if scheme == "" {
		scheme = "https"
	}
	base := scheme + "://" + domain
	if port := strings.TrimSpace(os.Getenv("HOLA_PLATFORM_PORT")); port != "" &&
		!(scheme == "https" && port == "443") && !(scheme == "http" && port == "80") {
		base += ":" + port
	}
	return base
}

// DocsURL returns the absolute URL of a documentation path of this
// installation (see DocsBase). Absolute URLs are returned unchanged.
func DocsURL(path string) string {
	if path == "" || !strings.HasPrefix(path, "/") {
		return path
	}
	return DocsBase() + path
}

// WriteError writes {"error": {...}} with the given status. A DocsURL path
// is made absolute with DocsBase.
func WriteError(w http.ResponseWriter, e Error) {
	e.DocsURL = DocsURL(e.DocsURL)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(e.Status)
	json.NewEncoder(w).Encode(map[string]Error{"error": e})
}

// Standard errors, exported so services return the same bodies.
var (
	ErrUnauthenticated  = errUnauthenticated
	ErrInvalidIdentity  = errInvalidIdentity
	ErrProjectRequired  = errProjectRequired
	ErrForbidden        = Forbidden("")
	ErrPlatformAdminReq = Error{Status: http.StatusForbidden, Code: "admin_required", Message: "this endpoint is reserved to platform admins"}
)

var (
	errUnauthenticated = Error{
		Status:  http.StatusUnauthorized,
		Code:    "unauthenticated",
		Message: "this endpoint requires authentication",
		Hint:    "call it through hola.cloud with a session or with Api-Key/Api-Secret headers of a project API key",
		DocsURL: DocsIdentity,
	}
	errInvalidIdentity = Error{
		Status:  http.StatusUnauthorized,
		Code:    "invalid_identity",
		Message: "the request identity could not be verified",
		Hint:    "requests must come through the hola.cloud gateway",
	}
	errProjectRequired = Error{
		Status:  http.StatusForbidden,
		Code:    "project_required",
		Message: "this endpoint acts on a project and none was selected",
		Hint:    "use a project API key, or send the X-Project header with a project you belong to",
		DocsURL: DocsIdentity,
	}
)

// Middleware verifies X-Hola-Identity and stores the identity in the request
// context. Requests without identity pass through as anonymous; use Require
// or RequireProject to protect handlers. A present but invalid token is
// rejected with 401.
func (v *Verifier) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if token := r.Header.Get(Header); token != "" {
			id, err := v.Verify(token)
			if err != nil {
				WriteError(w, errInvalidIdentity)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
			return
		}
		if v.AllowLegacy {
			if id := legacyIdentity(r); id != nil {
				next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Require rejects anonymous requests with 401.
func Require(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := FromContext(r.Context()); !ok {
			WriteError(w, errUnauthenticated)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireProject rejects requests without a tenant project.
func RequireProject(next http.Handler) http.Handler {
	return Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := FromContext(r.Context())
		if id.ProjectId == "" {
			WriteError(w, errProjectRequired)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// RequirePlatformAdmin rejects anonymous requests with 401 and every
// identity that is not a platform admin (IsPlatformAdmin) with 403
// admin_required. Mount it only behind a verifier that enforces audiences
// (HOLA_IDENTITY_AUDIENCE), never on listeners that serve customer domains.
func RequirePlatformAdmin(next http.Handler) http.Handler {
	return Require(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, _ := FromContext(r.Context())
		if !id.IsPlatformAdmin() {
			WriteError(w, ErrPlatformAdminReq)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// legacyIdentity maps the unsigned X-Glue-Authentication header to an
// Identity. Only used when AllowLegacy is set.
func legacyIdentity(r *http.Request) *Identity {
	raw := r.Header.Get(LegacyAuthHeader)
	if raw == "" {
		return nil
	}
	payload := struct {
		User   User `json:"user"`
		APIKey *struct {
			Id      string `json:"id"`
			Name    string `json:"name"`
			OwnerId string `json:"owner_id"`
		} `json:"api_key"`
	}{}
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload.User.Id == "" {
		return nil
	}
	id := &Identity{
		Issuer:         "glue-legacy",
		ProjectId:      r.Header.Get(LegacyTenantHeader),
		RouteProjectId: r.Header.Get(LegacyRouteHeader),
		Legacy:         true,
	}
	if payload.APIKey != nil || strings.HasPrefix(payload.User.Id, "apikey:") {
		id.Kind = KindAPIKey
		id.Subject = payload.User.Id
		if payload.APIKey != nil {
			id.APIKey = &APIKey{Id: payload.APIKey.Id, Name: payload.APIKey.Name, OwnerId: payload.APIKey.OwnerId}
		}
	} else {
		id.Kind = KindUser
		id.Subject = payload.User.Id
		u := payload.User
		id.User = &u
	}
	if id.ProjectId != "" {
		// Glue only forwards the tenant header after checking membership
		id.Roles = []string{RoleOwner}
	}
	return id
}

// NewVerifierFromEnv builds a verifier from the standard environment:
//
//	HOLA_IDENTITY_KEYS      comma separated public keys "<kid>:<base64>"
//	HOLA_IDENTITY_KEYS_URL  URL of Glue's key set (fetched at startup)
//	HOLA_IDENTITY_LEGACY    "true" to also accept X-Glue-Authentication
func NewVerifierFromEnv() (*Verifier, error) {
	v, err := NewVerifier(strings.Split(os.Getenv("HOLA_IDENTITY_KEYS"), ",")...)
	if err != nil {
		return nil, err
	}
	if url := os.Getenv("HOLA_IDENTITY_KEYS_URL"); url != "" {
		if err := v.FetchKeys(url, nil); err != nil {
			return nil, err
		}
	}
	for _, a := range strings.Split(os.Getenv("HOLA_IDENTITY_AUDIENCE"), ",") {
		if a = strings.TrimSpace(a); a != "" {
			v.Audiences = append(v.Audiences, a)
		}
	}
	switch strings.ToLower(os.Getenv("HOLA_IDENTITY_LEGACY")) {
	case "1", "true", "yes":
		v.AllowLegacy = true
	}
	return v, nil
}
