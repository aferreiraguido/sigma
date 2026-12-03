package smpp

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/rs/zerolog/log"
)

// Handler receives SMPP events from the server.
type Handler interface {
	HandleBind(ctx context.Context, session *Session, bind *Bind) error
	HandleSubmit(ctx context.Context, session *Session, submit *SubmitSM) (*Resp, error)
	HandleDeliverResp(ctx context.Context, session *Session, resp *Resp)
}

// HandlerFuncs adapts functions to the Handler interface.
type HandlerFuncs struct {
	Bind        func(context.Context, *Session, *Bind) error
	Submit      func(context.Context, *Session, *SubmitSM) (*Resp, error)
	DeliverResp func(context.Context, *Session, *Resp)
}

// HandleBind implements Handler.
func (h *HandlerFuncs) HandleBind(ctx context.Context, session *Session, bind *Bind) error {
	if h.Bind != nil {
		return h.Bind(ctx, session, bind)
	}
	return nil
}

// HandleSubmit implements Handler.
func (h *HandlerFuncs) HandleSubmit(ctx context.Context, session *Session, submit *SubmitSM) (*Resp, error) {
	if h.Submit != nil {
		return h.Submit(ctx, session, submit)
	}
	return &Resp{}, nil
}

// HandleDeliverResp implements Handler.
func (h *HandlerFuncs) HandleDeliverResp(ctx context.Context, session *Session, resp *Resp) {
	if h.DeliverResp != nil {
		h.DeliverResp(ctx, session, resp)
	}
}

// Session is a bound SMPP client connection.
type Session struct {
	ID         string
	SystemID   string
	SystemType string
	Role       string
	RemoteAddr string

	conn   net.Conn
	mu     sync.Mutex
	seq    atomic.Uint32
	closed atomic.Bool
}

// Send writes a PDU to the session, assigning a sequence number when zero.
func (s *Session) Send(pdu *PDU) error {
	if s.closed.Load() {
		return errors.New("smpp: session closed")
	}
	if pdu.Sequence == 0 {
		pdu.Sequence = s.seq.Add(1)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return Write(s.conn, pdu)
}

// Deliver sends a deliver_sm to the bound client.
func (s *Session) Deliver(deliver *DeliverSM) error {
	return s.Send(&PDU{ID: CmdDeliverSM, Body: deliver})
}

// Close closes the underlying connection.
func (s *Session) Close() {
	if s.closed.Swap(true) {
		return
	}
	_ = s.conn.Close()
}

// ServerConfig configures the SMPP server.
type ServerConfig struct {
	Addr             string
	SystemID         string
	Password         string
	SystemType       string
	InterfaceVersion byte
	EnquireLink      time.Duration
	ReadTimeout      time.Duration
	MaxSessions      int
}

// DefaultServerConfig returns lab-friendly defaults.
func DefaultServerConfig() *ServerConfig {
	return &ServerConfig{
		Addr:             "0.0.0.0:2775",
		InterfaceVersion: InterfaceVersion34,
		EnquireLink:      30 * time.Second,
		ReadTimeout:      120 * time.Second,
		MaxSessions:      1000,
	}
}

// Server is an SMPP 3.4 server (SMSC role).
type Server struct {
	cfg     *ServerConfig
	handler Handler

	mu       sync.RWMutex
	sessions map[string]*Session
	listener net.Listener
}

// NewServer creates an SMPP server.
func NewServer(cfg *ServerConfig, handler Handler) *Server {
	if cfg == nil {
		cfg = DefaultServerConfig()
	}
	if handler == nil {
		handler = &HandlerFuncs{}
	}
	return &Server{cfg: cfg, handler: handler, sessions: make(map[string]*Session)}
}

// ListenAndServe listens until the context is cancelled.
func (s *Server) ListenAndServe(ctx context.Context) error {
	ln, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return fmt.Errorf("smpp: listen %s: %w", s.cfg.Addr, err)
	}
	return s.Serve(ctx, ln)
}

// Serve accepts connections on ln until the context is cancelled.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	s.listener = ln
	go func() {
		<-ctx.Done()
		_ = ln.Close()
		s.mu.Lock()
		for _, session := range s.sessions {
			session.Close()
		}
		s.mu.Unlock()
	}()

	log.Info().Str("addr", ln.Addr().String()).Msg("SMPP server listening")
	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("smpp: accept: %w", err)
		}
		go s.handleConn(ctx, conn)
	}
}

// Addr returns the listener address (useful with port 0 in tests).
func (s *Server) Addr() string {
	if s.listener == nil {
		return s.cfg.Addr
	}
	return s.listener.Addr().String()
}

// Sessions returns a snapshot of bound sessions.
func (s *Server) Sessions() []*Session {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Session, 0, len(s.sessions))
	for _, session := range s.sessions {
		out = append(out, session)
	}
	return out
}

// Deliver sends a deliver_sm to every bound session whose system id matches,
// or to all sessions when systemID is empty.
func (s *Server) Deliver(ctx context.Context, systemID string, deliver *DeliverSM) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var lastErr error
	sent := 0
	for _, session := range s.sessions {
		if systemID != "" && session.SystemID != systemID {
			continue
		}
		if err := session.Deliver(deliver); err != nil {
			lastErr = err
			continue
		}
		sent++
	}
	if sent == 0 && lastErr == nil {
		lastErr = errors.New("smpp: no bound session")
	}
	return lastErr
}

