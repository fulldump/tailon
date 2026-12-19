package queue

import (
	"errors"
	"sort"
	"testing"

	"github.com/fulldump/biff"
)

func TestNamespaced_IsolatesProjects(t *testing.T) {

	s := NewMemoryService()
	a := Namespaced(s, "project-a")
	b := Namespaced(s, "project-b")
	nested := Namespaced(s, "project-a/x") // project id sharing a prefix

	qa, err := a.CreateQueue("jobs")
	biff.AssertNil(err)
	qb, err := b.CreateQueue("jobs")
	biff.AssertNil(err)
	biff.AssertTrue(qa != qb)
	_, err = nested.CreateQueue("other")
	biff.AssertNil(err)

	_, ok := s.Queues[NamespaceKey("project-a", "jobs")]
	biff.AssertTrue(ok)

	got, err := a.GetQueue("jobs")
	biff.AssertNil(err)
	biff.AssertTrue(got == qa)

	_, err = b.GetQueue("other")
	biff.AssertTrue(errors.Is(err, ErrQueueNotFound))
	biff.AssertEqual(err.Error(), "queue 'other' does not exist")

	list, err := a.ListQueues()
	biff.AssertNil(err)
	biff.AssertEqualJson(list, []string{"jobs"})

	all, _ := s.ListQueues()
	sort.Strings(all)
	biff.AssertEqualJson(all, []string{"project-a/jobs", "project-a/x/other", "project-b/jobs"})

	_, err = a.CreateQueue("jobs")
	biff.AssertTrue(errors.Is(err, ErrQueueExists))

	biff.AssertNil(b.DeleteQueue("jobs"))
	_, err = a.GetQueue("jobs")
	biff.AssertNil(err)
}

func TestNamespaced_RejectsInvalidNames(t *testing.T) {

	s := NewMemoryService()
	a := Namespaced(s, "project-a")

	_, err := a.CreateQueue("x/y")
	biff.AssertTrue(errors.Is(err, ErrInvalidQueueName))
	_, err = a.CreateQueue("")
	biff.AssertTrue(errors.Is(err, ErrInvalidQueueName))

	// a.GetQueue("../b") style tricks can not escape the namespace
	Namespaced(s, "project-b").CreateQueue("jobs")
	_, err = a.GetQueue("x/../../project-b/jobs")
	biff.AssertTrue(errors.Is(err, ErrQueueNotFound))
}
