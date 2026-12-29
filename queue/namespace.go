package queue

import (
	"errors"
	"fmt"
	"strings"
)

// Queues belong to hola.cloud projects. A Service shared by every project
// stores each queue under the key
//
//	<project-id>/<queue-name>
//
// Queue names can not contain NamespaceSeparator, so a key belongs to
// exactly one project (the part before its last separator) and two projects
// can use the same queue name without colliding. Clients only ever see and
// send the queue name.
const NamespaceSeparator = "/"

var ErrInvalidQueueName = errors.New("queue name can not be empty or contain '" + NamespaceSeparator + "'")

// NamespaceKey returns the key of the queue called name owned by project.
func NamespaceKey(project, name string) string {
	return project + NamespaceSeparator + name
}

// Namespaced returns the view of s that contains only the queues of project.
func Namespaced(s Service, project string) Service {
	return &namespacedService{s: s, prefix: project + NamespaceSeparator}
}

type namespacedService struct {
	s      Service
	prefix string
}

// ValidName tells if a queue of a project can have this name.
func ValidName(name string) bool {
	return name != "" && !strings.Contains(name, NamespaceSeparator)
}

func (n *namespacedService) GetQueue(name string) (Queue, error) {
	if !ValidName(name) {
		return nil, fmt.Errorf("queue '%s' %w", name, ErrQueueNotFound)
	}
	q, err := n.s.GetQueue(n.prefix + name)
	if errors.Is(err, ErrQueueNotFound) {
		return nil, fmt.Errorf("queue '%s' %w", name, ErrQueueNotFound)
	}
	return q, err
}

func (n *namespacedService) ListQueues() ([]string, error) {
	all, err := n.s.ListQueues()
	if err != nil {
		return nil, err
	}
	result := []string{}
	for _, key := range all {
		if !strings.HasPrefix(key, n.prefix) {
			continue
		}
		name := key[len(n.prefix):]
		if !ValidName(name) {
			continue // belongs to a project whose id starts with ours
		}
		result = append(result, name)
	}
	return result, nil
}

func (n *namespacedService) CreateQueue(name string) (Queue, error) {
	if !ValidName(name) {
		return nil, ErrInvalidQueueName
	}
	q, err := n.s.CreateQueue(n.prefix + name)
	if errors.Is(err, ErrQueueExists) {
		return nil, fmt.Errorf("queue '%s' %w", name, ErrQueueExists)
	}
	return q, err
}

func (n *namespacedService) DeleteQueue(name string) error {
	if !ValidName(name) {
		return fmt.Errorf("queue '%s' %w", name, ErrQueueNotFound)
	}
	err := n.s.DeleteQueue(n.prefix + name)
	if errors.Is(err, ErrQueueNotFound) {
		return fmt.Errorf("queue '%s' %w", name, ErrQueueNotFound)
	}
	return err
}
