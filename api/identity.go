package api

import (
	"context"
	"net/http"

	"github.com/fulldump/box"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

// Identities come from Glue's signed X-Hola-Identity header, verified by
// holaidentity.Verifier.Middleware wrapping the whole service (see main).
// Box keeps the request context values, so handlers read the identity with
// holaidentity.FromContext(ctx).

var (
	errUnauthenticated = holaidentity.Error{
		Status:  http.StatusUnauthorized,
		Code:    "unauthenticated",
		Message: "this endpoint requires authentication",
		Hint:    "call it through hola.cloud with a session or with Api-Key/Api-Secret headers of a project API key",
		DocsURL: "https://hola.cloud/docs/authentication",
	}
	errProjectRequired = holaidentity.Error{
		Status:  http.StatusForbidden,
		Code:    "project_required",
		Message: "queues belong to a project and none was selected",
		Hint:    "use a project API key, or send the X-Project header with a project you belong to",
		DocsURL: "https://hola.cloud/docs/projects",
	}
	errNotOwner = holaidentity.Error{
		Status:  http.StatusForbidden,
		Code:    "forbidden",
		Message: "only owners of the project can modify or consume its queues",
		DocsURL: "https://hola.cloud/docs/projects",
	}
)

// RequireIdentity rejects anonymous requests with 401.
func RequireIdentity(next box.H) box.H {
	return func(ctx context.Context) {
		if _, ok := holaidentity.FromContext(ctx); !ok {
			holaidentity.WriteError(box.GetResponse(ctx), errUnauthenticated)
			return
		}
		next(ctx)
	}
}

// RequireProject rejects requests without identity (401) or without tenant
// project (403 project_required).
func RequireProject(next box.H) box.H {
	return RequireIdentity(func(ctx context.Context) {
		id, _ := holaidentity.FromContext(ctx)
		if id.ProjectId == "" {
			holaidentity.WriteError(box.GetResponse(ctx), errProjectRequired)
			return
		}
		next(ctx)
	})
}

// RequireOwner rejects callers that can not manage their project. Use it on
// every action that changes or consumes queues (create, delete, write, read).
func RequireOwner(next box.H) box.H {
	return RequireProject(func(ctx context.Context) {
		id, _ := holaidentity.FromContext(ctx)
		if !id.IsOwner() {
			holaidentity.WriteError(box.GetResponse(ctx), errNotOwner)
			return
		}
		next(ctx)
	})
}

// ScopeQueuesToProject replaces the queue service in ctx with the view of
// the caller's project, so handlers can only reach that project's queues.
// Must run after InjectQueueService and RequireProject.
func ScopeQueuesToProject(next box.H) box.H {
	return RequireProject(func(ctx context.Context) {
		id, _ := holaidentity.FromContext(ctx)
		next(SetQueueService(ctx, queue.Namespaced(GetQueueService(ctx), id.ProjectId)))
	})
}

// projectId returns the tenant project of the request ("" if none).
func projectId(ctx context.Context) string {
	if id, ok := holaidentity.FromContext(ctx); ok {
		return id.ProjectId
	}
	return ""
}

// Me describes the caller, as seen by this service.
type Me struct {
	Kind      string               `json:"kind"`
	Subject   string               `json:"subject"`
	ProjectId string               `json:"project_id,omitempty"`
	Roles     []string             `json:"roles,omitempty"`
	User      *holaidentity.User   `json:"user,omitempty"`
	APIKey    *holaidentity.APIKey `json:"api_key,omitempty"`
}

func GetMe(ctx context.Context) *Me {
	id, _ := holaidentity.FromContext(ctx)
	return &Me{
		Kind:      id.Kind,
		Subject:   id.Subject,
		ProjectId: id.ProjectId,
		Roles:     id.Roles,
		User:      id.User,
		APIKey:    id.APIKey,
	}
}
