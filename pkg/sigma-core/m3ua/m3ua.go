package m3ua

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/sctp"
	"github.com/rs/zerolog/log"
)

// M3UA Protocol Constants (RFC 4666)
const (
	// Protocol Version
	Version = 1

	// Message Classes
	MsgClassManagement = 0x00
	MsgClassTransfer   = 0x01
	MsgClassSSNM       = 0x02 // Signaling Network Management
	MsgClassASPSM      = 0x03 // ASP State Maintenance
	MsgClassASPTM      = 0x04 // ASP Traffic Maintenance
	MsgClassRKM        = 0x09 // Routing Key Management

	// Management Message Types
	MgmtTypeError  = 0x00
	MgmtTypeNotify = 0x01

	// Transfer Message Types
	TransferTypeData = 0x01 // MTP-TRANSFER

	// SSNM Message Types
	SSNMTypeDUNA = 0x01 // Destination Unavailable
	SSNMTypeDAVA = 0x02 // Destination Available
	SSNMTypeDAUD = 0x03 // Destination Audit

	// ASP State Maintenance Message Types
	ASPSMTypeUP      = 0x01 // ASP Up
	ASPSMTypeDown    = 0x02 // ASP Down
	ASPSMTypeBeat    = 0x03 // Heartbeat
	ASPSMTypeUpAck   = 0x04 // ASP Up Ack
	ASPSMTypeDownAck = 0x05 // ASP Down Ack
	ASPSMTypeBeatAck = 0x06 // Heartbeat Ack

	// ASP Traffic Maintenance Message Types
	ASPTMTypeActive      = 0x01 // ASP Active
	ASPTMTypeInactive    = 0x02 // ASP Inactive
	ASPTMTypeActiveAck   = 0x03 // ASP Active Ack
	ASPTMTypeInactiveAck = 0x04 // ASP Inactive Ack

	// Routing Key Management Message Types
	RKMTypeRegReq   = 0x01 // Registration Request
	RKMTypeRegRsp   = 0x02 // Registration Response
	RKMTypeDeregReq = 0x03 // Deregistration Request
	RKMTypeDeregRsp = 0x04 // Deregistration Response

	// Parameter Tags
	ParamTagInfoString           = 0x0004
	ParamTagRoutingContext       = 0x0006
	ParamTagDiagnosticInfo       = 0x0007
	ParamTagHeartbeatData        = 0x0009
	ParamTagTrafficMode          = 0x000B
	ParamTagErrorCode            = 0x000C
	ParamTagStatus               = 0x000D
	ParamTagASPIdentifier        = 0x0011
	ParamTagAffectedPC           = 0x0012
	ParamTagCorrelationID        = 0x0013
	ParamTagRegistrationResult   = 0x0014
	ParamTagDeregistrationResult = 0x0015
	ParamTagRegistrationStatus   = 0x0016
	ParamTagDeregistrationStatus = 0x0017

	// Traffic Modes
	TrafficModeOverride  = 1
	TrafficModeLoadshare = 2
	TrafficModeBroadcast = 3

	// Error Codes
	ErrorCodeInvalidVersion       = 0x01
	ErrorCodeInvalidNetworkApp    = 0x02
	ErrorCodeUnsupportedMsgClass  = 0x03
	ErrorCodeUnsupportedMsgType   = 0x04
	ErrorCodeUnexpectedMsg        = 0x05
	ErrorCodeInvalidStreamID      = 0x06
	ErrorCodeRefusedMgmtBlocked   = 0x07
	ErrorCodeInvalidASPID         = 0x08
	ErrorCodeInvalidParams        = 0x09
	ErrorCodeUnsupportedTraffic   = 0x0A
	ErrorCodeRestrictedNewTraffic = 0x0B

	// Status Values
	StatusASPActive   = 0x01
	StatusASPInactive = 0x02
	StatusASPDown     = 0x03

	// Header Size
	HeaderSize = 8
)

// Message represents an M3UA message
type Message struct {
	Version      uint8
	MessageClass uint8
	MessageType  uint8
	Payload      []byte
	Parameters   []Parameter
}

