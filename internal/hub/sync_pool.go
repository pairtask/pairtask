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
	// pass begins a walk along the line, and tells of each session whether
	// it may start now, else it stays in line; nil for any.
	pass func() (may func(syncJob) bool)
	// finish gives back a place granted by pass, even if a poll is no
	// longer due when its turn comes. Called from the session goroutine.
	finish func(contact string)
	// rank tells which of those that may start go before the others, up to
	// rankDirect; nil for no difference.
	rank func(syncJob) int
	// left hears how many asked sessions stay in line, before one starts, and
	// how many sessions of any rank above rankNone; nil for nobody.
	left func(asked, ranked int)
	// ranked is that number after the last walk.
	ranked int

	mu      sync.Mutex
	running map[string]bool
}

// Ranks of a session waiting in line.
const (
	rankNone = iota
	rankRoom
	rankDirect
)

// syncJob is one session to run; key names it, so it waits only once.
type syncJob struct {
	key     string
	contact string // whom it is with
	run     func()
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
		j, ok := p.next()
		if p.left != nil {
			p.left(len(p.asked), p.ranked)
		}
		if !ok {
			<-p.slots
			return
		}
		p.start(j)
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

// next takes the session whose turn it is, if one may start.
func (p *syncPool) next() (syncJob, bool) {
	may := func(syncJob) bool { return true }
	if p.pass != nil {
		may = p.pass()
	}
	line, ranks := p.inOrder()
	p.ranked = len(ranks)
	for _, j := range line {
		if may(j) {
			delete(ranks, j.key)
			p.ranked = len(ranks)
			p.asked = slices.DeleteFunc(p.asked, j.same)
			p.due = slices.DeleteFunc(p.due, j.same)
			return j, true
		}
	}
	return syncJob{}, false
}

// inOrder is everything in line, asked sessions before the rest, and those
// of a higher rank before both; ranks holds those above rankNone, by key.
func (p *syncPool) inOrder() (line []syncJob, ranks map[string]int) {
	line, ranks = slices.Concat(p.asked, p.due), map[string]int{}
	if p.rank == nil {
		return line, ranks
	}
	for _, j := range line {
		if rank := p.rank(j); rank > rankNone {
			ranks[j.key] = rank
		}
	}
	slices.SortStableFunc(line, func(a, b syncJob) int { return ranks[b.key] - ranks[a.key] })
	return line, ranks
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
		if p.finish != nil {
			defer p.finish(j.contact)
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
	r.poke()
}

// poke has the worker look at its line again; it never blocks.
func (r *syncRequests) poke() {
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
