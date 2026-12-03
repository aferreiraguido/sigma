package sctp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	ishidawataru_sctp "github.com/ishidawataru/sctp"
	"github.com/rs/zerolog/log"
)

// Config holds SCTP connection configuration
type Config struct {
	LocalIP           string
	LocalPort         int
	RemoteIP          string
	RemotePort        int
	PPID              uint32
	MaxInStreams      uint16
	MaxOutStreams     uint16
	MaxAttempts       uint16
	MaxInitTimeout    time.Duration
	HeartbeatInterval time.Duration
	MultiHomingAddrs  []string
}

// DefaultConfig returns a default SCTP configuration
func DefaultConfig() *Config {
	return &Config{
		LocalPort:         2905,
		RemotePort:        2905,
		PPID:              3, // M3UA
		MaxInStreams:      16,
		MaxOutStreams:     16,
		MaxAttempts:       4,
		MaxInitTimeout:    5 * time.Second,
		HeartbeatInterval: 30 * time.Second,
	}
}

// Association represents an SCTP association with lifecycle management
type Association struct {
	conn       *ishidawataru_sctp.SCTPConn
	config     *Config
	localAddr  *ishidawataru_sctp.SCTPAddr
	remoteAddr *ishidawataru_sctp.SCTPAddr
	mu         sync.RWMutex
	state      State
	closeOnce  sync.Once
	notifyCh   chan Notification
	readWg     sync.WaitGroup
	sndRcvInfo *ishidawataru_sctp.SndRcvInfo
}

// State represents the SCTP association state
type State int

const (
	StateClosed State = iota
	StateConnecting
	StateEstablished
	StateShuttingDown
)

// String returns string representation of State
func (s State) String() string {
	switch s {
	case StateClosed:
		return "CLOSED"
	case StateConnecting:
		return "CONNECTING"
	case StateEstablished:
		return "ESTABLISHED"
	case StateShuttingDown:
		return "SHUTTING_DOWN"
	default:
		return fmt.Sprintf("UNKNOWN(%d)", s)
	}
}

// Notification represents SCTP event notifications
type Notification struct {
	Type     NotificationType
	StreamID uint16
	PPID     uint32
	Data     []byte
	Error    error
	AssocID  uint32
}

// NotificationType represents the type of SCTP notification
type NotificationType int

const (
	NotificationData NotificationType = iota
	NotificationError
	NotificationShutdown
	NotificationRestart
	NotificationSendFailed
)

// NewAssociation creates a new SCTP association
func NewAssociation(config *Config) (*Association, error) {
	if config == nil {
		config = DefaultConfig()
	}

	// Resolve local address
	localIP := config.LocalIP
	if localIP == "" {
		localIP = "0.0.0.0"
	}
	localAddr, err := ishidawataru_sctp.ResolveSCTPAddr("sctp", fmt.Sprintf("%s:%d", localIP, config.LocalPort))
	if err != nil {
		return nil, fmt.Errorf("resolve local addr: %w", err)
	}

	// Resolve remote address
	remoteAddr, err := ishidawataru_sctp.ResolveSCTPAddr("sctp", fmt.Sprintf("%s:%d", config.RemoteIP, config.RemotePort))
	if err != nil {
		return nil, fmt.Errorf("resolve remote addr: %w", err)
	}

	// Create init message options
	initMsg := ishidawataru_sctp.InitMsg{
		NumOstreams:    config.MaxOutStreams,
		MaxInstreams:   config.MaxInStreams,
		MaxAttempts:    config.MaxAttempts,
		MaxInitTimeout: uint16(config.MaxInitTimeout.Milliseconds()),
	}

	// Create SCTP connection with extended options
	conn, err := ishidawataru_sctp.DialSCTPExt("sctp", localAddr, remoteAddr, initMsg)
	if err != nil {
		return nil, fmt.Errorf("dial sctp: %w", err)
	}

	// Set default send parameters (stream and PPID)
	sndRcvInfo := &ishidawataru_sctp.SndRcvInfo{
		Stream: 0,
		PPID:   config.PPID,
	}
	if err := conn.SetDefaultSentParam(sndRcvInfo); err != nil {
		log.Warn().Err(err).Msg("Failed to set default send param")
	}

	// Subscribe to SCTP events
	eventFlags := ishidawataru_sctp.SCTP_EVENT_DATA_IO |
		ishidawataru_sctp.SCTP_EVENT_ASSOCIATION |
		ishidawataru_sctp.SCTP_EVENT_ADDRESS |
		ishidawataru_sctp.SCTP_EVENT_SEND_FAILURE |
		ishidawataru_sctp.SCTP_EVENT_PEER_ERROR |
		ishidawataru_sctp.SCTP_EVENT_SHUTDOWN
	if err := conn.SubscribeEvents(eventFlags); err != nil {
		log.Warn().Err(err).Msg("Failed to subscribe to SCTP events")
	}

	assoc := &Association{
		conn:       conn,
		config:     config,
		localAddr:  localAddr,
		remoteAddr: remoteAddr,
		state:      StateConnecting,
		notifyCh:   make(chan Notification, 100),
		sndRcvInfo: sndRcvInfo,
	}

	// Start reading notifications
	assoc.readWg.Add(1)
	go assoc.readLoop()

	log.Info().
		Str("local", localAddr.String()).
		Str("remote", remoteAddr.String()).
		Msg("SCTP association created")

	return assoc, nil
}