// Parameter represents an M3UA parameter (TLV)
type Parameter struct {
	Tag   uint16
	Value []byte
}

// Config holds M3UA configuration
type Config struct {
	ASPID             string
	OPC               uint32 // Own Point Code
	DPC               uint32 // Destination Point Code
	RoutingContext    uint32
	TrafficMode       uint8
	HeartbeatInterval time.Duration
	HeartbeatTimeout  time.Duration
	ASPUpTimeout      time.Duration
	ASPActiveTimeout  time.Duration
}

// DefaultConfig returns default M3UA configuration
func DefaultConfig() *Config {
	return &Config{
		ASPID:             "sgw-asp-1",
		OPC:               2,
		DPC:               1,
		RoutingContext:    100,
		TrafficMode:       TrafficModeOverride,
		HeartbeatInterval: 30 * time.Second,
		HeartbeatTimeout:  90 * time.Second,
		ASPUpTimeout:      10 * time.Second,
		ASPActiveTimeout:  10 * time.Second,
	}
}

// ASPState represents the ASP state machine state
type ASPState int

const (
	ASPStateDown ASPState = iota
	ASPStateUp
	ASPStateActive
	ASPStateInactive
)

// String returns string representation of ASPState
func (s ASPState) String() string {
	switch s {
	case ASPStateDown:
		return "DOWN"
	case ASPStateUp:
		return "UP"
	case ASPStateActive:
		return "ACTIVE"
	case ASPStateInactive:
		return "INACTIVE"
	default:
		return "UNKNOWN"
	}
}

// M3UA handles M3UA protocol over SCTP
type M3UA struct {
	config    *Config
	sctpAssoc *sctp.Association
	state     ASPState
	mu        sync.RWMutex
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup

	// Channels
	sendCh  chan *Message
	recvCh  chan *Message
	eventCh chan Event

	// Heartbeat
	hbTicker   *time.Ticker
	hbSeq      uint32
	lastHBRecv time.Time
}

// Event represents an M3UA event
type Event struct {
	Type    EventType
	Message *Message
	Error   error
}

// EventType represents the type of M3UA event
type EventType int

const (
	EventStateChange EventType = iota
	EventDataReceived
	EventError
	EventHeartbeatTimeout
)

// NewM3UA creates a new M3UA instance
func NewM3UA(config *Config, sctpAssoc *sctp.Association) *M3UA {
	if config == nil {
		config = DefaultConfig()
	}

	ctx, cancel := context.WithCancel(context.Background())

	m := &M3UA{
		config:    config,
		sctpAssoc: sctpAssoc,
		state:     ASPStateDown,
		ctx:       ctx,
		cancel:    cancel,
		sendCh:    make(chan *Message, 100),
		recvCh:    make(chan *Message, 100),
		eventCh:   make(chan Event, 100),
	}

	return m
}

// Start starts the M3UA state machine
func (m *M3UA) Start() error {
	m.wg.Add(3)
	go m.readLoop()
	go m.writeLoop()
	go m.heartbeatLoop()

	// Send ASP Up
	if err := m.sendASPUp(); err != nil {
		return fmt.Errorf("send asp up: %w", err)
	}

	log.Info().Str("asp_id", m.config.ASPID).Msg("M3UA started")
	return nil
}

// Stop stops the M3UA state machine
func (m *M3UA) Stop() error {
	m.cancel()
	m.wg.Wait()

	if m.hbTicker != nil {
		m.hbTicker.Stop()
	}

	// Send ASP Down
	if m.state != ASPStateDown {
		m.sendASPDown()
	}

	close(m.sendCh)
	close(m.recvCh)
	close(m.eventCh)

	log.Info().Str("asp_id", m.config.ASPID).Msg("M3UA stopped")
	return nil
}

// State returns the current ASP state
func (m *M3UA) State() ASPState {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.state
}

// SendCh returns the send channel
func (m *M3UA) SendCh() chan<- *Message {
	return m.sendCh
}

