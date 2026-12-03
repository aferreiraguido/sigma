package smpp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog/log"
)

// ClientConfig configures an SMPP client (ESME role).
type ClientConfig struct {
	Addr             string
	SystemID         string
	Password         string
	SystemType       string
	InterfaceVersion byte
	EnquireLink      time.Duration
	RequestTimeout   time.Duration
	DialTimeout      time.Duration
	BindMode         string // transceiver (default), transmitter or receiver
}

// Client is a minimal SMPP 3.4 ESME client.
type Client struct {
	cfg  ClientConfig
	conn net.Conn

	seq     atomic.Uint32
	writeMu sync.Mutex

	mu      sync.Mutex
	pending map[uint32]chan *PDU

	deliverMu     sync.RWMutex
	deliverFunc   func(*DeliverSM)
	deliverRespFn func(*Resp)

	closed atomic.Bool
	done   chan struct{}
}

// Dial connects and binds an SMPP session.
func Dial(ctx context.Context, cfg ClientConfig) (*Client, error) {
	if cfg.Addr == "" {
		return nil, errors.New("smpp: missing address")
	}
	if cfg.InterfaceVersion == 0 {
		cfg.InterfaceVersion = InterfaceVersion34
	}
	if cfg.DialTimeout <= 0 {
		cfg.DialTimeout = 10 * time.Second
	}
	if cfg.RequestTimeout <= 0 {
		cfg.RequestTimeout = 10 * time.Second
	}
	dialer := &net.Dialer{Timeout: cfg.DialTimeout}
	conn, err := dialer.DialContext(ctx, "tcp", cfg.Addr)
	if err != nil {
		return nil, fmt.Errorf("smpp: dial %s: %w", cfg.Addr, err)
	}
	c := &Client{
		cfg:     cfg,
		conn:    conn,
		pending: make(map[uint32]chan *PDU),
		done:    make(chan struct{}),
	}
	commandID := uint32(CmdBindTransceiver)
	switch cfg.BindMode {
	case "transmitter":
		commandID = uint32(CmdBindTransmitter)
	case "receiver":
		commandID = uint32(CmdBindReceiver)
	}
	seq := c.nextSeq()
	bind := &Bind{
		SystemID:         cfg.SystemID,
		Password:         cfg.Password,
		SystemType:       cfg.SystemType,
		InterfaceVersion: cfg.InterfaceVersion,
		TLVs:             TLVs{{Tag: TagSCInterfaceVersion, Value: []byte{InterfaceVersion34}}},
	}
	if err := Write(conn, &PDU{ID: commandID, Sequence: seq, Body: bind}); err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("smpp: send bind: %w", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(cfg.RequestTimeout))
	resp, err := Read(conn)
	if err != nil {
		_ = conn.Close()
		return nil, fmt.Errorf("smpp: read bind response: %w", err)
	}
	_ = conn.SetReadDeadline(time.Time{})
	if resp.Status != StatusOK {
		_ = conn.Close()
		return nil, fmt.Errorf("smpp: bind rejected: status 0x%08x", resp.Status)
	}
	go c.readLoop()
	if cfg.EnquireLink > 0 {
		go c.enquireLoop()
	}
	log.Info().Str("addr", cfg.Addr).Str("system_id", cfg.SystemID).Msg("SMPP client bound")
	return c, nil
}

func (c *Client) nextSeq() uint32 {
	return c.seq.Add(1)
}

// OnDeliver registers the deliver_sm callback.
func (c *Client) OnDeliver(fn func(*DeliverSM)) {
	c.deliverMu.Lock()
	c.deliverFunc = fn
	c.deliverMu.Unlock()
}

// OnDeliverResp registers the deliver_sm_resp callback.
func (c *Client) OnDeliverResp(fn func(*Resp)) {
	c.deliverMu.Lock()
	c.deliverRespFn = fn
	c.deliverMu.Unlock()
}

