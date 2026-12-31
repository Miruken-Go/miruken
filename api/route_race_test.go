package api

import (
	"sync"
	"testing"
)

// Async handlers in one batch route their messages at the same time.
func TestBatchRouterTakesConcurrentMessages(t *testing.T) {
	const count = 200
	router := &batchRouter{}
	var wait sync.WaitGroup
	for range count {
		wait.Go(func() { router.batch(Routed{"message", "queue"}, false) })
	}
	wait.Wait()
	if got := len(router.groups["queue"]); got != count {
		t.Fatalf("batched %d of %d messages", got, count)
	}
}
