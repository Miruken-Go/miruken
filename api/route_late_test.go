package api

import (
	"testing"
	"time"
)

// A message routed after its batch was sent must not be left waiting forever.
func TestBatchRouterRefusesLateMessages(t *testing.T) {
	router := &batchRouter{}
	if _, _, err := router.CompleteBatch(nil); err != nil {
		t.Fatal(err)
	}
	late := router.batch(Routed{"message", "queue"}, false)
	done := make(chan error, 1)
	go func() { _, err := late.Await(); done <- err }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("expected an error")
		}
	case <-time.After(time.Second):
		t.Fatal("the message is never answered")
	}
}