// RecvCh returns the receive channel
func (m *M3UA) RecvCh() <-chan *Message {
	return m.recvCh
}

// EventCh returns the event channel
func (m *M3UA) EventCh() <-chan Event {
	return m.eventCh
}

// readLoop reads messages from SCTP
func (m *M3UA) readLoop() {
	defer m.wg.Done()

	for {
		select {
		case <-m.ctx.Done():
			return
		case notif := <-m.sctpAssoc.Notify():
			m.handleNotification(notif)
		}
	}
}

// handleNotification processes SCTP notifications
func (m *M3UA) handleNotification(notif sctp.Notification) {
	switch notif.Type {
	case sctp.NotificationData:
		msg, err := m.decodeMessage(notif.Data)
		if err != nil {
			m.eventCh <- Event{Type: EventError, Error: fmt.Errorf("decode message: %w", err)}
			return
		}
		m.handleMessage(msg)
	case sctp.NotificationError:
		m.eventCh <- Event{Type: EventError, Error: notif.Error}
	case sctp.NotificationShutdown:
		m.mu.Lock()
		m.state = ASPStateDown
		m.mu.Unlock()
		m.eventCh <- Event{Type: EventStateChange}
	}
}

// handleMessage processes decoded M3UA messages
func (m *M3UA) handleMessage(msg *Message) {
	switch msg.MessageClass {
	case MsgClassManagement:
		m.handleManagement(msg)
	case MsgClassASPSM:
		m.handleASPSM(msg)
	case MsgClassASPTM:
		m.handleASPTM(msg)
	case MsgClassTransfer:
		m.handleTransfer(msg)
	case MsgClassSSNM:
		m.handleSSNM(msg)
	case MsgClassRKM:
		m.handleRKM(msg)
	default:
		log.Warn().Uint8("class", msg.MessageClass).Uint8("type", msg.MessageType).Msg("Unknown M3UA message class")
		m.sendError(ErrorCodeUnsupportedMsgClass, "Unsupported message class")
	}
}

// handleManagement handles Management messages
func (m *M3UA) handleManagement(msg *Message) {
	switch msg.MessageType {
	case MgmtTypeError:
		m.handleError(msg)
	case MgmtTypeNotify:
		m.handleNotify(msg)
	default:
		m.sendError(ErrorCodeUnsupportedMsgType, "Unsupported management message type")
	}
}

// handleError handles Error messages
func (m *M3UA) handleError(msg *Message) {
	for _, param := range msg.Parameters {
		if param.Tag == ParamTagErrorCode && len(param.Value) >= 4 {
			code := binary.BigEndian.Uint32(param.Value)
			log.Error().Uint32("error_code", code).Msg("Received M3UA Error")
		}
		if param.Tag == ParamTagDiagnosticInfo {
			log.Error().Bytes("diag_info", param.Value).Msg("Error Diagnostic Info")
		}
	}
}

// handleNotify handles Notify messages
func (m *M3UA) handleNotify(msg *Message) {
	for _, param := range msg.Parameters {
		if param.Tag == ParamTagStatus && len(param.Value) >= 4 {
			status := binary.BigEndian.Uint32(param.Value)
			log.Info().Uint32("status", status).Msg("Received M3UA Notify")
		}
	}
}

// handleASPSM handles ASP State Maintenance messages
func (m *M3UA) handleASPSM(msg *Message) {
	switch msg.MessageType {
	case ASPSMTypeUpAck:
		m.handleASPUpAck(msg)
	case ASPSMTypeDownAck:
		m.handleASPDownAck(msg)
	case ASPSMTypeBeat:
		m.handleHeartbeat(msg)
	case ASPSMTypeBeatAck:
		m.handleHeartbeatAck(msg)
	default:
		m.sendError(ErrorCodeUnsupportedMsgType, "Unsupported ASP State Maintenance message type")
	}
}