// Submit sends a submit_sm and waits for the response.
func (c *Client) Submit(ctx context.Context, submit *SubmitSM) (*Resp, error) {
	if c.closed.Load() {
		return nil, errors.New("smpp: client closed")
	}
	seq := c.nextSeq()
	ch := make(chan *PDU, 1)
	c.mu.Lock()
	c.pending[seq] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, seq)
		c.mu.Unlock()
	}()

	c.writeMu.Lock()
	err := Write(c.conn, &PDU{ID: CmdSubmitSM, Sequence: seq, Body: submit})
	c.writeMu.Unlock()
	if err != nil {
		return nil, fmt.Errorf("smpp: send submit: %w", err)
	}
	timeout := c.cfg.RequestTimeout
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return nil, fmt.Errorf("smpp: submit timeout after %s", timeout)
	case <-c.done:
		return nil, errors.New("smpp: connection closed")
	case pdu := <-ch:
		if pdu.Status != StatusOK {
			return nil, StatusError(pdu.Status)
		}
		if resp, ok := pdu.Body.(*Resp); ok {
			return resp, nil
		}
		return &Resp{}, nil
	}
}

// SendDeliver sends a deliver_sm without waiting for its response.
func (c *Client) SendDeliver(deliver *DeliverSM) error {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	return Write(c.conn, &PDU{ID: CmdDeliverSM, Sequence: c.nextSeq(), Body: deliver})
}

func (c *Client) readLoop() {
	defer close(c.done)
	for {
		pdu, err := Read(c.conn)
		if err != nil {
			c.failPending(err)
			return
		}
		switch pdu.ID {
		case CmdSubmitSMResp:
			c.route(pdu)
		case CmdDeliverSM:
			deliver, ok := pdu.Body.(*DeliverSM)
			if !ok {
				continue
			}
			c.deliverMu.RLock()
			fn := c.deliverFunc
			c.deliverMu.RUnlock()
			if fn != nil {
				fn(deliver)
			}
			c.writeMu.Lock()
			_ = Write(c.conn, &PDU{ID: CmdDeliverSMResp, Sequence: pdu.Sequence, Body: &Resp{MessageID: ""}})
			c.writeMu.Unlock()
		case CmdDeliverSMResp:
			c.deliverMu.RLock()
			fn := c.deliverRespFn
			c.deliverMu.RUnlock()
			if resp, ok := pdu.Body.(*Resp); ok && fn != nil {
				fn(resp)
			}
		case CmdEnquireLink:
			c.writeMu.Lock()
			_ = Write(c.conn, &PDU{ID: CmdEnquireLinkResp, Sequence: pdu.Sequence})
			c.writeMu.Unlock()
		case CmdUnbind:
			c.writeMu.Lock()
			_ = Write(c.conn, &PDU{ID: CmdUnbindResp, Sequence: pdu.Sequence})
			c.writeMu.Unlock()
			return
		default:
			if pdu.Sequence != 0 {
				c.route(pdu)
			}
		}
	}
}

func (c *Client) route(pdu *PDU) {
	c.mu.Lock()
	ch, ok := c.pending[pdu.Sequence]
	c.mu.Unlock()
	if ok {
		select {
		case ch <- pdu:
		default:
		}
	}
}

func (c *Client) failPending(err error) {
	c.mu.Lock()
	pending := c.pending
	c.pending = make(map[uint32]chan *PDU)
	c.mu.Unlock()
	for _, ch := range pending {
		select {
		case ch <- &PDU{Status: StatusSysErr, Body: &Resp{}}:
		default:
		}
	}
	_ = err
}

func (c *Client) enquireLoop() {
	ticker := time.NewTicker(c.cfg.EnquireLink)
	defer ticker.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-ticker.C:
			c.writeMu.Lock()
			err := Write(c.conn, &PDU{ID: CmdEnquireLink, Sequence: c.nextSeq()})
			c.writeMu.Unlock()
			if err != nil {
				return
			}
		}
	}
}

// Close sends unbind and closes the connection.
func (c *Client) Close() error {
	if c.closed.Swap(true) {
		return nil
	}
	c.writeMu.Lock()
	_ = Write(c.conn, &PDU{ID: CmdUnbind, Sequence: c.nextSeq()})
	c.writeMu.Unlock()
	_ = c.conn.Close()
	select {
	case <-c.done:
	case <-time.After(2 * time.Second):
	}
	return nil
}
