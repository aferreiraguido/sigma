// Package diameter wires the SIGMA Diameter applications together. It
// provides an application dispatcher, a cross-application session store and
// the shared session state machine.
package diameter

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/rs/zerolog/log"
)

// ApplicationHandler is implemented by every Diameter application package
// (Gx, Gy, Cx, Sh, Swm).
type ApplicationHandler interface {
	HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error)
	HandleAnswer(ctx context.Context, msg *base.Message) error
	GetAppID() uint32
	GetSupportedCommands() []uint32
}

// Firewall is the optional hook used to screen Diameter messages before they
// reach an application handler.
type Firewall interface {
	EvaluateDiameter(ctx context.Context, msg *base.Message) error
}

// Dispatcher routes Diameter messages to application handlers by
// Application-Id.
type Dispatcher struct {
	peer     *base.Peer
	handlers map[uint32]ApplicationHandler
	firewall Firewall
	mu       sync.RWMutex

	requests uint64
	answers  uint64
	unknown  uint64
	rejected uint64
}

// NewDispatcher creates a dispatcher bound to a Diameter peer.
func NewDispatcher(peer *base.Peer) *Dispatcher {
	return &Dispatcher{
		peer:     peer,
		handlers: make(map[uint32]ApplicationHandler),
	}
}

// SetFirewall installs an optional firewall hook.
func (d *Dispatcher) SetFirewall(fw Firewall) { d.firewall = fw }

// Register adds an application handler.
func (d *Dispatcher) Register(handler ApplicationHandler) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.handlers[handler.GetAppID()] = handler
}

// Handler returns the handler for an application id.
func (d *Dispatcher) Handler(appID uint32) (ApplicationHandler, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	h, ok := d.handlers[appID]
	return h, ok
}

// Dispatch routes a single message. Requests produce an answer; answers are
// handed to the application's HandleAnswer method.
func (d *Dispatcher) Dispatch(ctx context.Context, msg *base.Message) (*base.Message, error) {
	if msg == nil {
		return nil, errors.New("diameter: nil message")
	}
	handler, ok := d.Handler(msg.ApplicationID)
	if !ok {
		d.mu.Lock()
		d.unknown++
		d.mu.Unlock()
		if msg.Flags&base.CmdFlagRequest != 0 {
			answer := d.peer.NewAnswer(msg, base.ResultCodeApplicationUnsupported)
			return answer, nil
		}
		return nil, nil
	}

	if msg.Flags&base.CmdFlagRequest != 0 {
		d.mu.Lock()
		d.requests++
		d.mu.Unlock()

		if d.firewall != nil {
			if err := d.firewall.EvaluateDiameter(ctx, msg); err != nil {
				d.mu.Lock()
				d.rejected++
				d.mu.Unlock()
				log.Warn().Err(err).Uint32("app", msg.ApplicationID).Msg("diameter: message rejected by firewall")
				return d.peer.NewAnswer(msg, base.ResultCodeAuthorizationRejected), nil
			}
		}

		answer, err := handler.HandleRequest(ctx, msg)
		if err != nil {
			return nil, err
		}
		return answer, nil
	}

	d.mu.Lock()
	d.answers++
	d.mu.Unlock()
	return nil, handler.HandleAnswer(ctx, msg)
}

// Run consumes messages from the peer until the context is cancelled. It
// returns the first fatal error encountered while reading the peer.
func (d *Dispatcher) Run(ctx context.Context) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case msg, ok := <-d.peer.RecvCh():
			if !ok {
				return errors.New("diameter: peer receive channel closed")
			}
			answer, err := d.Dispatch(ctx, msg)
			if err != nil {
				log.Error().Err(err).Uint32("app", msg.ApplicationID).Msg("diameter: dispatch failed")
				continue
			}
			if answer != nil {
				select {
				case d.peer.SendCh() <- answer:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
		}
	}
}

// Stats is a snapshot of dispatcher counters.
type Stats struct {
	Requests uint64
	Answers  uint64
	Unknown  uint64
	Rejected uint64
}

// Stats returns the current counters.
func (d *Dispatcher) Stats() Stats {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return Stats{Requests: d.requests, Answers: d.answers, Unknown: d.unknown, Rejected: d.rejected}
}

// SessionState is the cross-application Diameter session state.
type SessionState string

const (
	SessionIdle        SessionState = "IDLE"
	SessionActive      SessionState = "ACTIVE"
	SessionTerminating SessionState = "TERMINATING"
	SessionAborted     SessionState = "ABORTED"
)

