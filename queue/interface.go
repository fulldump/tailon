package queue

import (
	"context"
	"encoding/json"
	"time"
)

type JSON = json.RawMessage

type Queue interface {
	Write(JSON) error
	// WriteContext is Write that gives up with ctx's error when ctx is done
	// while the queue is full.
	WriteContext(ctx context.Context, item JSON) error
	// Commit returns when what has been written is safe, as much as the
	// service promises (see NewDiskService).
	Commit() error

	Read() (JSON, error)
	// Take waits for the first message and takes it on behalf of reader. It
	// gives up with ctx's error when ctx is done. The message comes back
	// unless it is settled: with Done or, when ack is not zero, with Ack
	// before that time.
	Take(ctx context.Context, reader string, ack time.Duration) (Message, error)
	// TryTake is Take that does not wait: false when there is nothing to take.
	TryTake(reader string, ack time.Duration) (Message, bool)
	// Done settles a message taken without ack.
	Done(Message)
	// Release gives back what reader has taken and is not settled.
	Release(reader string)

	// Ack settles the messages with these receipts, Nack gives them back.
	// unknown are the receipts that are not valid (any more).
	Ack(receipts []string) (n int, unknown []string, err error)
	Nack(receipts []string) (n int, unknown []string, err error)
}

// Message is a message taken from a queue.
type Message struct {
	Data JSON
	// Receipt and Deliveries (times taken with ack, this one included) are
	// only for messages taken with ack.
	Receipt    string
	Deliveries int

	id uint64
}

type Info struct {
	Name  string
	Queue Queue
}

type Service interface {
	GetQueue(name string) (Queue, error)
	ListQueues() ([]string, error)
	CreateQueue(name string) (Queue, error)
	DeleteQueue(name string) error
}
