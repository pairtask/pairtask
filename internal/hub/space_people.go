package hub

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/pairtask/pairtask/internal/buildinfo"
	"github.com/pairtask/pairtask/internal/protocol"
	"github.com/pairtask/pairtask/internal/space"
	"github.com/pairtask/pairtask/pairbook"
)

// Status in Pairbook v1 spaces: a heartbeat every presenceEvery while this
// workspace is in a space, the agents the operator lists there, and who
// this workspace may see. Listing advertises an agent; who may message it
// is still the contact sharing.

func init() {
	spaceOps[protocol.SpaceOpMapShare] = (*Hub).mapShare
	spaceOps[protocol.SpaceOpMapUnshare] = (*Hub).mapUnshare
	spaceOps[protocol.SpaceOpMapPeople] = (*Hub).mapPeople
	// Reading who is in a space changes nothing, so it never waits for, or
	// holds off, a change to that space: the window, the menu and a
	// polling client all read it, and one slow read used to refuse the
	// others as "another change … is still running" (desktop#57).
	spaceReads[protocol.SpaceOpMapPeople] = true
}

const (
	presenceEvery  = time.Minute
	noStatusPause  = time.Hour // a Pairbook without status is asked again after this
	maxSpaceAgents = 32
)

// statusless remembers Pairbooks that keep no status, so they aren't asked
// every minute.
type statusless struct {
	mu    sync.Mutex
	until map[string]time.Time
}

func (s *statusless) skip(base string, now time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.until[base])
}

func (s *statusless) note(base string, err error, now time.Time) {
	if !errors.Is(err, space.ErrNoStatus) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.until == nil {
		s.until = map[string]time.Time{}
	}
	s.until[base] = now.Add(noStatusPause)
}

// statuser is pin's Pairbook's status calls, unless it is known to keep
// none.
func (h *Hub) statuser(pin space.Pin) (space.Statuser, bool) {
	if h.noStatus.skip(pin.Base, h.authority.now()) {
		return nil, false
	}
	dir, err := h.mapDirectory(pin.Base)
	if err != nil {
		return nil, false
	}
	st, ok := dir.(space.Statuser)
	return st, ok
}

// presencePass sends a heartbeat for every space whose map binds this
// workspace.
func (h *Hub) presencePass(ctx context.Context) {
	if h.paused.Load() {
		return // paused: no heartbeat, so its Pairbooks show it offline (#492)
	}
	pins, err := h.store.SpacePins(ctx)
	if err != nil {
		return
	}
	for _, pin := range pins {
		if !h.boundHere(pin.Space) {
			continue
		}
		if st, ok := h.statuser(pin); ok {
			h.noStatus.note(pin.Base, h.heartbeat(ctx, pin, st), h.authority.now())
			h.fetchStatus(ctx, pin, st)
		}
	}
}

// SetAppVersion names the Desktop app this broker ships in, for its
// heartbeats; call it before Run.
func (h *Hub) SetAppVersion(v string) { h.appVersion = v }

// heartbeat tells pin's Pairbook this workspace is online, with its
// version and the map it holds; when the Pairbook asks for a proof (to
// carry this workspace over to an account-based map), it answers at once.
func (h *Hub) heartbeat(ctx context.Context, pin space.Pin, st space.Statuser) error {
	p, ok := st.(space.Presencer)
	if !ok {
		return st.Heartbeat(ctx, pin)
	}
	presence := space.Presence{ClientVersion: space.ClientVersion(), Build: buildinfo.BuildBeside(), OS: buildinfo.OS(), AppVersion: h.appVersion}
	if own, err := h.ownName(ctx); err == nil && !own.IsZero() {
		presence.NameRecord = &own
	}
	if mark, kept := h.keptMark(ctx, pin.Space); kept {
		presence.Mark = &space.MarkView{Version: mark.Version, Digest: hex.EncodeToString(mark.Digest[:])}
	}
	reply, err := p.Presence(ctx, pin, presence)
	if err != nil || reply.Prove == "" {
		return err
	}
	proof, err := h.carryProof(pin, reply.Prove)
	if err != nil {
		h.log.Info("space carryover proof not given", "space", pin.Space, "err", err)
		return nil
	}
	presence.Proof = &proof
	_, err = p.Presence(ctx, pin, presence)
	return err
}

