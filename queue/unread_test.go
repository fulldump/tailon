package queue

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"
)

func TestUnreadGoesFirst(t *testing.T) {
	q := &MemoryQueue{Queue: make(chan JSON, 3), wakeup: make(chan struct{}, 1)}
	for i := 0; i < 3; i++ {
		q.Write(JSON(fmt.Sprint(i)))
	}
	first, _ := q.Read()
	q.Write(JSON("3")) // full again
	q.Unread(first)    // does not block
	if pending, writes, reads := q.Stats(); pending != 4 || writes != 4 || reads != 0 {
		t.Fatalf("stats: %d %d %d", pending, writes, reads)
	}
	for i := 0; i < 4; i++ {
		if item, _ := q.Read(); string(item) != fmt.Sprint(i) {
			t.Fatalf("got %s, want %d", item, i)
		}
	}
	if item, ok := q.TryRead(); ok {
		t.Fatalf("empty queue: %s", item)
	}
	if pending, _, reads := q.Stats(); pending != 0 || reads != 4 {
		t.Fatalf("stats: %d %d", pending, reads)
	}
}

func TestReadContextDoneTakesNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	q := NewMemoryQueue()
	q.Write(JSON("1"))
	for i := 0; i < 100; i++ { // select chooses at random
		if item, err := q.ReadContext(ctx); err == nil {
			t.Fatalf("took %s", item)
		}
	}
}

// Every message arrives once, whatever is given back, also to readers that
// were already waiting.
func TestUnreadWithConcurrentReaders(t *testing.T) {
	const total = 5000
	q := NewMemoryQueue()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var mu sync.Mutex
	seen := map[string]int{}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; ; n++ {
				item, err := q.ReadContext(ctx)
				if err != nil {
					return
				}
				if n%3 == 0 {
					q.Unread(item)
					continue
				}
				mu.Lock()
				seen[string(item)]++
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