// handleASPUpAck handles ASP Up Ack
func (m *M3UA) handleASPUpAck(msg *Message) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state == ASPStateUp {
		// Check status parameter
		for _, param := range msg.Parameters {
			if param.Tag == ParamTagStatus && len(param.Value) >= 4 {
				status := binary.BigEndian.Uint32(param.Value)
				if status == StatusASPActive {
					m.state = ASPStateActive
					log.Info().Str("asp_id", m.config.ASPID).Msg("ASP Active (from Up Ack)")
					m.eventCh <- Event{Type: EventStateChange}
					// Send ASP Active to start traffic
					go m.sendASPActive()
				}
			}
		}
	}
}

// handleASPDownAck handles ASP Down Ack
func (m *M3UA) handleASPDownAck(msg *Message) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.state = ASPStateDown
	log.Info().Str("asp_id", m.config.ASPID).Msg("ASP Down")
	m.eventCh <- Event{Type: EventStateChange}
}

// handleHeartbeat handles Heartbeat
func (m *M3UA) handleHeartbeat(msg *Message) {
	m.sendHeartbeatAck(msg)
}

// handleHeartbeatAck handles Heartbeat Ack
func (m *M3UA) handleHeartbeatAck(msg *Message) {
	m.mu.Lock()
	m.lastHBRecv = time.Now()
	m.mu.Unlock()
}

// handleASPTM handles ASP Traffic Maintenance messages
func (m *M3UA) handleASPTM(msg *Message) {
	switch msg.MessageType {
	case ASPTMTypeActiveAck:
		m.handleASPActiveAck(msg)
	case ASPTMTypeInactiveAck:
		m.handleASPInactiveAck(msg)
	default:
		m.sendError(ErrorCodeUnsupportedMsgType, "Unsupported ASP Traffic Maintenance message type")
	}
}

// handleASPActiveAck handles ASP Active Ack
func (m *M3UA) handleASPActiveAck(msg *Message) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.state == ASPStateUp || m.state == ASPStateInactive {
		for _, param := range msg.Parameters {
			if param.Tag == ParamTagStatus && len(param.Value) >= 4 {
				status := binary.BigEndian.Uint32(param.Value)
				if status == StatusASPActive {
					m.state = ASPStateActive
					log.Info().Str("asp_id", m.config.ASPID).Msg("ASP Active")
					m.eventCh <- Event{Type: EventStateChange}
				}
			}
		}
	}
}

// handleASPInactiveAck handles ASP Inactive Ack
func (m *M3UA) handleASPInactiveAck(msg *Message) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.state = ASPStateInactive
	log.Info().Str("asp_id", m.config.ASPID).Msg("ASP Inactive")
	m.eventCh <- Event{Type: EventStateChange}
}

// handleTransfer handles Transfer messages (MTP-TRANSFER)
func (m *M3UA) handleTransfer(msg *Message) {
	if msg.MessageType == TransferTypeData {
		m.recvCh <- msg
		m.eventCh <- Event{Type: EventDataReceived, Message: msg}
	}
}

// handleSSNM handles SSNM messages
func (m *M3UA) handleSSNM(msg *Message) {
	log.Debug().Uint8("type", msg.MessageType).Msg("Received SSNM message")
	// Handle DUNA, DAVA, DAUD if needed
}

// handleRKM handles Routing Key Management messages
func (m *M3UA) handleRKM(msg *Message) {
	log.Debug().Uint8("type", msg.MessageType).Msg("Received RKM message")
}

// writeLoop writes messages to SCTP
func (m *M3UA) writeLoop() {
	defer m.wg.Done()

	for {
		select {
		case <-m.ctx.Done():
			return
		case msg := <-m.sendCh:
			if msg == nil {
				return
			}
			data, err := m.encodeMessage(msg)
			if err != nil {
				m.eventCh <- Event{Type: EventError, Error: fmt.Errorf("encode message: %w", err)}
				continue
			}
			// Send on stream 0, PPID 3 (M3UA)
			if err := m.sctpAssoc.Send(m.ctx, 0, 3, data); err != nil {
				m.eventCh <- Event{Type: EventError, Error: fmt.Errorf("send message: %w", err)}
			}
		}
	}
}

