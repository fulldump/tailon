package queue

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestReleasedGoesFirst(t *testing.T) {
	q := NewMemoryQueue()
	q.MaxMessages = 3
	for i := 0; i < 3; i++ {
		q.Write(JSON(fmt.Sprint(i)))
	}
	q.TryTake("reader", 0)
	q.Write(JSON("3"))  // full again
	q.Release("reader") // does not block
	if pending, writes, reads := q.Stats(); pending != 4 || writes != 4 || reads != 0 {
		t.Fatalf("stats: %d %d %d", pending, writes, reads)
	}
	for i := 0; i < 4; i++ {
		if item, _ := q.Read(); string(item) != fmt.Sprint(i) {
			t.Fatalf("got %s, want %d", item, i)
		}
	}
	if item, ok := q.TryTake("", 0); ok {
		t.Fatalf("empty queue: %s", item.Data)
	}
	if pending, _, reads := q.Stats(); pending != 0 || reads != 4 {
		t.Fatalf("stats: %d %d", pending, reads)
	}
}

func TestTakeDoneTakesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q := NewMemoryQueue()
	q.Write(JSON("1"))
	for i := 0; i < 100; i++ { // select chooses at random
		if item, err := q.Take(ctx, "", 0); err == nil {
			t.Fatalf("took %s", item.Data)
		}
	}
}

// Every message arrives once, whatever is given back, also to readers that
// were already waiting.
func TestReleaseWithConcurrentReaders(t *testing.T) {
	const total = 5000
	q := NewMemoryQueue()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		reader := fmt.Sprint(i)
		go func() {
			defer wg.Done()
			for n := 0; ; n++ {
				item, err := q.Take(ctx, reader, 0)
				if err != nil {
					return
				}
				if n%3 == 0 {
					q.Release(reader)
					continue
				}
				q.Done(item)
				mu.Lock()
				seen[string(item.Data)]++
				if len(seen) == total {
					cancel()
				}
				mu.Unlock()
			}
		}()
	}
	for i := 0; i < total; i++ {
		q.Write(JSON(fmt.Sprint(i)))
	}
	wg.Wait()
	if len(seen) != total {
		t.Fatalf("%d messages of %d", len(seen), total)
	}
	for item, n := range seen {
		if n != 1 {
			t.Fatalf("%s arrived %d times", item, n)
		}
	}
	if pending, _, reads := q.Stats(); pending != 0 || reads != total {
		t.Fatalf("stats: %d %d", pending, reads)
	}
}