func (s *Server) handleConn(ctx context.Context, conn net.Conn) {
	remote := conn.RemoteAddr().String()
	session := &Session{
		ID:         uuid.NewString(),
		RemoteAddr: remote,
		conn:       conn,
	}
	defer func() {
		session.Close()
		s.removeSession(session.ID)
	}()

	bindPDU, err := Read(conn)
	if err != nil {
		log.Warn().Err(err).Str("remote", remote).Msg("SMPP bind read failed")
		return
	}
	bind, ok := bindPDU.Body.(*Bind)
	if !ok || bindPDU.ID != CmdBindReceiver && bindPDU.ID != CmdBindTransmitter && bindPDU.ID != CmdBindTransceiver {
		_ = Write(conn, &PDU{ID: CmdGenericNack, Status: StatusInvCmdID, Sequence: bindPDU.Sequence})
		return
	}
	if s.cfg.SystemID != "" && bind.SystemID != s.cfg.SystemID {
		_ = Write(conn, &PDU{ID: bindRespID(bindPDU.ID), Status: StatusInvSystemID, Sequence: bindPDU.Sequence})
		return
	}
	if s.cfg.Password != "" && bind.Password != s.cfg.Password {
		_ = Write(conn, &PDU{ID: bindRespID(bindPDU.ID), Status: StatusInvPassword, Sequence: bindPDU.Sequence})
		return
	}

	session.SystemID = bind.SystemID
	session.SystemType = bind.SystemType
	switch bindPDU.ID {
	case CmdBindReceiver:
		session.Role = "receiver"
	case CmdBindTransmitter:
		session.Role = "transmitter"
	default:
		session.Role = "transceiver"
	}
	if err := s.handler.HandleBind(ctx, session, bind); err != nil {
		_ = Write(conn, &PDU{ID: bindRespID(bindPDU.ID), Status: StatusInvBind, Sequence: bindPDU.Sequence})
		return
	}
	if s.cfg.MaxSessions > 0 && s.sessionCount() >= s.cfg.MaxSessions {
		_ = Write(conn, &PDU{ID: bindRespID(bindPDU.ID), Status: StatusThrottled, Sequence: bindPDU.Sequence})
		return
	}

	resp := &BindResp{SystemID: "SIGMA", TLVs: TLVs{{Tag: TagSCInterfaceVersion, Value: []byte{InterfaceVersion34}}}}
	if err := Write(conn, &PDU{ID: bindRespID(bindPDU.ID), Body: resp, Sequence: bindPDU.Sequence}); err != nil {
		return
	}
	s.addSession(session)
	log.Info().Str("system_id", session.SystemID).Str("role", session.Role).Str("remote", remote).Msg("SMPP session bound")

	enquireDone := make(chan struct{})
	defer close(enquireDone)
	if s.cfg.EnquireLink > 0 {
		go s.enquireLoop(session, enquireDone)
	}

	for {
		if s.cfg.ReadTimeout > 0 {
			_ = conn.SetReadDeadline(time.Now().Add(s.cfg.ReadTimeout))
		}
		pdu, err := Read(conn)
		if err != nil {
			if !errors.Is(err, io.EOF) && !errors.Is(err, net.ErrClosed) {
				log.Debug().Err(err).Str("system_id", session.SystemID).Msg("SMPP read ended")
			}
			return
		}
		switch pdu.ID {
		case CmdSubmitSM:
			submit, ok := pdu.Body.(*SubmitSM)
			if !ok {
				_ = Write(conn, &PDU{ID: CmdSubmitSMResp, Status: StatusSysErr, Sequence: pdu.Sequence})
				continue
			}
			answer, err := s.handler.HandleSubmit(ctx, session, submit)
			if err != nil {
				_ = Write(conn, &PDU{ID: CmdSubmitSMResp, Status: StatusSysErr, Sequence: pdu.Sequence})
				continue
			}
			if answer == nil {
				answer = &Resp{}
			}
			if err := Write(conn, &PDU{ID: CmdSubmitSMResp, Body: answer, Sequence: pdu.Sequence}); err != nil {
				return
			}
		case CmdDeliverSMResp:
			if resp, ok := pdu.Body.(*Resp); ok {
				s.handler.HandleDeliverResp(ctx, session, resp)
			}
		case CmdEnquireLink:
			_ = Write(conn, &PDU{ID: CmdEnquireLinkResp, Sequence: pdu.Sequence})
		case CmdUnbind:
			_ = Write(conn, &PDU{ID: CmdUnbindResp, Sequence: pdu.Sequence})
			return
		default:
			_ = Write(conn, &PDU{ID: CmdGenericNack, Status: StatusInvCmdID, Sequence: pdu.Sequence})
		}
	}
}

func (s *Server) enquireLoop(session *Session, done <-chan struct{}) {
	ticker := time.NewTicker(s.cfg.EnquireLink)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			if err := session.Send(&PDU{ID: CmdEnquireLink}); err != nil {
				return
			}
		}
	}
}

func (s *Server) addSession(session *Session) {
	s.mu.Lock()
	s.sessions[session.ID] = session
	s.mu.Unlock()
}

func (s *Server) removeSession(id string) {
	s.mu.Lock()
	delete(s.sessions, id)
	s.mu.Unlock()
}

func (s *Server) sessionCount() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.sessions)
}

func bindRespID(id uint32) uint32 {
	switch id {
	case CmdBindReceiver:
		return CmdBindReceiverResp
	case CmdBindTransmitter:
		return CmdBindTransmitterResp
	default:
		return CmdBindTransceiverResp
	}
}