// carryProof is this workspace's proof over the Pairbook's carryover
// challenge (16 bytes, lowercase hex).
func (h *Hub) carryProof(pin space.Pin, challenge string) (pairbook.SignedOrgProof, error) {
	nonce, ok := parseChallenge(challenge)
	if !ok {
		return pairbook.SignedOrgProof{}, errors.New("malformed carryover challenge")
	}
	dir, err := h.mapDirectory(pin.Base)
	if err != nil {
		return pairbook.SignedOrgProof{}, err
	}
	prover, ok := dir.(space.OrgProver)
	if !ok {
		return pairbook.SignedOrgProof{}, errors.New("no workspace proofs with this directory")
	}
	return prover.OrgProof(pin, nonce)
}

// parseChallenge reads 16 bytes in lowercase hex, exactly.
func parseChallenge(s string) ([16]byte, bool) {
	var nonce [16]byte
	if len(s) != 2*len(nonce) {
		return nonce, false
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nonce, false
	}
	copy(nonce[:], b)
	return nonce, hex.EncodeToString(b) == s
}

// publishAllAgents sends each bound space its listed agents.
func (h *Hub) publishAllAgents(ctx context.Context) {
	pins, err := h.store.SpacePins(ctx)
	if err != nil {
		return
	}
	for _, pin := range pins {
		if h.boundHere(pin.Space) {
			_ = h.publishAgents(ctx, pin)
		}
	}
}

// publishAgents sends pin's space the agents listed there, with their roles,
// and this machine's default readers apart. One publish per space runs at a
// time, and each reads what it sends only once it runs, so a slow earlier
// one can't land after a later one and bring back a reader that already
// left; another space's publish never waits for it.
func (h *Hub) publishAgents(ctx context.Context, pin space.Pin) error {
	defer h.readers.publishSlot(pin.Space)()
	st, ok := h.statuser(pin)
	if !ok {
		return space.ErrNoStatus
	}
	agents, err := h.listedAgents(ctx, pin.Space)
	if err != nil {
		return err
	}
	err = st.PublishAgents(ctx, pin, agents, h.defaultReaders())
	h.noStatus.note(pin.Base, err, h.authority.now())
	return err
}

func (h *Hub) listedAgents(ctx context.Context, id string) ([]space.Agent, error) {
	names, err := h.store.SpaceShares(ctx, id)
	if err != nil {
		return nil, err
	}
	roles, err := h.store.AgentRoles(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]space.Agent, 0, len(names))
	for _, n := range names {
		out = append(out, space.Agent{Name: n, Role: roles[n]})
	}
	return out, nil
}

// mapShare lists an agent in a space and sends the list at once.
func (h *Hub) mapShare(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	return h.shareStep(ctx, r, true)
}

// mapUnshare stops listing an agent in a space.
func (h *Hub) mapUnshare(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	return h.shareStep(ctx, r, false)
}

func (h *Hub) shareStep(ctx context.Context, r protocol.SpaceRequest, share bool) (spaceStep, *routingError) {
	if !pairbook.ValidName(r.Agent) {
		return spaceStep{}, spaceRefusal("name the agent to list")
	}
	pin, rerr := h.pinFor(ctx, r.Space)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	return spaceStep{space: pin.Space, job: func(net, local context.Context) (*protocol.SpaceResult, error) {
		if err := h.changeShare(local, pin.Space, r.Agent, share); err != nil {
			return nil, err
		}
		shares, err := h.store.SpaceShares(local, pin.Space)
		if err != nil {
			return nil, err
		}
		if h.boundHere(pin.Space) {
			_ = h.publishAgents(net, pin) // a failure is retried by the next refresh
		}
		return &protocol.SpaceResult{Shares: shares}, nil
	}}, nil
}

func (h *Hub) changeShare(ctx context.Context, id, agent string, share bool) error {
	if !share {
		return h.store.UnshareInSpace(ctx, id, agent)
	}
	shares, err := h.store.SpaceShares(ctx, id)
	if err != nil {
		return err
	}
	if len(shares) >= maxSpaceAgents && !slices.Contains(shares, agent) {
		return errors.New("at most 32 agents can be listed in a space")
	}
	return h.store.ShareInSpace(ctx, id, agent, h.authority.now())
}

var errNotInSpace = errors.New("this workspace isn't in the space now: no current map binds it")

