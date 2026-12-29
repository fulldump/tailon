package api

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sort"
	"sync"
	"time"

	"github.com/fulldump/tailon/projectmove"
	"github.com/fulldump/tailon/queue"
)

// Move of a project to another server, contract v1 (glue2
// docs/project-move.md). A copy has, for each queue in order of name,
//
//	queue/<n>           movedQueue
//	queue/<n>/messages  its messages, see queue.Copy
//
// A message reserved, or being delivered, is copied as pending: as when the
// service restarts, its receipt is not valid any more.
type movedQueue struct {
	Project  string    `json:"project"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	Writes   int64     `json:"writes"`
	Reads    int64     `json:"reads"`
	NextId   uint64    `json:"next_id"`
	Messages int       `json:"messages"`
}

func movedEntry(n int) string { return fmt.Sprintf("queue/%06d", n) }

func projectMove(qs queue.Service) projectmove.Service {
	// One change of a project at a time: a discard must find all of an
	// import that Glue gave up waiting for.
	changing := sync.Map{} // project -> *sync.Mutex
	lock := func(project string) (unlock func()) {
		l, _ := changing.LoadOrStore(project, &sync.Mutex{})
		l.(*sync.Mutex).Lock()
		return l.(*sync.Mutex).Unlock
	}
	return projectmove.Service{
		Name: "queues",
		Export: func(ctx context.Context, project string, w *projectmove.Writer) error {
			return exportProject(ctx, qs, project, w)
		},
		Import: func(ctx context.Context, project string, r *projectmove.Reader) error {
			defer lock(project)()
			return importProject(ctx, qs, project, r)
		},
		Discard: func(ctx context.Context, project string) (map[string]int64, bool, error) {
			defer lock(project)()
			return purgeProject(qs, project)
		},
	}
}

func exportProject(ctx context.Context, qs queue.Service, project string, w *projectmove.Writer) error {
	// Glue lets nobody in, but a client that is still here could take or
	// write a message meanwhile. What they have and did not deliver goes back
	// to its queue when they leave.
	for deadline := time.Now().Add(purgeClientsWait); stopClients(project) > 0; {
		if time.Now().After(deadline) {
			return errors.New("there are clients that do not disconnect")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(10 * time.Millisecond):
		}
	}

	scoped := queue.Namespaced(qs, project)
	names, err := scoped.ListQueues()
	if err != nil {
		return err
	}
	sort.Strings(names)
	for n, name := range names {
		q, err := scoped.GetQueue(name)
		if err != nil {
			return err
		}
		mq, ok := q.(*queue.MemoryQueue)
		if !ok {
			return fmt.Errorf("queue '%s' can not be copied", name)
		}
		c := mq.Copy()
		err = w.Record(movedEntry(n), movedQueue{Project: project, Name: name, Created: c.Created,
			Writes: c.Writes, Reads: c.Reads, NextId: c.NextId, Messages: c.Len()})
		if err == nil {
			err = w.Stream(movedEntry(n)+"/messages", c.Size(), c.NewReader())
		}
		if err != nil {
			return err
		}
		w.Count("queue", 1)
		w.Count("message", int64(c.Len()))
	}
	return nil
}

func importProject(ctx context.Context, qs queue.Service, project string, r *projectmove.Reader) error {
	service, ok := qs.(interface{ NewImport() *queue.Import })
	if !ok {
		return errors.New("these queues can not be imported")
	}
	names, err := queue.Namespaced(qs, project).ListQueues()
	if err != nil {
		return err
	}
	if len(names) > 0 {
		return projectmove.ErrNotEmpty
	}

	im := service.NewImport()
	defer im.Close()
	last := ""
	for n := 0; ; n++ {
		entry, _, err := r.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		q := movedQueue{}
		if entry != movedEntry(n) {
			return fmt.Errorf("unexpected entry %q", entry)
		}
		if err := r.JSON(&q); err != nil {
			return err
		}
		if q.Project != project {
			return fmt.Errorf("%s is of another project", entry)
		}
		if !queue.ValidName(q.Name) || q.Name <= last { // sorted: no name twice
			return fmt.Errorf("%s: invalid name %q", entry, q.Name)
		}
		last = q.Name

		entry, size, err := r.Next()
		if err != nil && err != io.EOF {
			return err
		}
		if entry != movedEntry(n)+"/messages" {
			return fmt.Errorf("queue %q has no messages entry", q.Name)
		}
		c := queue.Copy{Created: q.Created, Writes: q.Writes, Reads: q.Reads, NextId: q.NextId}
		if err := im.Add(queue.NamespaceKey(project, q.Name), c, q.Messages, size, r); err != nil {
			return fmt.Errorf("queue %q: %w", q.Name, err)
		}
	}
	if err := ctx.Err(); err != nil {
		return err // Glue is gone, and takes it as failed
	}
	err = im.Commit(project)
	if errors.Is(err, queue.ErrQueueExists) {
		return projectmove.ErrNotEmpty
	}
	return err
}
