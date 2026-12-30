package hub

import (
	"slices"
	"sync"
)

// syncPool is the message worker's sessions: as many at once as it has
// slots, and the rest waiting in line (#796). Only the worker's loop calls
// it; a session that ends says so on freed.
type syncPool struct {
	slots chan struct{}
	freed chan struct{}
	wg    sync.WaitGroup
	// asked are the waiting sessions somebody wants now, due those whose
	// time has come. Asked ones go first, each line in its own order.
	asked, due []syncJob

	mu      sync.Mutex
	running map[string]bool
}

// syncJob is one session to run; key names it, so it waits only once.
type syncJob struct {
	key string
	run func()
}

func newSyncPool() *syncPool {
	return &syncPool{running: map[string]bool{}, slots: make(chan struct{}, messageSyncs), freed: make(chan struct{}, 1)}
}

// ask runs j before every session that is only due.
func (p *syncPool) ask(j syncJob) {
	p.due = slices.DeleteFunc(p.due, j.same)
	if !slices.ContainsFunc(p.asked, j.same) {
		p.asked = append(p.asked, j)
	}
	p.fill()
}

// add runs j when its turn comes, unless it waits or runs already: the
// session that runs records when the next one is due.
func (p *syncPool) add(j syncJob) {
	if !p.has(j) {
		p.due = append(p.due, j)
	}
	p.fill()
}

func (p *syncPool) has(j syncJob) bool {
	if slices.ContainsFunc(p.asked, j.same) || slices.ContainsFunc(p.due, j.same) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.running[j.key]
}

func (j syncJob) same(other syncJob) bool { return j.key == other.key }

// fill starts waiting sessions while there are free slots.
func (p *syncPool) fill() {
	for len(p.asked)+len(p.due) > 0 && take(p.slots) {
		p.start(p.next())
	}
}

// next takes the session whose turn it is; one must be waiting.
func (p *syncPool) next() syncJob {
	line := &p.asked
	if len(p.asked) == 0 {
		line = &p.due
	}
	j := (*line)[0]
	*line = slices.Delete(*line, 0, 1)
	return j
}

func (p *syncPool) start(j syncJob) {
	p.mu.Lock()
	first := !p.running[j.key] // an asked one may meet its own session still running
	p.running[j.key] = true
	p.mu.Unlock()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer p.release()
		if first {
			defer p.ended(j)
		}
		j.run()
	}()
}

func (p *syncPool) ended(j syncJob) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.running, j.key)
}

// release frees a slot and has the loop fill it.
func (p *syncPool) release() {
	<-p.slots
	select {
	case p.freed <- struct{}{}:
	default:
	}
}

func take(slots chan struct{}) bool {
	select {
	case slots <- struct{}{}:
		return true
	default:
		return false
	}
}