// Default session TTLs per application (see docs/specs/04).
const (
	SessionTTL    = 300 * time.Second
	GySessionTTL  = 3600 * time.Second
	CxSessionTTL  = 180 * time.Second
	ShSessionTTL  = 3600 * time.Second
	SwmSessionTTL = 86400 * time.Second
)

// Session is a Diameter session shared across applications.
type Session struct {
	SessionID string                    `json:"session_id"`
	AppID     uint32                    `json:"app_id"`
	State     SessionState              `json:"state"`
	PeerHost  string                    `json:"peer_host"`
	PeerRealm string                    `json:"peer_realm"`
	CreatedAt time.Time                 `json:"created_at"`
	ExpiresAt time.Time                 `json:"expires_at"`
	Metadata  map[string]string         `json:"metadata,omitempty"`
	Quotas    map[uint32]*QuotaSnapshot `json:"quotas,omitempty"`
	Vectors   []AuthVector              `json:"vectors,omitempty"`
}

// QuotaSnapshot is the persisted form of a Gy quota grant.
type QuotaSnapshot struct {
	RatingGroup  uint32 `json:"rating_group"`
	TimeQuota    int64  `json:"time_quota"`
	VolumeQuota  uint64 `json:"volume_quota"`
	TimeUsed     int64  `json:"time_used"`
	VolumeUsed   uint64 `json:"volume_used"`
	ValidityUnix int64  `json:"validity_unix,omitempty"`
}

// AuthVector is the persisted form of a Cx authentication vector.
type AuthVector struct {
	Type  string `json:"type"` // EUTRAN, UTRAN, GERAN
	RAND  []byte `json:"rand"`
	XRES  []byte `json:"xres,omitempty"`
	SRES  []byte `json:"sres,omitempty"`
	AUTN  []byte `json:"autn,omitempty"`
	KASME []byte `json:"kasme,omitempty"`
	CK    []byte `json:"ck,omitempty"`
	IK    []byte `json:"ik,omitempty"`
	Kc    []byte `json:"kc,omitempty"`
}

// SessionStore persists Diameter sessions.
type SessionStore interface {
	Put(ctx context.Context, session *Session) error
	Get(ctx context.Context, sessionID string) (*Session, bool, error)
	Delete(ctx context.Context, sessionID string) error
	ListByPeer(ctx context.Context, peerHost string) ([]*Session, error)
	Close() error
}

// MemoryStore is an in-process SessionStore used for tests and single-node
// deployments.
type MemoryStore struct {
	mu       sync.RWMutex
	sessions map[string]*Session
	now      func() time.Time
}

// NewMemoryStore creates an empty in-memory session store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{sessions: make(map[string]*Session), now: time.Now}
}

// Put stores a session.
func (m *MemoryStore) Put(_ context.Context, session *Session) error {
	if session == nil || session.SessionID == "" {
		return errors.New("diameter: invalid session")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	cp := *session
	m.sessions[session.SessionID] = &cp
	return nil
}

// Get retrieves a session. Expired sessions are treated as missing.
func (m *MemoryStore) Get(_ context.Context, sessionID string) (*Session, bool, error) {
	m.mu.RLock()
	s, ok := m.sessions[sessionID]
	m.mu.RUnlock()
	if !ok {
		return nil, false, nil
	}
	if !s.ExpiresAt.IsZero() && m.now().After(s.ExpiresAt) {
		m.mu.Lock()
		delete(m.sessions, sessionID)
		m.mu.Unlock()
		return nil, false, nil
	}
	cp := *s
	return &cp, true, nil
}

// Delete removes a session.
func (m *MemoryStore) Delete(_ context.Context, sessionID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.sessions, sessionID)
	return nil
}

// ListByPeer returns all sessions for a peer.
func (m *MemoryStore) ListByPeer(_ context.Context, peerHost string) ([]*Session, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []*Session
	for _, s := range m.sessions {
		if s.PeerHost == peerHost {
			cp := *s
			out = append(out, &cp)
		}
	}
	return out, nil
}

// Close implements SessionStore.
func (m *MemoryStore) Close() error { return nil }

// TTLForApp returns the recommended session TTL for an application id.
func TTLForApp(appID uint32) time.Duration {
	switch appID {
	case base.AppIDGy:
		return GySessionTTL
	case base.AppIDCx:
		return CxSessionTTL
	case base.AppIDSh:
		return ShSessionTTL
	case base.AppIDSwm:
		return SwmSessionTTL
	default:
		return SessionTTL
	}
}
