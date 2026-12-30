// Package tilequeue schedules tile jobs for a single coordinator.
package tilequeue

import (
	"errors"
	"iter"
	"maps"
	"slices"
	"time"

	"github.com/elsebrowser/else/internal/lib/ipc"
)

const Limit = 32

var ErrBusy = errors.New("tile queue full")

type Job struct {
	queued    time.Time
	Serial    uint64
	Request   ipc.Request
	Cancelled bool
	Wait      time.Duration
	Bytes     int
}

// Only the coordinator mutates the queue. Active jobs stay indexed until their reply is committed.
type Queue struct {
	lanes  [3][]*Job
	active map[int64]*Job
}

func (q *Queue) Add(r ipc.Request) error {
	if r.RequestID <= 0 || q.active[r.RequestID] != nil || r.Priority < 0 || r.Priority >= len(q.lanes) {
		return errors.New("invalid tile request ID or priority")
	}
	if len(q.active) >= Limit {
		return ErrBusy
	}
	if q.active == nil {
		q.active = make(map[int64]*Job)
	}

	j := &Job{queued: time.Now(), Request: r}
	q.active[r.RequestID] = j
	q.lanes[r.Priority] = append(q.lanes[r.Priority], j)
	return nil
}

func (q *Queue) Next() *Job {
	for _, lane := range q.lanes {
		if len(lane) > 0 {
			return lane[0]
		}
	}
	return nil
}

func (q *Queue) Remove(j *Job) bool {
	lane := &q.lanes[j.Request.Priority]
	i := slices.Index(*lane, j)
	if i < 0 {
		return false
	}
	*lane = slices.Delete(*lane, i, i+1)
	return true
}

func (q *Queue) Prioritize(id int64, priority int) {
	j := q.active[id]
	if j == nil || priority < 0 || priority >= len(q.lanes) || priority == j.Request.Priority || !q.Remove(j) {
		return
	}
	j.Request.Priority = priority
	q.lanes[priority] = append(q.lanes[priority], j)
}

// Queued jobs need a synthetic reply. Dispatched jobs already own a reply.
func (q *Queue) Cancel(id int64) bool {
	j := q.active[id]
	if j == nil {
		return false
	}
	j.Cancelled = true
	return q.Remove(j)
}

func (q *Queue) Finish(j *Job) {
	delete(q.active, j.Request.RequestID)
}

func (q *Queue) IDs() iter.Seq[int64] { return maps.Keys(q.active) }
func (q *Queue) Lookup(id int64) *Job { return q.active[id] }

func (j *Job) Dispatched(serial uint64) {
	j.Serial = serial
	j.Wait = time.Since(j.queued)
}
