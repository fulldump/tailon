package queue

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func writeNumbers(t testing.TB, q Queue, from, to int) {
	t.Helper()
	for i := from; i < to; i++ {
		if err := q.Write(JSON(fmt.Sprint(i))); err != nil {
			t.Fatal(err)
		}
	}
}

func reserve(t testing.TB, q Queue, want string, deliveries int) Message {
	t.Helper()
	message, ok := q.TryTake("reader", time.Hour)
	if !ok || string(message.Data) != want || message.Deliveries != deliveries || message.Receipt == "" {
		t.Fatalf("got %v %+v (%s), want %s delivered %d times", ok, message, message.Data, want, deliveries)
	}
	return message
}

func TestAck(t *testing.T) {
	q, other := NewMemoryQueue(), NewMemoryQueue()
	writeNumbers(t, q, 0, 4)
	writeNumbers(t, other, 0, 4)

	a, b, c := reserve(t, q, "0", 1), reserve(t, q, "1", 1), reserve(t, q, "2", 1)
	if pending, _, reads := q.Stats(); pending != 1 || reads != 3 || q.Reserved() != 3 {
		t.Fatalf("pending %d, reads %d, reserved %d", pending, reads, q.Reserved())
	}

	// receipts of another queue, forged, or of messages read without ack
	reserve(t, other, "0", 1)
	plain, _ := other.TryTake("plain", 0)
	forged := a.Receipt[:len(a.Receipt)-1]
	for _, bad := range []string{a.Receipt, "", "-", "0", "0-", "1-", "1", "x-y", forged} {
		if n, unknown, err := other.Ack([]string{bad}); n != 0 || len(unknown) != 1 || err != nil {
			t.Fatalf("%q: %d %v %v", bad, n, unknown, err)
		}
	}
	other.Done(plain)

	// given back to the front, in their order whatever the one of the nacks
	if n, unknown, _ := q.Nack([]string{c.Receipt, a.Receipt, "x"}); n != 2 || len(unknown) != 1 {
		t.Fatalf("nack: %d %v", n, unknown)
	}
	if n, _, _ := q.Ack([]string{b.Receipt, b.Receipt, a.Receipt}); n != 1 {
		t.Fatalf("ack: %d", n)
	}
	a2 := reserve(t, q, "0", 2)
	if n, _, _ := q.Ack([]string{a.Receipt}); n != 0 {
		t.Fatal("the receipt of a previous delivery is valid")
	}
	reserve(t, q, "2", 2)
	reserve(t, q, "3", 1)
	if n, _, _ := q.Ack([]string{a2.Receipt}); n != 1 || q.Reserved() != 2 {
		t.Fatalf("ack: %d, reserved %d", n, q.Reserved())
	}
	q.Release("another reader")
	if _, ok := q.TryTake("reader", 0); ok {
		t.Fatal("released the messages of another")
	}
	q.Release("reader")
	reserve(t, q, "2", 3)
}

func TestAckExpires(t *testing.T) {
	q := NewMemoryQueue()
	writeNumbers(t, q, 0, 2)
	first, _ := q.TryTake("reader", 30*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if message, _ := q.Take(ctx, "", 0); string(message.Data) != "1" {
		t.Fatalf("got %s", message.Data)
	}
	// this one waits until it expires
	message, err := q.Take(ctx, "reader", time.Hour)
	if err != nil || string(message.Data) != "0" || message.Deliveries != 2 {
		t.Fatalf("got %s %+v %v", message.Data, message, err)
	}
	if n, _, _ := q.Ack([]string{first.Receipt}); n != 0 {
		t.Fatal("acknowledged after its time")
	}
}

// A reader with ack waits while there are too many reserved, and does not
// get in the way of the others.
func TestAckLimit(t *testing.T) {
	q := NewMemoryQueue()
	q.MaxReserved = 1
	writeNumbers(t, q, 0, 2)
	first := reserve(t, q, "0", 1)
	if _, ok := q.TryTake("reader", time.Hour); ok {
		t.Fatal("over the limit")
	}
	got := make(chan Message, 1)
	go func() {
		message, _ := q.Take(context.Background(), "reader", time.Hour)
		got <- message
	}()
	for waiting := 0; waiting == 0; time.Sleep(time.Millisecond) {
		q.mutex.Lock()
		waiting = q.waiters.Len()
		q.mutex.Unlock()
	}
	if message, ok := q.TryTake("", 0); !ok || string(message.Data) != "1" {
		t.Fatalf("without ack: %v %s", ok, message.Data)
	}
	writeNumbers(t, q, 2, 3)
	select {
	case message := <-got:
		t.Fatalf("over the limit: %s", message.Data)
	case <-time.After(20 * time.Millisecond):
	}
	q.Ack([]string{first.Receipt})
	if message := <-got; string(message.Data) != "2" {
		t.Fatalf("got %s", message.Data)
	}
}

// Writes, reads, acks, nacks, expirations, readers that leave and
// compactions at once: every message is acknowledged exactly once.
func TestAckConcurrent(t *testing.T) {
	defer func(d time.Duration) { syncInterval = d }(syncInterval)
	syncInterval = 5 * time.Millisecond
	const total = 20000
	s, dir := openDisk(t, t.TempDir())
	created, _ := s.CreateQueue("jobs")
	q := created.(*MemoryQueue)
	padding := strings.Repeat("x", 500)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var mu sync.Mutex
	acked := map[string]int{}
	var readers, writers sync.WaitGroup
	for i := 0; i < 8; i++ {
		reader := fmt.Sprint(i)
		readers.Add(1)
		go func() {
			defer readers.Done()
			for n := 0; ; n++ {
				ack := time.Minute
				if n%50 == 0 {
					ack = time.Millisecond
				}
				message, err := q.Take(ctx, reader, ack)
				if err != nil {
					return
				}
				switch {
				case n%50 == 0:
					time.Sleep(time.Millisecond) // the ack may arrive or not
				case n%7 == 0:
					q.Nack([]string{message.Receipt})
					continue
				case n%11 == 0:
					q.Release(reader)
					continue
				}
				if n, _, err := q.Ack([]string{message.Receipt}); err != nil {
					t.Error(err)
				} else if n == 1 {
					mu.Lock()
					acked[string(message.Data)]++
					if len(acked) == total {
						cancel()
					}
					mu.Unlock()
				}
			}
		}()
	}
	for w := 0; w < 4; w++ {
		w := w
		writers.Add(1)
		go func() {
			defer writers.Done()
			for i := w; i < total; i += 4 {
				q.Write(JSON(fmt.Sprintf(`"%d %s"`, i, padding)))
			}
			q.Commit()
		}()
	}
	writers.Wait()
	readers.Wait()
	if len(acked) != total {
		t.Fatalf("%d messages of %d", len(acked), total)
	}
	for data, n := range acked {
		if n != 1 {
			t.Fatalf("%.10s acknowledged %d times", data, n)
		}
	}
	if pending, writes, reads := q.Stats(); pending != 0 || q.Reserved() != 0 || writes != total || reads != total {
		t.Fatalf("%d pending, %d reserved, %d writes, %d reads", pending, q.Reserved(), writes, reads)
	}
	_, copied := crash(t, dir)
	if pending, writes, reads := getQueue(t, copied, "jobs").Stats(); pending != 0 || writes != total || reads != total {
		t.Fatalf("in the disk: %d pending, %d writes, %d reads", pending, writes, reads)
	}
}
