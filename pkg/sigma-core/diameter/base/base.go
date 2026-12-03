package base

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/rs/zerolog/log"
)

// Diameter Protocol Constants (RFC 6733)
const (
	// Protocol Version
	DiameterVersion = 1

	// Message Length (header only)
	HeaderSize = 20

	// Command Flags
	CmdFlagRequest       = 0x80 // R-bit: Request
	CmdFlagProxiable     = 0x40 // P-bit: Proxiable
	CmdFlagError         = 0x20 // E-bit: Error
	CmdFlagRetransmitted = 0x10 // T-bit: Retransmitted

	// Command Codes (RFC 6733)
	CmdCodeCapabilitiesExchange = 257 // CER/CEA
	CmdCodeDeviceWatchdog       = 280 // DWR/DWA
	CmdCodeDisconnectPeer       = 282 // DPR/DPA
	CmdCodeReAuth               = 258 // RAR/RAA
	CmdCodeSessionTermination   = 275 // STR/STA
	CmdCodeAbortSession         = 274 // ASR/ASA
	CmdCodeAccounting           = 271 // ACR/ACA
	CmdCodeCreditControl        = 272 // CCR/CCA

	// Result Codes
	ResultCodeSuccess                       = 2001
	ResultCodeLimitedSuccess                = 2002
	ResultCodeCommandUnsupported            = 3001
	ResultCodeUnableToComply                = 3002
	ResultCodeInvalidHDRBits                = 3003
	ResultCodeInvalidAVPBits                = 3004
	ResultCodeUnknownPeer                   = 3005
	ResultCodeRealmNotServed                = 3006
	ResultCodeTooBusy                       = 3007
	ResultCodeLoopDetected                  = 3008
	ResultCodeRedirectIndication            = 3009
	ResultCodeApplicationUnsupported        = 3010
	ResultCodeInvalidAVPValue               = 3011
	ResultCodeUnknownSessionId              = 3012
	ResultCodeAuthorizationRejected         = 3013
	ResultCodeAuthenticationRejected        = 3014
	ResultCodeAuthorizationDataUnavailable  = 3015
	ResultCodeMultiRoundAuthRequired        = 3016
	ResultCodeInvalidSessionId              = 3017
	ResultCodeSessionNotFound               = 5002
	ResultCodeAuthorizationChanged          = 5003
	ResultCodeAuthSessionStateNotMaintained = 5004
	ResultCodeEAPMethodNotSupported         = 5005
	ResultCodeEAPKeyNotFound                = 5006
	ResultCodeUserUnknown                   = 5030
	ResultCodeEquipmentUnknown              = 5031
	ResultCodeDiameterErrorUser             = 5010

	// Application IDs
	AppIDBaseAccounting = 3
	AppIDGx             = 16777238 // 3GPP Gx
	AppIDGy             = 16777239 // 3GPP Gy
	AppIDCx             = 16777216 // 3GPP Cx
	AppIDSh             = 16777217 // 3GPP Sh
	AppIDSwm            = 16777252 // 3GPP S13 (historical name)
	AppIDS13            = AppIDSwm // alias: equipment identity check
	AppIDRx             = 16777236 // 3GPP Rx
)

// Message represents a Diameter message
type Message struct {
	Version       uint8
	Length        uint32
	Flags         uint8
	CommandCode   uint32
	ApplicationID uint32
	HopByHopID    uint32
	EndToEndID    uint32
	AVPs          []*avp.AVP
}

// Config holds Diameter base configuration
type Config struct {
	LocalHost        string
	LocalRealm       string
	VendorID         uint32
	ProductName      string
	FirmwareRev      uint32
	ListenAddr       string
	TLSConfig        *tls.Config
	SCTPEnabled      bool
	WatchdogInterval time.Duration
	MaxRetransmits   int
	RetransmitTimer  time.Duration

	// SupportedApps lists the application identifiers advertised in the
	// Capabilities-Exchange-Request. Application identifiers in the 3GPP
	// vendor space (>= 16777216) are advertised inside a
	// Vendor-Specific-Application-Id group with Vendor-Id 10415.
	SupportedApps []uint32
}