// readLoop reads SCTP notifications and data
func (a *Association) readLoop() {
	defer a.readWg.Done()

	buf := make([]byte, 65536)
	for {
		a.mu.RLock()
		state := a.state
		a.mu.RUnlock()

		if state == StateClosed || state == StateShuttingDown {
			return
		}

		n, info, err := a.conn.SCTPRead(buf)
		if err != nil {
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				continue
			}
			if state != StateClosed {
				a.notifyCh <- Notification{
					Type:  NotificationError,
					Error: err,
				}
			}
			return
		}

		if n > 0 {
			data := make([]byte, n)
			copy(data, buf[:n])
			a.notifyCh <- Notification{
				Type:     NotificationData,
				StreamID: info.Stream,
				PPID:     info.PPID,
				Data:     data,
				AssocID:  0, // Not directly available in this library
			}
		}
	}
}

// Send sends data on the SCTP association
func (a *Association) Send(ctx context.Context, streamID uint16, ppid uint32, data []byte) error {
	a.mu.RLock()
	state := a.state
	conn := a.conn
	sndRcvInfo := a.sndRcvInfo
	a.mu.RUnlock()

	if state != StateEstablished {
		return fmt.Errorf("association not established: %s", state)
	}

	if conn == nil {
		return errors.New("connection is nil")
	}

	// Update send info for this send
	sndRcvInfo.Stream = streamID
	sndRcvInfo.PPID = ppid

	// Send with context
	done := make(chan error, 1)
	go func() {
		_, err := conn.SCTPWrite(data, sndRcvInfo)
		done <- err
	}()

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Notify returns the notification channel
func (a *Association) Notify() <-chan Notification {
	return a.notifyCh
}

// State returns the current association state
func (a *Association) State() State {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.state
}

// SetState updates the association state (called by upper layers)
func (a *Association) SetState(state State) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.state = state
}

// LocalAddr returns the local SCTP address
func (a *Association) LocalAddr() *ishidawataru_sctp.SCTPAddr {
	return a.localAddr
}

// RemoteAddr returns the primary remote SCTP address
func (a *Association) RemoteAddr() *ishidawataru_sctp.SCTPAddr {
	return a.remoteAddr
}

// Close closes the SCTP association gracefully
func (a *Association) Close() error {
	var err error
	a.closeOnce.Do(func() {
		a.mu.Lock()
		a.state = StateShuttingDown
		conn := a.conn
		a.mu.Unlock()

		if conn != nil {
			err = conn.Close()
		}

		a.readWg.Wait()
		close(a.notifyCh)

		a.mu.Lock()
		a.state = StateClosed
		a.mu.Unlock()

		log.Info().Msg("SCTP association closed")
	})
	return err
}