// heartbeatLoop sends periodic heartbeats
func (m *M3UA) heartbeatLoop() {
	defer m.wg.Done()

	m.hbTicker = time.NewTicker(m.config.HeartbeatInterval)
	defer m.hbTicker.Stop()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.hbTicker.C:
			m.mu.RLock()
			state := m.state
			lastHB := m.lastHBRecv
			m.mu.RUnlock()

			if state == ASPStateActive || state == ASPStateUp {
				m.sendHeartbeat()

				// Check heartbeat timeout
				if time.Since(lastHB) > m.config.HeartbeatTimeout {
					m.eventCh <- Event{Type: EventHeartbeatTimeout}
					log.Warn().Str("asp_id", m.config.ASPID).Msg("Heartbeat timeout")
				}
			}
		}
	}
}

// SendData sends user data (MTP-TRANSFER)
func (m *M3UA) SendData(ctx context.Context, data []byte, networkAppearance uint32, routingContext uint32) error {
	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassTransfer,
		MessageType:  TransferTypeData,
		Payload:      data,
		Parameters: []Parameter{
			{Tag: ParamTagRoutingContext, Value: encodeUint32(routingContext)},
		},
	}

	select {
	case m.sendCh <- msg:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// sendASPUp sends ASP Up message
func (m *M3UA) sendASPUp() error {
	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassASPSM,
		MessageType:  ASPSMTypeUP,
		Parameters: []Parameter{
			{Tag: ParamTagASPIdentifier, Value: []byte(m.config.ASPID)},
			{Tag: ParamTagRoutingContext, Value: encodeUint32(m.config.RoutingContext)},
		},
	}

	m.mu.Lock()
	m.state = ASPStateUp
	m.mu.Unlock()

	return m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// sendASPDown sends ASP Down message
func (m *M3UA) sendASPDown() error {
	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassASPSM,
		MessageType:  ASPSMTypeDown,
		Parameters: []Parameter{
			{Tag: ParamTagASPIdentifier, Value: []byte(m.config.ASPID)},
			{Tag: ParamTagRoutingContext, Value: encodeUint32(m.config.RoutingContext)},
		},
	}

	return m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// sendASPActive sends ASP Active message
func (m *M3UA) sendASPActive() error {
	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassASPTM,
		MessageType:  ASPTMTypeActive,
		Parameters: []Parameter{
			{Tag: ParamTagRoutingContext, Value: encodeUint32(m.config.RoutingContext)},
			{Tag: ParamTagTrafficMode, Value: []byte{m.config.TrafficMode}},
		},
	}

	m.mu.Lock()
	m.state = ASPStateUp // Will transition to Active on Ack
	m.mu.Unlock()

	return m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// sendASPInactive sends ASP Inactive message
func (m *M3UA) sendASPInactive() error {
	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassASPTM,
		MessageType:  ASPTMTypeInactive,
		Parameters: []Parameter{
			{Tag: ParamTagRoutingContext, Value: encodeUint32(m.config.RoutingContext)},
		},
	}

	return m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// sendHeartbeat sends Heartbeat message
func (m *M3UA) sendHeartbeat() {
	m.mu.Lock()
	m.hbSeq++
	seq := m.hbSeq
	m.mu.Unlock()

	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassASPSM,
		MessageType:  ASPSMTypeBeat,
		Parameters: []Parameter{
			{Tag: ParamTagHeartbeatData, Value: encodeUint32(seq)},
		},
	}

	m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// sendHeartbeatAck sends Heartbeat Ack
func (m *M3UA) sendHeartbeatAck(origMsg *Message) {
	var hbData []byte
	for _, param := range origMsg.Parameters {
		if param.Tag == ParamTagHeartbeatData {
			hbData = param.Value
			break
		}
	}

	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassASPSM,
		MessageType:  ASPSMTypeBeatAck,
		Parameters: []Parameter{
			{Tag: ParamTagHeartbeatData, Value: hbData},
		},
	}

	m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// sendError sends Error message
func (m *M3UA) sendError(code uint32, diag string) {
	msg := &Message{
		Version:      Version,
		MessageClass: MsgClassManagement,
		MessageType:  MgmtTypeError,
		Parameters: []Parameter{
			{Tag: ParamTagErrorCode, Value: encodeUint32(code)},
			{Tag: ParamTagDiagnosticInfo, Value: []byte(diag)},
		},
	}

	m.sctpAssoc.Send(m.ctx, 0, 3, m.mustEncode(msg))
}

// mustEncode encodes message and panics on error (for internal use)
func (m *M3UA) mustEncode(msg *Message) []byte {
	data, err := m.encodeMessage(msg)
	if err != nil {
		panic(fmt.Sprintf("encode message: %v", err))
	}
	return data
}

// encodeMessage encodes an M3UA message to bytes
func (m *M3UA) encodeMessage(msg *Message) ([]byte, error) {
	// Calculate total length
	paramLen := 0
	for _, param := range msg.Parameters {
		paramLen += 4 + len(param.Value) // Tag(2) + Length(2) + Value
		// Padding to 4-byte boundary
		if paramLen%4 != 0 {
			paramLen += 4 - (paramLen % 4)
		}
	}

	totalLen := HeaderSize + paramLen
	if totalLen > 65535 {
		return nil, errors.New("message too large")
	}

	buf := make([]byte, totalLen)

	// Header
	buf[0] = msg.Version
	buf[1] = 0 // Reserved
	buf[2] = msg.MessageClass
	buf[3] = msg.MessageType
	binary.BigEndian.PutUint32(buf[4:8], uint32(totalLen))

	// Parameters
	offset := HeaderSize
	for _, param := range msg.Parameters {
		binary.BigEndian.PutUint16(buf[offset:offset+2], param.Tag)
		paramTotalLen := 4 + len(param.Value)
		binary.BigEndian.PutUint16(buf[offset+2:offset+4], uint16(paramTotalLen))
		copy(buf[offset+4:offset+4+len(param.Value)], param.Value)
		offset += paramTotalLen

		// Padding
		padding := (4 - (paramTotalLen % 4)) % 4
		if padding > 0 {
			offset += padding
		}
	}

	return buf, nil
}

// decodeMessage decodes bytes to an M3UA message
func (m *M3UA) decodeMessage(data []byte) (*Message, error) {
	if len(data) < HeaderSize {
		return nil, errors.New("message too short for header")
	}

	msg := &Message{
		Version:      data[0],
		MessageClass: data[2],
		MessageType:  data[3],
	}

	msgLen := binary.BigEndian.Uint32(data[4:8])
	if uint32(len(data)) < msgLen {
		return nil, errors.New("message truncated")
	}

	// Parse parameters
	offset := HeaderSize
	for offset+4 <= int(msgLen) {
		if offset+4 > len(data) {
			break
		}

		tag := binary.BigEndian.Uint16(data[offset : offset+2])
		length := binary.BigEndian.Uint16(data[offset+2 : offset+4])

		if length < 4 || offset+int(length) > len(data) {
			break
		}

		value := data[offset+4 : offset+int(length)]
		msg.Parameters = append(msg.Parameters, Parameter{Tag: tag, Value: value})

		offset += int(length)
		// Skip padding
		padding := (4 - (int(length) % 4)) % 4
		offset += padding
	}

	return msg, nil
}

// encodeUint32 encodes uint32 to 4 bytes big endian
func encodeUint32(v uint32) []byte {
	buf := make([]byte, 4)
	binary.BigEndian.PutUint32(buf, v)
	return buf
}

// GetRoutingContext returns the routing context
func (m *M3UA) GetRoutingContext() uint32 {
	return m.config.RoutingContext
}

// GetOPC returns own point code
func (m *M3UA) GetOPC() uint32 {
	return m.config.OPC
}

// GetDPC returns destination point code
func (m *M3UA) GetDPC() uint32 {
	return m.config.DPC
}

// SetState manually sets the ASP state (for testing)
func (m *M3UA) SetState(state ASPState) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = state
}