// DefaultConfig returns default Diameter configuration
func DefaultConfig() *Config {
	return &Config{
		LocalHost:        "sigma-diameter.example.com",
		LocalRealm:       "example.com",
		VendorID:         0, // No vendor-specific
		ProductName:      "SIGMA Diameter Stack",
		FirmwareRev:      1,
		ListenAddr:       "0.0.0.0:3868",
		WatchdogInterval: 30 * time.Second,
		MaxRetransmits:   3,
		RetransmitTimer:  5 * time.Second,
	}
}

// PeerState represents the state of a Diameter peer connection
type PeerState int

const (
	PeerStateClosed PeerState = iota
	PeerStateConnecting
	PeerStateOpen
	PeerStateClosing
	PeerStateSuspected
)

// Peer represents a Diameter peer connection
type Peer struct {
	conn           net.Conn
	config         *Config
	state          PeerState
	remoteHost     string
	remoteRealm    string
	remoteVendorID uint32
	mu             sync.RWMutex
	ctx            context.Context
	cancel         context.CancelFunc
	wg             sync.WaitGroup

	// Messages and lifecycle
	sendCh   chan *Message
	recvCh   chan *Message
	eventCh  chan PeerEvent
	done     chan struct{}
	stopOnce sync.Once

	// Transaction management
	pendingReqs map[uint32]*PendingRequest
	pendingMu   sync.RWMutex

	// IDs
	hopByHopSeq uint32
	endToEndSeq uint32

	// Capabilities
	supportedApps []uint32
	vendorApps    []*avp.AVP

	// requestHandler, when set, gets the first chance to handle requests.
	// Returning true suppresses the built-in base command handling.
	requestHandler func(*Message) bool
}

// PendingRequest tracks a pending request awaiting answer
type PendingRequest struct {
	Request  *Message
	Response chan *Message
	Timer    *time.Timer
	Retries  int
}

// PeerEvent represents a peer event
type PeerEvent struct {
	Type    PeerEventType
	Peer    *Peer
	Message *Message
	Error   error
}

// PeerEventType represents peer event types
type PeerEventType int

const (
	PeerEventConnected PeerEventType = iota
	PeerEventDisconnected
	PeerEventCERReceived
	PeerEventCEASent
	PeerEventDWRReceived
	PeerEventDWASent
	PeerEventMessageReceived
	PeerEventError
	PeerEventStateChange
)

// NewPeer creates a new Diameter peer
func NewPeer(conn net.Conn, config *Config) *Peer {
	ctx, cancel := context.WithCancel(context.Background())

	p := &Peer{
		conn:        conn,
		config:      config,
		state:       PeerStateConnecting,
		ctx:         ctx,
		cancel:      cancel,
		sendCh:      make(chan *Message, 100),
		recvCh:      make(chan *Message, 100),
		eventCh:     make(chan PeerEvent, 100),
		done:        make(chan struct{}),
		pendingReqs: make(map[uint32]*PendingRequest),
		hopByHopSeq: uint32(time.Now().UnixNano()),
		endToEndSeq: uint32(time.Now().UnixNano() >> 12),
	}

	return p
}

// Start starts the peer message processing loops
func (p *Peer) Start() {
	p.wg.Add(3)
	go p.readLoop()
	go p.writeLoop()
	go p.watchdogLoop()

	// Send CER
	go p.sendCER()
}

// Stop stops the peer
func (p *Peer) Stop() {
	p.stopOnce.Do(func() {
		p.cancel()
		p.wg.Wait()
		_ = p.conn.Close()
		close(p.sendCh)
		close(p.recvCh)
		close(p.eventCh)
		close(p.done)
	})
}

