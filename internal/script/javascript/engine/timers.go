package engine

import (
	"context"
	"slices"
	"time"

	"github.com/elsebrowser/else/internal/script/protocol"

	"github.com/hajimehoshi/ekuma"
)

// Only short callbacks run as a page starts, on the same goroutine as the VM.
// Cap both the registrations and the time spent waiting for them. An event
// allows as many again, which the host comes back for when they are due.
// React needs one for each piece of its work.
const maxTimers = 1000
const waitLimit = 50 * time.Millisecond

// Pages often wait a little after they learn the size of an element, in case
// it is still changing.
const resizeLimit = 150 * time.Millisecond

type timer struct {
	id  int
	due time.Time
	fn  ekuma.Value

	realm *realm                      // whose it is
	task  func(context.Context) error // instead of fn, for work of the host

	every time.Duration // for an interval
	later bool          // too long to run before the page is shown
}
type timers struct {
	next    int
	used    int
	since   time.Time     // when the last event was
	until   time.Time     // when timers stop until the next event, once the page has started
	limit   time.Duration // how long a timer can be as the page starts
	slice   time.Time     // when a turn leaves the rest for the next one
	pending []timer
	// ahead is how far a test page's clock has skipped the waits for its timers.
	ahead time.Duration
}

// The most that a test page's clock skips, and how many times it skips to a
// timer that is not yet due. The harness gives up on a test after a minute.
const (
	skipLimit = 65 * time.Second
	maxSkips  = 4000
)

func (q *timers) now() time.Time { return time.Now().Add(q.ahead) }

// nextDue is how long it is until a timer is due, or negative without one.
func (q *timers) nextDue() time.Duration {
	next := time.Duration(-1)
	for _, t := range q.pending {
		if wait := max(0, t.due.Sub(q.now())); next < 0 || wait < next {
			next = wait
		}
	}
	return next
}

// skip moves the clock on to the next timer, however far off, and reports
// whether there was one within the limit.
func (q *timers) skip() bool {
	i := -1
	for j, t := range q.pending {
		if i < 0 || t.due.Before(q.pending[i].due) {
			i = j
		}
	}
	if i < 0 {
		return false
	}
	wait := max(0, q.pending[i].due.Sub(q.now()))
	if q.ahead+wait > skipLimit {
		return false
	}
	q.ahead += wait
	for j := range q.pending {
		if !q.pending[j].due.After(q.now()) {
			q.pending[j].later = false
		}
	}
	return true
}

// extend allows timers for as long after an event.
func (q *timers) extend(life time.Duration) {
	q.since = q.now()
	q.used, q.until = 0, q.since.Add(life)
}

// prolong allows timers for as long from now, up to a limit since the event.
func (q *timers) prolong(life, limit time.Duration) {
	until := q.now().Add(life)
	if last := q.since.Add(limit); until.After(last) {
		until = last
	}
	if until.After(q.until) {
		q.until = until
	}
}

// late is whether a timer should have run at least as long ago.
func (q *timers) late(by time.Duration) bool {
	return slices.ContainsFunc(q.pending, func(t timer) bool { return q.now().Sub(t.due) >= by })
}

// wake is how long it is until a timer is due, or the next frame if a script
// waits for one. It is 0 if there is nothing to wait for.
func (q *timers) wake(frame bool) time.Duration {
	now := q.now()
	var next time.Duration
	if soon := now.Add(time.Second / 60); frame && soon.Before(q.until) {
		next = time.Second / 60
	}
	for _, t := range q.pending {
		if t.due.After(q.until) {
			continue
		}
		if wait := max(time.Millisecond, t.due.Sub(now)); next == 0 || wait < next {
			next = wait
		}
	}
	return next
}

// drop forgets the timers of a worker that has ended.
func (q *timers) drop(r *realm) {
	q.pending = slices.DeleteFunc(q.pending, func(t timer) bool { return t.realm == r })
}