// mapPeople is who this workspace may see in a space: itself and the
// workspaces its current map grants it, by person, with their status. A
// Pairbook that keeps no status gives the signed map's view, status
// unknown, and so does one whose status is partial; any other refusal (a
// 403 above all) is the answer.
func (h *Hub) mapPeople(ctx context.Context, r protocol.SpaceRequest) (spaceStep, *routingError) {
	pin, rerr := h.pinFor(ctx, r.Space)
	if rerr != nil {
		return spaceStep{}, rerr
	}
	return spaceStep{space: pin.Space, job: func(net, local context.Context) (*protocol.SpaceResult, error) {
		shown, err := h.visible(pin.Space)
		if err != nil {
			return nil, err
		}
		people, known, err := h.remotePeople(net, pin)
		if err != nil {
			return nil, err
		}
		if !known || !h.listsSelf(people) {
			return h.mapOnlyPeople(local, pin.Space, shown)
		}
		h.keepStatusNames(local, pin.Space, statusNames{people, shown})
		rows, err := h.spacePeopleReach(local, h.namedIn(local, pin.Space, peopleView(people, shown)))
		if err != nil {
			return nil, err
		}
		return &protocol.SpaceResult{People: rows, StatusKnown: true, SpaceName: h.rosterLabel(net, local, pin)}, nil
	}}, nil
}

// visible is this workspace and the workspaces its current map grants it.
func (h *Hub) visible(id string) (map[string]bool, error) {
	v, ok := h.SpaceAuthority(id)
	ep, err := h.PairingEndpoint()
	if !ok || err != nil {
		return nil, errNotInSpace
	}
	me := ep.Identity.Fingerprint()
	if _, bound := v.BoundTo(me); !bound {
		return nil, errNotInSpace
	}
	peers, err := v.Peers(me, h.authority.now())
	if err != nil {
		return nil, errNotInSpace
	}
	shown := map[string]bool{me: true}
	for _, p := range peers {
		shown[p.Workspace] = true
	}
	return shown, nil
}

// remotePeople is the Pairbook's status; known is false only when it keeps
// none.
func (h *Hub) remotePeople(ctx context.Context, pin space.Pin) ([]space.PersonStatus, bool, error) {
	st, ok := h.statuser(pin)
	if !ok {
		return nil, false, nil
	}
	people, err := st.Status(ctx, pin)
	h.noStatus.note(pin.Base, err, h.authority.now())
	if errors.Is(err, space.ErrNoStatus) {
		return nil, false, nil
	}
	return people, err == nil, err
}

// mapOnlyPeople is the stored map's people with the workspaces shown
// admits, status unknown.
func (h *Hub) mapOnlyPeople(ctx context.Context, id string, shown map[string]bool) (*protocol.SpaceResult, error) {
	m, _, found, err := h.store.SpaceMap(ctx, id)
	if err != nil || !found {
		return nil, errors.Join(err, errNotInSpace)
	}
	bound := map[string][]space.WorkspaceStatus{} // by person selector: org people share no lineage
	for _, b := range m.Bindings {
		if who, ok := b.Selector(); ok {
			bound[who] = append(bound[who], space.WorkspaceStatus{Workspace: b.Workspace()})
		}
	}
	people := make([]space.PersonStatus, 0, len(m.People))
	for _, p := range m.People {
		who := p.Selector()
		people = append(people, space.PersonStatus{Person: who, Name: p.Name, Role: p.Role, Workspaces: bound[who]})
	}
	return &protocol.SpaceResult{People: h.namedIn(ctx, id, peopleView(people, shown))}, nil
}

// peopleView is people with only the workspaces shown admits; a person
// left with none is left out.
func peopleView(people []space.PersonStatus, shown map[string]bool) []protocol.SpacePerson {
	out := make([]protocol.SpacePerson, 0, len(people))
	for _, p := range people {
		v := protocol.SpacePerson{Person: p.Person, Name: p.Name, Role: p.Role}
		for _, w := range p.Workspaces {
			if shown[w.Workspace] {
				v.Workspaces = append(v.Workspaces, workspaceView(w))
			}
		}
		if len(v.Workspaces) > 0 {
			out = append(out, v)
		}
	}
	return out
}

func workspaceView(w space.WorkspaceStatus) protocol.SpaceWorkspace {
	v := protocol.SpaceWorkspace{Workspace: w.Workspace, Online: w.Online, LastSeen: w.LastSeen}
	for _, a := range w.Agents {
		v.Agents = append(v.Agents, protocol.SpaceAgent{Name: a.Name, Role: a.Role, Summary: a.Summary})
	}
	for _, r := range w.Readers {
		v.Readers = append(v.Readers, protocol.SpaceReader{Name: r.Name, State: r.State})
	}
	return v
}
