package tilequeue

import (
	"errors"
	"testing"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

func TestScheduling(t *testing.T) {
	var q Queue
	for i, p := range []int{2, 1, 0, 2, 1, 0} {
		if err := q.Add(ipc.Request{RequestID: int64(i + 1), Priority: p}); err != nil {
			t.Fatal(err)
		}
	}
	q.Prioritize(4, 0)
	q.Prioritize(1, -1)
	if !q.Cancel(2) || q.Cancel(2) || q.Cancel(99) {
		t.Fatal("queued cancellation must reply once")
	}
	q.Finish(q.active[2])
	for _, id := range []int64{3, 6, 4, 5, 1} {
		j := q.Next()
		if j == nil || j.Request.RequestID != id {
			t.Fatalf("expected %d, got %v", id, j)
		}
		q.Remove(j)
		q.Prioritize(id, 1)
		if q.Cancel(id) || !j.Cancelled {
			t.Fatal("running job owns its reply")
		}
		q.Finish(j)
	}
	if q.Next() != nil || len(q.active) != 0 {
		t.Fatal("jobs retained")
	}
}

func TestQueueBounds(t *testing.T) {
	var q Queue
	if q.Add(ipc.Request{RequestID: 1, Priority: 3}) == nil {
		t.Fatal("invalid priority")
	}
	for i := range Limit {
		if err := q.Add(ipc.Request{RequestID: int64(i + 1)}); err != nil {
			t.Fatal(err)
		}
	}
	if !errors.Is(q.Add(ipc.Request{RequestID: 100}), ErrBusy) {
		t.Fatal("queue overflow")
	}
}
