package api

// Admin resources contract v1 (glue2 docs/admin-resources.md):
//
//	GET /v1/admin/resources?project=<id>
//
// Lists the queues of a project for platform admins: names and counters
// (pending, written, read, connected clients), never messages.

import (
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/projectmove"
	"github.com/fulldump/tailon/queue"
)

const (
	adminResourcesPath  = "/v1/admin/resources"
	adminResourcesLimit = 1000
)

type adminResource struct {
	Kind    string         `json:"kind"`
	Id      string         `json:"id"`
	Name    string         `json:"name"`
	Created string         `json:"created,omitempty"`
	Status  string         `json:"status"`
	Details map[string]any `json:"details,omitempty"`
}

type adminResourcesResponse struct {
	Service     string           `json:"service"`
	Project     string           `json:"project"`
	Resources   []adminResource  `json:"resources"`
	Totals      map[string]int64 `json:"totals"`
	Truncated   bool             `json:"truncated"`
	GeneratedAt string           `json:"generated_at"`
}

// WithAdminResources serves the admin resources route (and the purge of
// deleted projects, see projectPurgeRoute, and the moves of projects to
// another server, see projectMove) in front of the box
// API, whose /v1 interceptors (RequireProject) would reject a platform
// admin identity, which never carries a tenant project. The route has its
// own authorization, holaidentity.RequirePlatformAdmin: 401 without a valid
// identity, 403 admin_required for anything but a platform admin. Wrap the
// result with the identity verifier (Verifier.Middleware, with audiences).
func WithAdminResources(next http.Handler, qs queue.Service) http.Handler {
	admin := holaidentity.RequirePlatformAdmin(adminResourcesHandler(qs))
	purge := projectPurgeRoute("queues", func(project string) (map[string]int64, bool, error) {
		return purgeProject(qs, project)
	})
	move := projectmove.Handler(projectMove(qs))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == projectPurgePath {
			purge(w, r) // with its own authorization: only Glue
			return
		}
		if strings.HasPrefix(r.URL.Path, projectmove.Prefix) {
			move(w, r) // the same
			return
		}
		if r.URL.Path != adminResourcesPath {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			holaidentity.WriteError(w, holaidentity.Error{
				Status:  http.StatusMethodNotAllowed,
				Code:    "method_not_allowed",
				Message: "method " + r.Method + " is not allowed on this endpoint",
				Hint:    "allowed methods: GET, HEAD",
			})
			return
		}
		admin.ServeHTTP(w, r)
	})
}

// queueConnections counts the clients reading from and writing to each
// queue of project right now.
func queueConnections(project string) (readers, writers map[string]int) {
	readers, writers = map[string]int{}, map[string]int{}
	activeClientsMutex.RLock()
	defer activeClientsMutex.RUnlock()
	for _, c := range activeClients {
		if c.ProjectId != project {
			continue
		}
		if c.mode == "reader" {
			readers[c.Queue]++
		} else {
			writers[c.Queue]++
		}
	}
	return readers, writers
}

func adminResourcesHandler(qs queue.Service) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		project := strings.TrimSpace(r.URL.Query().Get("project"))
		if project == "" {
			holaidentity.WriteError(w, holaidentity.Error{
				Status:  http.StatusBadRequest,
				Code:    "invalid_request",
				Message: "the project query parameter is required",
				Hint:    "GET /v1/admin/resources?project=<project id>",
			})
			return
		}

		out := adminResourcesResponse{
			Service:   "queues",
			Project:   project,
			Resources: []adminResource{},
			Totals:    map[string]int64{"queue": 0},
		}

		// A project id with the namespace separator owns no queues.
		if !strings.Contains(project, queue.NamespaceSeparator) {
			// the same view the tenant API gives the project
			scoped := queue.Namespaced(qs, project)
			names, err := scoped.ListQueues()
			if err != nil {
				holaidentity.WriteError(w, holaidentity.Error{
					Status:  http.StatusInternalServerError,
					Code:    "internal_error",
					Message: "the queues could not be listed",
				})
				return
			}
			sort.Strings(names)
			readers, writers := queueConnections(project)
			for _, name := range names {
				q, err := scoped.GetQueue(name)
				if err != nil {
					continue // deleted meanwhile
				}
				out.Totals["queue"]++
				if len(out.Resources) >= adminResourcesLimit {
					out.Truncated = true
					continue
				}
				res := adminResource{
					Kind:   "queue",
					Id:     name,
					Name:   name,
					Status: "active",
					Details: map[string]any{
						"connections": readers[name] + writers[name],
						"readers":     readers[name],
						"writers":     writers[name],
					},
				}
				if mq, ok := q.(*queue.MemoryQueue); ok {
					pending, written, read := mq.Stats()
					res.Details["pending"] = pending
					res.Details["written"] = written
					res.Details["read"] = read
					if !mq.Created.IsZero() {
						res.Created = mq.Created.UTC().Format(time.RFC3339)
					}
				}
				out.Resources = append(out.Resources, res)
			}
		}

		out.GeneratedAt = time.Now().UTC().Format(time.RFC3339)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_ = json.NewEncoder(w).Encode(out)
		}
	}
}