// Done is closed when the peer has stopped.
func (p *Peer) Done() <-chan struct{} { return p.done }

// State returns the peer state
func (p *Peer) State() PeerState {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.state
}

// SetState sets the peer state
func (p *Peer) SetState(state PeerState) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.state = state
}

// SetRequestHandler installs a first-chance request handler. Returning true
// prevents the built-in base command handling.
func (p *Peer) SetRequestHandler(handler func(*Message) bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requestHandler = handler
}

// SendCh returns the send channel
func (p *Peer) SendCh() chan<- *Message {
	return p.sendCh
}

// RecvCh returns the receive channel
func (p *Peer) RecvCh() <-chan *Message {
	return p.recvCh
}

// EventCh returns the event channel
func (p *Peer) EventCh() <-chan PeerEvent {
	return p.eventCh
}

// RemoteHost returns the remote peer's host identity
func (p *Peer) RemoteHost() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.remoteHost
}

// RemoteRealm returns the remote peer's realm
func (p *Peer) RemoteRealm() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.remoteRealm
}

// sendCER sends Capabilities-Exchange-Request. The CER itself is a base
// protocol message (Application-ID 0); the applications served by this peer
// are advertised through Auth-Application-Id (258) or, for 3GPP applications,
// through Vendor-Specific-Application-Id (260) groups.
func (p *Peer) sendCER() {
	msg := p.newMessage(CmdCodeCapabilitiesExchange, 0, true)
	msg.AVPs = []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, p.config.LocalHost, true),
		avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, p.config.LocalRealm, true),
		avp.NewUnsigned32AVP(avp.AVPCodeVendorId, p.config.VendorID, true),
		avp.NewUTF8StringAVP(avp.AVPCodeProductName, p.config.ProductName, true),
		avp.NewUnsigned32AVP(avp.AVPCodeFirmwareRevision, p.config.FirmwareRev, true),
	}
	msg.AVPs = append(msg.AVPs, supportedApplicationAVPs(p.config.SupportedApps)...)

	p.sendMessage(msg)
}

// supportedApplicationAVPs builds the application advertisement AVPs used by
// CER and CEA.
func supportedApplicationAVPs(apps []uint32) []*avp.AVP {
	var out []*avp.AVP
	for _, appID := range apps {
		switch {
		case appID == AppIDBaseAccounting:
			out = append(out, avp.NewUnsigned32AVP(avp.AVPCodeAcctApplicationId, appID, true))
		case appID >= 16777216:
			// 3GPP vendor-specific application.
			out = append(out, avp.NewGroupedAVP(avp.AVPCodeVendorSpecificAppId, []*avp.AVP{
				avp.NewUnsigned32AVP(avp.AVPCodeVendorId, avp.VendorID3GPP, true),
				avp.NewUnsigned32AVP(avp.AVPCodeAuthApplicationId, appID, true),
			}, 0, true))
		default:
			out = append(out, avp.NewUnsigned32AVP(avp.AVPCodeAuthApplicationId, appID, true))
		}
	}
	return out
}

// newMessage creates a new Diameter message with generated IDs
func (p *Peer) newMessage(cmdCode, appID uint32, isRequest bool) *Message {
	p.hopByHopSeq++
	p.endToEndSeq++

	flags := uint8(0)
	if isRequest {
		flags |= CmdFlagRequest
	}

	return &Message{
		Version:       DiameterVersion,
		Flags:         flags,
		CommandCode:   cmdCode,
		ApplicationID: appID,
		HopByHopID:    p.hopByHopSeq,
		EndToEndID:    p.endToEndSeq,
	}
}

// sendMessage sends a Diameter message
func (p *Peer) sendMessage(msg *Message) {
	select {
	case p.sendCh <- msg:
	case <-p.ctx.Done():
	}
}

