package api

import (
	"encoding/json"
	"errors"
	"io"
	"log"
	"mime"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/fulldump/tailon/holaidentity"
	"github.com/fulldump/tailon/queue"
)

// Purge of deleted projects contract v1 (glue2 docs/project-purge.md):
//
//	POST /v1/admin/projects/purge {"project": "<id>"}
//
// Only Glue calls it, for projects deleted more than 30 days ago. It can
// not be undone.

const projectPurgePath = "/v1/admin/projects/purge"

// roleProjectPurge is the role Glue signs only for its purge calls.
const roleProjectPurge = "project-purge"

// validProjectId keeps separators, spaces and empty ids out of every
// storage key and query below.
var validProjectId = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

type projectPurgeResponse struct {
	Service string           `json:"service"`
	Project string           `json:"project"`
	Done    bool             `json:"done"`
	Deleted map[string]int64 `json:"deleted"`
}

// projectPurgeRoute authorizes and validates the calls of the contract and
// runs purge with the project of the token. purge returns what it deleted
// (also when it fails) and whether nothing is left. Mount it only behind a
// verifier that enforces audiences.
func projectPurgeRoute(serviceName string, purge func(project string) (deleted map[string]int64, done bool, err error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		fail := func(status int, code, message string) {
			holaidentity.WriteError(w, holaidentity.Error{Status: status, Code: code, Message: message})
		}

		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			fail(http.StatusMethodNotAllowed, "method_not_allowed", "method "+r.Method+" is not allowed on this endpoint")
			return
		}
		id, ok := holaidentity.FromContext(r.Context())
		if !ok {
			holaidentity.WriteError(w, holaidentity.ErrUnauthenticated)
			return
		}
		if id.Legacy || id.Kind != holaidentity.KindService || id.Subject != "service:glue" || !id.HasRole(roleProjectPurge) {
			fail(http.StatusForbidden, "forbidden", "this endpoint is reserved to Glue")
			return
		}
		if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
			fail(http.StatusUnsupportedMediaType, "json_required", "the body must be application/json")
			return
		}
		input := struct {
			Project string `json:"project"`
		}{}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
		d.DisallowUnknownFields()
		err := d.Decode(&input)
		if err == nil && d.Decode(&struct{}{}) != io.EOF {
			err = errors.New("trailing data")
		}
		if err != nil || !validProjectId.MatchString(input.Project) {
			fail(http.StatusBadRequest, "invalid_body", `the body must be {"project": "<project id>"}`)
			return
		}
		if strings.HasPrefix(strings.ToLower(input.Project), "platform-") {
			fail(http.StatusForbidden, "system_project", "platform projects can not be purged")
			return
		}
		if id.ProjectId != input.Project {
			fail(http.StatusForbidden, "forbidden", "the token was signed for another project")
			return
		}

		deleted, done, err := purge(input.Project)
		if err != nil {
			log.Printf("project purge: project=%s FAILED deleted=%v: %v", input.Project, deleted, err)
			fail(http.StatusInternalServerError, "internal_error", "the project could not be purged completely, repeat the call")
			return
		}
		log.Printf("project purge: project=%s done=%v deleted=%v", input.Project, done, deleted)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(projectPurgeResponse{Service: serviceName, Project: input.Project, Done: done, Deleted: deleted})
	}
}

// purgeClientsWait is how long a call waits for the clients to go.
var purgeClientsWait = 5 * time.Second

// purgeProject deletes the queues of a project with their messages and
// disconnects the clients that were reading from or writing to them.
func purgeProject(qs queue.Service, project string) (deleted map[string]int64, done bool, err error) {
	deleted = map[string]int64{"queue": 0, "message": 0, "client": 0}

	// the same view the tenant API gives the project
	scoped := queue.Namespaced(qs, project)
	names, err := scoped.ListQueues()
	if err != nil {
		return deleted, false, err
	}
	for _, name := range names {
		q, err := scoped.GetQueue(name)
		if err == nil {
			err = scoped.DeleteQueue(name)
		}
		if errors.Is(err, queue.ErrQueueNotFound) {
			continue // deleted meanwhile
		}
		if err != nil {
			return deleted, false, err
		}
		deleted["queue"]++
		if mq, ok := q.(*queue.MemoryQueue); ok {
			pending, _, _ := mq.Stats()
			deleted["message"] += int64(pending + mq.Reserved())
		}
	}

	// A client keeps its queue in memory, even deleted, until it goes.
	connected := stopClients(project)
	deleted["client"] = int64(connected)
	for deadline := time.Now().Add(purgeClientsWait); connected > 0; connected = stopClients(project) {
		if time.Now().After(deadline) {
			return deleted, false, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
	return deleted, true, nil
}

// stopClients asks the connected clients of the project to finish and
// returns how many there are.
func stopClients(project string) int {
	activeClientsMutex.Lock()
	defer activeClientsMutex.Unlock()
	n := 0
	for _, c := range activeClients {
		if c.ProjectId == project {
			c.stop()
			n++
		}
	}
	return n
}
