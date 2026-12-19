package api

import (
	"io"
	"log"
	"net/http"
	"testing"

	"github.com/fulldump/tailon/queue"
)

// Regression: creating an existing queue answered 500 (the error reached
// PrettyErrorInterceptor as an unexpected error).
func TestCreateExistingQueueIsConflict(t *testing.T) {
	h := newIdentityHarness(t)
	// Same interceptors as cmd/tailon.
	b := Build("test version", "", queue.NewMemoryService())
	b.WithInterceptors(AccessLog(log.New(io.Discard, "", 0)), RecoverFromPanic, PrettyErrorInterceptor)
	h.glue.next = h.glue.verifier.Middleware(b)

	a := userIdentity("project-a")
	other := userIdentity("project-b")
	h.expect(h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "create jobs")

	rec := h.do(&a, "POST", "/v1/queues", `{"name":"jobs"}`)
	h.expect(rec, http.StatusConflict, "create jobs again")
	if code := errorCode(t, rec); code != "queue_exists" {
		t.Fatalf("expected queue_exists, got %q (body: %s)", code, rec.Body.String())
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected JSON error, got Content-Type %q", ct)
	}

	// the conflict is per project
	h.expect(h.do(&other, "POST", "/v1/queues", `{"name":"jobs"}`), http.StatusCreated, "other project creates jobs")

	rec = h.do(&a, "POST", "/v1/queues", `{"name":"x/y"}`)
	h.expect(rec, http.StatusBadRequest, "invalid name")
	if code := errorCode(t, rec); code != "invalid_queue_name" {
		t.Fatalf("expected invalid_queue_name, got %q (body: %s)", code, rec.Body.String())
	}

	// the existing queue is untouched
	h.expect(h.do(&a, "POST", "/v1/queues/jobs:write", `{"n":1}`), http.StatusNoContent, "write jobs")
}