// readLoop reads messages from the connection
func (p *Peer) readLoop() {
	defer p.wg.Done()

	for {
		select {
		case <-p.ctx.Done():
			return
		default:
			// Read header first
			header := make([]byte, HeaderSize)
			if _, err := io.ReadFull(p.conn, header); err != nil {
				if p.ctx.Err() == nil {
					p.eventCh <- PeerEvent{Type: PeerEventError, Error: fmt.Errorf("read header: %w", err)}
				}
				return
			}

			msg, err := p.decodeMessage(header, p.conn)
			if err != nil {
				p.eventCh <- PeerEvent{Type: PeerEventError, Error: fmt.Errorf("decode message: %w", err)}
				continue
			}

			p.handleMessage(msg)
		}
	}
}

// decodeMessage decodes a Diameter message from the connection
func (p *Peer) decodeMessage(header []byte, r io.Reader) (*Message, error) {
	if len(header) < HeaderSize {
		return nil, errors.New("header too small")
	}

	msg := &Message{
		Version:       header[0],
		Length:        (uint32(header[1]) << 16) | (uint32(header[2]) << 8) | uint32(header[3]),
		Flags:         header[4],
		CommandCode:   (uint32(header[5]) << 16) | (uint32(header[6]) << 8) | uint32(header[7]),
		ApplicationID: binary.BigEndian.Uint32(header[8:12]),
		HopByHopID:    binary.BigEndian.Uint32(header[12:16]),
		EndToEndID:    binary.BigEndian.Uint32(header[16:20]),
	}

	if msg.Version != DiameterVersion {
		return nil, fmt.Errorf("unsupported version: %d", msg.Version)
	}

	// Read AVPs
	avpDataLen := int(msg.Length) - HeaderSize
	if avpDataLen > 0 {
		avpData := make([]byte, avpDataLen)
		if _, err := io.ReadFull(r, avpData); err != nil {
			return nil, fmt.Errorf("read AVPs: %w", err)
		}

		avps, err := p.decodeAVPs(avpData)
		if err != nil {
			return nil, fmt.Errorf("decode AVPs: %w", err)
		}
		msg.AVPs = avps
	}

	return msg, nil
}

// decodeAVPs decodes a sequence of AVPs
func (p *Peer) decodeAVPs(data []byte) ([]*avp.AVP, error) {
	var avps []*avp.AVP
	r := avp.NewBytesReader(data)

	for r.Len() > 0 {
		a, err := avp.Decode(r)
		if err != nil {
			return nil, err
		}
		avps = append(avps, a)
	}

	return avps, nil
}

// handleMessage processes an incoming Diameter message
func (p *Peer) handleMessage(msg *Message) {
	isRequest := (msg.Flags & CmdFlagRequest) != 0

	if isRequest {
		p.handleRequest(msg)
	} else {
		p.handleAnswer(msg)
	}

	p.eventCh <- PeerEvent{Type: PeerEventMessageReceived, Peer: p, Message: msg}
}

// handleRequest handles a Diameter request
func (p *Peer) handleRequest(msg *Message) {
	p.mu.RLock()
	interceptor := p.requestHandler
	p.mu.RUnlock()
	if interceptor != nil && interceptor(msg) {
		return
	}
	switch msg.CommandCode {
	case CmdCodeCapabilitiesExchange:
		p.handleCER(msg)
	case CmdCodeDeviceWatchdog:
		p.handleDWR(msg)
	case CmdCodeDisconnectPeer:
		p.handleDPR(msg)
	case CmdCodeReAuth:
		p.handleRAR(msg)
	case CmdCodeSessionTermination:
		p.handleSTR(msg)
	case CmdCodeAbortSession:
		p.handleASR(msg)
	case CmdCodeAccounting:
		p.handleACR(msg)
	case CmdCodeCreditControl:
		p.handleCCR(msg)
	default:
		log.Warn().Uint32("cmd", msg.CommandCode).Msg("Unknown command code")
		p.sendError(msg, ResultCodeCommandUnsupported, "Command unsupported")
	}
}