func (q *timers) install(ctx context.Context, r *realm) error {
	vm := r.vm
	schedule := vm.FuncOf("schedule", func(_ context.Context, _ ekuma.Value, a []ekuma.Value) (any, error) {
		if len(a) != 3 || r.closed {
			return nil, nil
		}
		if a[0].IsNull() {
			for i, t := range q.pending {
				if t.id == a[1].Int() && t.realm == r && t.task == nil {
					q.pending = slices.Delete(q.pending, i, i+1)
					break
				}
			}
			return nil, nil
		}
		q.next++
		q.used++
		delay, every := time.Duration(a[1].Int())*time.Millisecond, time.Duration(0)
		if a[2].Bool() {
			// The first call competes with timeouts in registration order.
			// Keep the minimum period for subsequent interval ticks.
			every = max(delay, 4*time.Millisecond)
		}
		if q.used <= maxTimers && len(q.pending) < maxTimers {
			q.pending = append(q.pending, timer{id: q.next, due: q.now().Add(delay), fn: a[0], realm: r, every: every, later: delay > max(waitLimit, q.limit)})
		}
		return q.next, nil
	})
	if ManyPages {
		skipped := vm.FuncOf("timeSkipped", func(context.Context, ekuma.Value, []ekuma.Value) (any, error) {
			return float64(q.ahead.Milliseconds()), nil
		})
		if err := vm.Global().Set(ctx, "timeSkipped", skipped); err != nil {
			return err
		}
	}
	if err := vm.Global().Set(ctx, "schedule", schedule); err != nil {
		return err
	}
	return evaluate(ctx, vm, "timers.js", `((enqueue)=>{
 delete globalThis.schedule;
 const timer=every=>(fn,delay=0,...args)=>{
  if(typeof fn!=="function") throw TypeError("Expected a callback");
  return enqueue(()=>fn.apply(globalThis,args),Math.min(2147483647,Math.max(0,Number(delay)||0)),every);
 };
 const window=globalThis;
 window.setTimeout=timer(false);
 window.setInterval=timer(true);
 window.clearTimeout=window.clearInterval=id=>{enqueue(null,Number(id)||0,false)};
 })(schedule);`)
}

func (q *timers) run(ctx context.Context, f *fetchQueue, fetch protocol.Fetch, report func(error), threw func(context.Context, *realm, error) error) error {
	left := max(waitLimit, q.limit)
	if !q.until.IsZero() {
		left = 0
	}
	for {
		if err := f.drain(ctx, fetch); err != nil {
			return err
		}
		i := -1
		for j, t := range q.pending {
			if t.later && q.until.IsZero() {
				continue
			}
			if i < 0 || t.due.Before(q.pending[i].due) {
				i = j
			}
		}
		if i < 0 {
			return nil
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		t := q.pending[i]
		if !q.until.IsZero() && (t.due.After(q.until) || time.Now().After(q.slice)) {
			return nil
		}
		if wait := t.due.Sub(q.now()); wait > 0 {
			if wait > left {
				return nil
			}
			left -= wait
			if ManyPages {
				q.ahead += wait // nothing is shown while a test page waits
			} else {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(wait):
				}
			}
		}
		if t.every == 0 {
			q.pending = slices.Delete(q.pending, i, i+1)
		}
		var err error
		if t.task != nil {
			err = t.task(ctx)
		} else {
			_, err = t.fn.Invoke(ctx)
		}
		if err != nil {
			if !scriptException(err) {
				return err
			}
			if t.realm.parent != nil || t.realm.shared {
				if err := threw(ctx, t.realm, err); err != nil {
					return err
				}
			} else {
				report(err)
			}
		}
		// The callback can have ended its own interval.
		for j := range q.pending {
			if t.every > 0 && q.pending[j].id == t.id {
				q.pending[j].due = q.now().Add(t.every)
			}
		}
	}
}