// Listen creates an SCTP listener for incoming associations
func Listen(config *Config) (*Listener, error) {
	if config == nil {
		config = DefaultConfig()
	}

	localIP := config.LocalIP
	if localIP == "" {
		localIP = "0.0.0.0"
	}

	localAddr, err := ishidawataru_sctp.ResolveSCTPAddr("sctp", fmt.Sprintf("%s:%d", localIP, config.LocalPort))
	if err != nil {
		return nil, fmt.Errorf("resolve local addr: %w", err)
	}

	initMsg := ishidawataru_sctp.InitMsg{
		NumOstreams:    config.MaxOutStreams,
		MaxInstreams:   config.MaxInStreams,
		MaxAttempts:    config.MaxAttempts,
		MaxInitTimeout: uint16(config.MaxInitTimeout.Milliseconds()),
	}

	ln, err := ishidawataru_sctp.ListenSCTPExt("sctp", localAddr, initMsg)
	if err != nil {
		return nil, fmt.Errorf("listen sctp: %w", err)
	}

	// Note: SCTPListener doesn't support SubscribeEvents directly
	// Events will be subscribed on accepted connections in acceptLoop

	listener := &Listener{
		ln:       ln,
		config:   config,
		acceptCh: make(chan *Association, 10),
	}

	go listener.acceptLoop()

	log.Info().
		Str("addr", localAddr.String()).
		Msg("SCTP listener started")

	return listener, nil
}

type Listener struct {
	ln        *ishidawataru_sctp.SCTPListener
	config    *Config
	acceptCh  chan *Association
	closeOnce sync.Once
}

func (l *Listener) acceptLoop() {
	for {
		sctpConn, err := l.ln.AcceptSCTP()
		if err != nil {
			select {
			case l.acceptCh <- nil:
			default:
			}
			log.Error().Err(err).Msg("SCTP accept error")
			continue
		}

		// Configure the accepted connection
		sndRcvInfo := &ishidawataru_sctp.SndRcvInfo{
			Stream: 0,
			PPID:   l.config.PPID,
		}
		if err := sctpConn.SetDefaultSentParam(sndRcvInfo); err != nil {
			log.Error().Err(err).Msg("Failed to set default send param on accepted conn")
			sctpConn.Close()
			continue
		}

		eventFlags := ishidawataru_sctp.SCTP_EVENT_DATA_IO |
			ishidawataru_sctp.SCTP_EVENT_ASSOCIATION |
			ishidawataru_sctp.SCTP_EVENT_ADDRESS |
			ishidawataru_sctp.SCTP_EVENT_SEND_FAILURE |
			ishidawataru_sctp.SCTP_EVENT_PEER_ERROR |
			ishidawataru_sctp.SCTP_EVENT_SHUTDOWN
		if err := sctpConn.SubscribeEvents(eventFlags); err != nil {
			log.Error().Err(err).Msg("Failed to subscribe accepted conn to events")
			sctpConn.Close()
			continue
		}

		assoc := &Association{
			conn:       sctpConn,
			config:     l.config,
			state:      StateEstablished,
			notifyCh:   make(chan Notification, 100),
			sndRcvInfo: sndRcvInfo,
		}

		assoc.readWg.Add(1)
		go assoc.readLoop()

		select {
		case l.acceptCh <- assoc:
		default:
			log.Warn().Msg("Accept channel full, dropping connection")
			assoc.Close()
		}
	}
}

// Accept waits for and returns the next incoming association
func (l *Listener) Accept() (*Association, error) {
	assoc := <-l.acceptCh
	if assoc == nil {
		return nil, errors.New("listener closed")
	}
	return assoc, nil
}

// Close closes the listener
func (l *Listener) Close() error {
	l.closeOnce.Do(func() {
		l.ln.Close()
		close(l.acceptCh)
		log.Info().Msg("SCTP listener closed")
	})
	return nil
}

// Addr returns the listener's address
func (l *Listener) Addr() net.Addr {
	return l.ln.Addr()
}