// handleAnswer handles a Diameter answer
func (p *Peer) handleAnswer(msg *Message) {
	// Match with pending request
	p.pendingMu.Lock()
	pending, ok := p.pendingReqs[msg.HopByHopID]
	if ok {
		delete(p.pendingReqs, msg.HopByHopID)
	}
	p.pendingMu.Unlock()

	if ok && pending.Response != nil {
		pending.Response <- msg
		if pending.Timer != nil {
			pending.Timer.Stop()
		}
	} else {
		log.Warn().Uint32("hop_by_hop", msg.HopByHopID).Msg("Unexpected answer")
	}
}

// handleCER handles Capabilities-Exchange-Request
func (p *Peer) handleCER(msg *Message) {
	var originHost, originRealm string
	var vendorID uint32

	for _, a := range msg.AVPs {
		switch a.Code {
		case avp.AVPCodeOriginHost:
			originHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			originRealm = a.GetString()
		case avp.AVPCodeVendorId:
			vendorID, _ = a.GetUnsigned32()
		}
	}

	p.mu.Lock()
	p.remoteHost = originHost
	p.remoteRealm = originRealm
	p.remoteVendorID = vendorID
	p.state = PeerStateOpen
	p.mu.Unlock()

	// Send CEA. NewAnswer already contributes Origin-Host, Origin-Realm and
	// Result-Code.
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	answer.AVPs = append(answer.AVPs,
		avp.NewUnsigned32AVP(avp.AVPCodeVendorId, p.config.VendorID, true),
		avp.NewUTF8StringAVP(avp.AVPCodeProductName, p.config.ProductName, true),
		avp.NewUnsigned32AVP(avp.AVPCodeFirmwareRevision, p.config.FirmwareRev, true),
	)
	answer.AVPs = append(answer.AVPs, supportedApplicationAVPs(p.config.SupportedApps)...)

	p.sendMessage(answer)
	p.eventCh <- PeerEvent{Type: PeerEventCEASent, Peer: p, Message: answer}
}

// handleDWR handles Device-Watchdog-Request
func (p *Peer) handleDWR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	answer.AVPs = []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, p.config.LocalHost, true),
		avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, p.config.LocalRealm, true),
	}
	p.sendMessage(answer)
	p.eventCh <- PeerEvent{Type: PeerEventDWASent, Peer: p, Message: answer}
}

// handleDPR handles Disconnect-Peer-Request
func (p *Peer) handleDPR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	p.sendMessage(answer)

	// Close connection after sending DPA
	go func() {
		time.Sleep(100 * time.Millisecond)
		p.Stop()
	}()
}

// handleRAR handles Re-Auth-Request
func (p *Peer) handleRAR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	p.sendMessage(answer)
}

// handleSTR handles Session-Termination-Request
func (p *Peer) handleSTR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	p.sendMessage(answer)
}

// handleASR handles Abort-Session-Request
func (p *Peer) handleASR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	p.sendMessage(answer)
}

// handleACR handles Accounting-Request
func (p *Peer) handleACR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	p.sendMessage(answer)
}

// handleCCR handles Credit-Control-Request
func (p *Peer) handleCCR(msg *Message) {
	answer := p.NewAnswer(msg, ResultCodeSuccess)
	p.sendMessage(answer)
}

// NewRequest creates a new request message with fresh hop-by-hop and
// end-to-end identifiers. The caller is responsible for adding the mandatory
// Session-Id, Origin-Host, Origin-Realm and Destination-Realm AVPs.
func (p *Peer) NewRequest(cmdCode, appID uint32) *Message {
	p.pendingMu.Lock()
	p.hopByHopSeq++
	p.endToEndSeq++
	hbh := p.hopByHopSeq
	e2e := p.endToEndSeq
	p.pendingMu.Unlock()

	return &Message{
		Version:       DiameterVersion,
		Flags:         CmdFlagRequest | CmdFlagProxiable,
		CommandCode:   cmdCode,
		ApplicationID: appID,
		HopByHopID:    hbh,
		EndToEndID:    e2e,
	}
}

