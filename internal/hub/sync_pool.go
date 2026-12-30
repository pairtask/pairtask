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
	// posted are the requests made since it was last called; nil for none.
	posted func() []syncJob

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

// ask puts j in line before every session that is only due. fill starts it.
func (p *syncPool) ask(j syncJob) {
	p.due = slices.DeleteFunc(p.due, j.same)
	if !slices.ContainsFunc(p.asked, j.same) {
		p.asked = append(p.asked, j)
	}
}

// add puts j in line, unless it waits or runs already: the session that
// runs records when the next one is due. fill starts it.
func (p *syncPool) add(j syncJob) {
	if !p.has(j) {
		p.due = append(p.due, j)
	}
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

// fill starts waiting sessions while there are free slots. Each free slot
// looks at the requests first, so none posted by then comes after a session
// that is only due.
func (p *syncPool) fill() {
	for take(p.slots) {
		p.collect()
		if len(p.asked)+len(p.due) == 0 {
			<-p.slots
			return
		}
		p.start(p.next())
	}
}

// collect puts the posted requests in line.
func (p *syncPool) collect() {
	if p.posted == nil {
		return
	}
	for _, j := range p.posted() {
		p.ask(j)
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

// syncRequests are the contacts somebody wants a session with, and those
// whose notice is to be tried now, each once, in the order asked for; safe
// from any goroutine.
type syncRequests struct {
	mu       sync.Mutex
	contacts []string
	notices  []string
	wake     chan struct{} // tells the worker there are some
}

// post puts contact on the list and wakes the worker; it never blocks.
func (r *syncRequests) post(contact string) { r.add(&r.contacts, contact) }

// postNotice is post for contact's notice.
func (r *syncRequests) postNotice(contact string) { r.add(&r.notices, contact) }

func (r *syncRequests) add(list *[]string, contact string) {
	r.mu.Lock()
	if !slices.Contains(*list, contact) {
		*list = append(*list, contact)
	}
	r.mu.Unlock()
	select {
	case r.wake <- struct{}{}:
	default: // it is told already, and takes the whole list
	}
}

// take is the list of contacts to sync, which is then empty.
func (r *syncRequests) take() []string { return r.empty(&r.contacts) }

// takeNotices is take for the notices.
func (r *syncRequests) takeNotices() []string { return r.empty(&r.notices) }

func (r *syncRequests) empty(list *[]string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	taken := *list
	*list = nil
	return taken
}