// NewAnswer creates an answer message for a request
func (p *Peer) NewAnswer(request *Message, resultCode uint32) *Message {
	flags := request.Flags &^ CmdFlagRequest // Clear request flag
	flags &^= CmdFlagProxiable               // Clear proxiable

	return &Message{
		Version:       DiameterVersion,
		Flags:         flags,
		CommandCode:   request.CommandCode,
		ApplicationID: request.ApplicationID,
		HopByHopID:    request.HopByHopID, // Same as request
		EndToEndID:    request.EndToEndID, // Same as request
		AVPs: []*avp.AVP{
			avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, p.config.LocalHost, true),
			avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, p.config.LocalRealm, true),
			avp.NewUnsigned32AVP(avp.AVPCodeResultCode, resultCode, true),
		},
	}
}

// AppendAVPsUnique appends AVPs to msg, skipping any whose code and vendor id
// are already present. This keeps base AVPs added by NewAnswer (Origin-Host,
// Origin-Realm, Result-Code) from being duplicated by application encoders.
func AppendAVPsUnique(msg *Message, extra ...*avp.AVP) {
	for _, candidate := range extra {
		duplicate := false
		for _, existing := range msg.AVPs {
			if existing.Code == candidate.Code && existing.VendorID == candidate.VendorID {
				duplicate = true
				break
			}
		}
		if !duplicate {
			msg.AVPs = append(msg.AVPs, candidate)
		}
	}
}

// sendError sends an error answer
func (p *Peer) sendError(request *Message, resultCode uint32, errMsg string) {
	answer := p.NewAnswer(request, resultCode)
	if errMsg != "" {
		answer.AVPs = append(answer.AVPs, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, errMsg, false))
	}
	p.sendMessage(answer)
}

// writeLoop writes messages to the connection
func (p *Peer) writeLoop() {
	defer p.wg.Done()

	for {
		select {
		case <-p.ctx.Done():
			return
		case msg := <-p.sendCh:
			if msg == nil {
				return
			}
			p.writeMessage(msg)
		}
	}
}

// writeMessage encodes and writes a Diameter message
func (p *Peer) writeMessage(msg *Message) {
	// Encode AVPs first to calculate length
	var avpBuf []byte
	for _, a := range msg.AVPs {
		aBuf := new(bytes.Buffer)
		if err := a.Encode(aBuf); err != nil {
			log.Error().Err(err).Uint32("code", a.Code).Msg("Failed to encode AVP")
			continue
		}
		avpBuf = append(avpBuf, aBuf.Bytes()...)
	}

	msg.Length = HeaderSize + uint32(len(avpBuf))

	// Write header
	header := make([]byte, HeaderSize)
	header[0] = msg.Version
	header[1] = byte(msg.Length >> 16)
	header[2] = byte(msg.Length >> 8)
	header[3] = byte(msg.Length)
	header[4] = msg.Flags
	header[5] = byte(msg.CommandCode >> 16)
	header[6] = byte(msg.CommandCode >> 8)
	header[7] = byte(msg.CommandCode)
	binary.BigEndian.PutUint32(header[8:12], msg.ApplicationID)
	binary.BigEndian.PutUint32(header[12:16], msg.HopByHopID)
	binary.BigEndian.PutUint32(header[16:20], msg.EndToEndID)

	if _, err := p.conn.Write(header); err != nil {
		p.eventCh <- PeerEvent{Type: PeerEventError, Error: fmt.Errorf("write header: %w", err)}
		return
	}

	if len(avpBuf) > 0 {
		if _, err := p.conn.Write(avpBuf); err != nil {
			p.eventCh <- PeerEvent{Type: PeerEventError, Error: fmt.Errorf("write AVPs: %w", err)}
			return
		}
	}
}

// watchdogLoop sends periodic DWR messages
func (p *Peer) watchdogLoop() {
	defer p.wg.Done()

	ticker := time.NewTicker(p.config.WatchdogInterval)
	defer ticker.Stop()

	for {
		select {
		case <-p.ctx.Done():
			return
		case <-ticker.C:
			if p.State() == PeerStateOpen {
				msg := p.newMessage(CmdCodeDeviceWatchdog, 0, true)
				msg.AVPs = []*avp.AVP{
					avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, p.config.LocalHost, true),
					avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, p.config.LocalRealm, true),
				}
				p.sendMessage(msg)
			}
		}
	}
}

// SendRequest sends a request and waits for answer
func (p *Peer) SendRequest(ctx context.Context, msg *Message, timeout time.Duration) (*Message, error) {
	responseCh := make(chan *Message, 1)

	p.pendingMu.Lock()
	p.pendingReqs[msg.HopByHopID] = &PendingRequest{
		Request:  msg,
		Response: responseCh,
	}
	p.pendingMu.Unlock()

	p.sendMessage(msg)

	select {
	case response := <-responseCh:
		return response, nil
	case <-time.After(timeout):
		p.pendingMu.Lock()
		delete(p.pendingReqs, msg.HopByHopID)
		p.pendingMu.Unlock()
		return nil, errors.New("request timeout")
	case <-ctx.Done():
		p.pendingMu.Lock()
		delete(p.pendingReqs, msg.HopByHopID)
		p.pendingMu.Unlock()
		return nil, ctx.Err()
	}
}

// Listen creates a Diameter listener
func Listen(config *Config) (*Listener, error) {
	var ln net.Listener
	var err error

	if config.TLSConfig != nil {
		ln, err = tls.Listen("tcp", config.ListenAddr, config.TLSConfig)
	} else {
		ln, err = net.Listen("tcp", config.ListenAddr)
	}

	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}

	listener := &Listener{
		ln:       ln,
		config:   config,
		acceptCh: make(chan *Peer, 10),
	}

	go listener.acceptLoop()

	log.Info().Str("addr", config.ListenAddr).Msg("Diameter listener started")

	return listener, nil
}

type Listener struct {
	ln        net.Listener
	config    *Config
	acceptCh  chan *Peer
	closeOnce sync.Once
}

func (l *Listener) acceptLoop() {
	for {
		conn, err := l.ln.Accept()
		if err != nil {
			select {
			case l.acceptCh <- nil:
			default:
			}
			log.Error().Err(err).Msg("Diameter accept error")
			continue
		}

		peer := NewPeer(conn, l.config)
		peer.Start()

		select {
		case l.acceptCh <- peer:
		default:
			log.Warn().Msg("Accept channel full, dropping connection")
			peer.Stop()
		}
	}
}

func (l *Listener) Accept() (*Peer, error) {
	peer := <-l.acceptCh
	if peer == nil {
		return nil, errors.New("listener closed")
	}
	return peer, nil
}

func (l *Listener) Close() error {
	l.closeOnce.Do(func() {
		l.ln.Close()
		close(l.acceptCh)
		log.Info().Msg("Diameter listener closed")
	})
	return nil
}

func (l *Listener) Addr() net.Addr {
	return l.ln.Addr()
}

// Dial connects to a Diameter peer
func Dial(ctx context.Context, addr string, config *Config) (*Peer, error) {
	var conn net.Conn
	var err error

	if config.TLSConfig != nil {
		conn, err = tls.DialWithDialer(&net.Dialer{}, "tcp", addr, config.TLSConfig)
	} else {
		conn, err = net.Dial("tcp", addr)
	}

	if err != nil {
		return nil, fmt.Errorf("dial: %w", err)
	}

	peer := NewPeer(conn, config)
	peer.Start()

	return peer, nil
}
