package sccp

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/m3ua"
	"github.com/rs/zerolog/log"
)

// SCCP Protocol Constants (ITU-T Q.713/Q.714)
const (
	// Message Types
	MsgTypeUDT   = 0x09 // Unitdata Transfer
	MsgTypeUDTS  = 0x0B // Unitdata Service
	MsgTypeXUDT  = 0x11 // Extended Unitdata Transfer
	MsgTypeXUDTS = 0x13 // Extended Unitdata Service
	MsgTypeLUDT  = 0x19 // Long Unitdata Transfer
	MsgTypeLUDTS = 0x1B // Long Unitdata Service

	// Protocol Classes
	ProtocolClass0 = 0x00 // No return option
	ProtocolClass1 = 0x01 // Return option (sequence control)

	// Address Indicators
	AddrIndRouteOnGT    = 0x04 // Route on Global Title
	AddrIndRouteOnSSN   = 0x02 // Route on SSN
	AddrIndRouteOnPC    = 0x01 // Route on Point Code
	AddrIndGTFormatMask = 0xF0 // Global Title Format mask

	// GT Formats
	GTFormatNoGT        = 0x00
	GTFormatCCITT_E164  = 0x01 // E.164 (MSISDN)
	GTFormatANSI        = 0x02
	GTFormatE212_IMSI   = 0x03 // E.212 (IMSI)
	GTFormatE214_MSISDN = 0x04 // E.214 (MSISDN)

	// Subsystem Numbers (SSN)
	SSN_MGMT     = 0   // Management
	SSN_ISUP     = 5   // ISUP
	SSN_HLR      = 6   // HLR (MAP)
	SSN_VLR      = 7   // VLR (MAP)
	SSN_SMSC     = 8   // SMS-GMSC/SMS-IWMSC (MAP)
	SSN_EIR      = 9   // EIR (MAP)
	SSN_AU       = 10  // AuC (MAP)
	SSN_GMLC     = 11  // GMLC (MAP)
	SSN_SGSN     = 12  // SGSN (MAP)
	SSN_GGSN     = 13  // GGSN (MAP)
	SSN_SMSIWMSC = 14  // SMS-IWMSC
	SSN_USSD     = 147 // USSD (CAMEL/MAP)

	// Hop Counter default
	DefaultHopCounter = 7

	// Address Parameter Tags
	ParamCalledPartyAddr  = 0x0001
	ParamCallingPartyAddr = 0x0002
	ParamData             = 0x0004
	ParamHopCounter       = 0x0008
	ParamImportance       = 0x0010
	ParamReturnCause      = 0x0011
	ParamReturnOption     = 0x0012
	ParamSegmentation     = 0x0013
	ParamSourceAddr       = 0x0014
	ParamDestAddr         = 0x0015
)

// Address represents an SS7 signaling point address
type Address struct {
	PointCode     uint32 // 14-bit (ITU) or 24-bit (ANSI) point code
	SSN           uint8  // Subsystem Number
	GlobalTitle   string // Global Title digits (e.g., MSISDN, IMSI)
	NatureOfAddr  uint8  // Nature of Address Indicator
	NumberingPlan uint8  // Numbering Plan Indicator
	GTFormat      uint8  // Global Title Format
	RoutingInd    uint8  // Routing Indicator (0=route on GT, 1=route on SSN/PC)
}

// Payload encapsulates an SCCP Unitdata frame
type Payload struct {
	CalledParty   Address
	CallingParty  Address
	Data          []byte
	HopCounter    uint8
	ProtocolClass uint8
	ReturnOption  bool
	SequenceNum   uint8
}

// Transport defines the interface toward M3UA/SCTP
type Transport interface {
	Send(ctx context.Context, msg Payload) error
	Receive(ctx context.Context) (<-chan Payload, error)
	Close() error
}

// Config holds SCCP configuration
type Config struct {
	LocalPC           uint32
	LocalSSN          uint8
	RemotePC          uint32
	DefaultHopCounter uint8
	M3UA              *m3ua.M3UA
}

// DefaultConfig returns default SCCP configuration
func DefaultConfig() *Config {
	return &Config{
		LocalPC:           2,
		LocalSSN:          SSN_MGMT,
		RemotePC:          1,
		DefaultHopCounter: DefaultHopCounter,
	}
}

// SCCP handles SCCP protocol over M3UA
type SCCP struct {
	config *Config
	m3ua   *m3ua.M3UA
	routes map[RouteKey]*Route
	mu     sync.RWMutex
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// Channels
	sendCh  chan *Payload
	recvCh  chan *Payload
	eventCh chan Event

	// Local address
	localAddr Address
}

// RouteKey is used for routing table lookup
type RouteKey struct {
	DPC uint32
	SSN uint8
	GT  string
}

// Route represents a routing entry
type Route struct {
	Key       RouteKey
	TargetSSN uint8
	TargetPC  uint32
	GTPrefix  string
	Priority  int
	Handler   HandlerFunc
}

// HandlerFunc handles incoming SCCP messages for a route
type HandlerFunc func(ctx context.Context, payload *Payload) error

// Event represents an SCCP event
type Event struct {
	Type    EventType
	Payload *Payload
	Error   error
}

// EventType represents SCCP event types
type EventType int

const (
	EventDataReceived EventType = iota
	EventError
	EventRouteAdded
	EventRouteRemoved
)

// NewSCCP creates a new SCCP instance
func NewSCCP(config *Config, m3ua *m3ua.M3UA) (*SCCP, error) {
	if config == nil {
		config = DefaultConfig()
	}

	ctx, cancel := context.WithCancel(context.Background())

	s := &SCCP{
		config:  config,
		m3ua:    m3ua,
		routes:  make(map[RouteKey]*Route),
		ctx:     ctx,
		cancel:  cancel,
		sendCh:  make(chan *Payload, 100),
		recvCh:  make(chan *Payload, 100),
		eventCh: make(chan Event, 100),
		localAddr: Address{
			PointCode:  config.LocalPC,
			SSN:        config.LocalSSN,
			RoutingInd: 1, // Route on SSN/PC by default
		},
	}

	// Start M3UA receive handler
	s.wg.Add(1)
	go s.m3uaReceiveLoop()

	// Start send loop
	s.wg.Add(1)
	go s.sendLoop()

	log.Info().
		Uint32("local_pc", config.LocalPC).
		Uint8("local_ssn", config.LocalSSN).
		Msg("SCCP initialized")

	return s, nil
}

// Start starts the SCCP layer
func (s *SCCP) Start() error {
	// Register default local route
	s.AddRoute(Route{
		Key: RouteKey{
			DPC: s.config.LocalPC,
			SSN: s.config.LocalSSN,
		},
		TargetSSN: s.config.LocalSSN,
		TargetPC:  s.config.LocalPC,
		Priority:  100,
	})

	return nil
}

// Stop stops the SCCP layer
func (s *SCCP) Stop() error {
	s.cancel()
	s.wg.Wait()
	close(s.sendCh)
	close(s.recvCh)
	close(s.eventCh)
	log.Info().Msg("SCCP stopped")
	return nil
}

// SendCh returns the send channel
func (s *SCCP) SendCh() chan<- *Payload {
	return s.sendCh
}

// RecvCh returns the receive channel
func (s *SCCP) RecvCh() <-chan *Payload {
	return s.recvCh
}

// EventCh returns the event channel
func (s *SCCP) EventCh() <-chan Event {
	return s.eventCh
}

// AddRoute adds a route to the routing table
func (s *SCCP) AddRoute(route Route) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := route.Key
	if key.DPC == 0 {
		key.DPC = s.config.RemotePC
	}

	s.routes[key] = &route
	log.Debug().
		Uint32("dpc", key.DPC).
		Uint8("ssn", key.SSN).
		Str("gt", key.GT).
		Msg("SCCP route added")

	s.eventCh <- Event{Type: EventRouteAdded, Payload: &Payload{CalledParty: Address{PointCode: key.DPC, SSN: key.SSN}}}
}

// RemoveRoute removes a route from the routing table
func (s *SCCP) RemoveRoute(dpc uint32, ssn uint8, gt string) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := RouteKey{DPC: dpc, SSN: ssn, GT: gt}
	delete(s.routes, key)
	log.Debug().Uint32("dpc", dpc).Uint8("ssn", ssn).Str("gt", gt).Msg("SCCP route removed")
	s.eventCh <- Event{Type: EventRouteRemoved}
}

// FindRoute finds a route for the given destination
func (s *SCCP) FindRoute(called Address) (*Route, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	// Try exact match on GT first
	if called.GlobalTitle != "" {
		for _, route := range s.routes {
			if route.GTPrefix != "" && len(called.GlobalTitle) >= len(route.GTPrefix) {
				if called.GlobalTitle[:len(route.GTPrefix)] == route.GTPrefix {
					return route, true
				}
			}
		}
	}

	// Try SSN match
	key := RouteKey{DPC: called.PointCode, SSN: called.SSN}
	if route, ok := s.routes[key]; ok {
		return route, true
	}

	// Try DPC only match
	key = RouteKey{DPC: called.PointCode}
	if route, ok := s.routes[key]; ok {
		return route, true
	}

	// Default route
	key = RouteKey{DPC: 0, SSN: 0}
	if route, ok := s.routes[key]; ok {
		return route, true
	}

	return nil, false
}

// m3uaReceiveLoop receives messages from M3UA
func (s *SCCP) m3uaReceiveLoop() {
	defer s.wg.Done()

	for {
		select {
		case <-s.ctx.Done():
			return
		case msg := <-s.m3ua.RecvCh():
			s.handleM3UAMessage(msg)
		case evt := <-s.m3ua.EventCh():
			if evt.Type == m3ua.EventError {
				s.eventCh <- Event{Type: EventError, Error: evt.Error}
			}
		}
	}
}

// handleM3UAMessage processes M3UA transfer messages
func (s *SCCP) handleM3UAMessage(msg *m3ua.Message) {
	if msg.MessageClass != m3ua.MsgClassTransfer || msg.MessageType != m3ua.TransferTypeData {
		return
	}

	// Parse SCCP payload from M3UA data
	payload, err := s.decodeSCCP(msg.Payload)
	if err != nil {
		s.eventCh <- Event{Type: EventError, Error: fmt.Errorf("decode SCCP: %w", err)}
		return
	}

	// Route to appropriate handler
	if route, ok := s.FindRoute(payload.CalledParty); ok && route.Handler != nil {
		if err := route.Handler(s.ctx, payload); err != nil {
			log.Error().Err(err).Msg("Route handler error")
		}
	} else {
		// No specific handler, deliver to recvCh
		select {
		case s.recvCh <- payload:
		case <-s.ctx.Done():
		default:
			log.Warn().Msg("SCCP receive channel full, dropping message")
		}
	}

	s.eventCh <- Event{Type: EventDataReceived, Payload: payload}
}

// sendLoop sends messages to M3UA
func (s *SCCP) sendLoop() {
	defer s.wg.Done()

	for {
		select {
		case <-s.ctx.Done():
			return
		case payload := <-s.sendCh:
			if payload == nil {
				return
			}
			s.sendPayload(payload)
		}
	}
}

// sendPayload encodes and sends an SCCP payload
func (s *SCCP) sendPayload(payload *Payload) {
	// Set defaults
	if payload.HopCounter == 0 {
		payload.HopCounter = s.config.DefaultHopCounter
	}
	if payload.ProtocolClass == 0 {
		payload.ProtocolClass = ProtocolClass0
	}

	// Encode SCCP message
	data, err := s.encodeSCCP(payload)
	if err != nil {
		s.eventCh <- Event{Type: EventError, Error: fmt.Errorf("encode SCCP: %w", err)}
		return
	}

	// Send via M3UA
	ctx, cancel := context.WithTimeout(s.ctx, 5*time.Second)
	defer cancel()

	rc := s.m3ua.GetRoutingContext()
	if err := s.m3ua.SendData(ctx, data, 0, rc); err != nil {
		s.eventCh <- Event{Type: EventError, Error: fmt.Errorf("M3UA send: %w", err)}
	}
}

// encodeSCCP encodes an SCCP UDT message
func (s *SCCP) encodeSCCP(payload *Payload) ([]byte, error) {
	// Calculate sizes
	calledLen := s.encodedAddressLen(payload.CalledParty)
	callingLen := s.encodedAddressLen(payload.CallingParty)
	dataLen := len(payload.Data)

	// Header: Message Type (1) + Protocol Class (1) + Hop Counter (1) + Reserved (1) = 4
	// Parameters: Called Party + Calling Party + Data
	totalLen := 4 + calledLen + callingLen + 4 + dataLen

	buf := make([]byte, totalLen)
	offset := 0

	// Common header
	buf[offset] = 0x09 // UDT
	offset++
	buf[offset] = (payload.ProtocolClass << 1) | 0x00 // Protocol class + handling class
	offset++
	buf[offset] = payload.HopCounter
	offset++
	buf[offset] = 0x00 // Reserved
	offset++

	// Called Party Address parameter
	offset = s.encodeAddress(buf, offset, ParamCalledPartyAddr, payload.CalledParty)

	// Calling Party Address parameter
	offset = s.encodeAddress(buf, offset, ParamCallingPartyAddr, payload.CallingParty)

	// Data parameter
	binary.BigEndian.PutUint16(buf[offset:offset+2], ParamData)
	binary.BigEndian.PutUint16(buf[offset+2:offset+4], uint16(4+dataLen))
	copy(buf[offset+4:offset+4+dataLen], payload.Data)

	return buf, nil
}

// decodeSCCP decodes an SCCP UDT message
func (s *SCCP) decodeSCCP(data []byte) (*Payload, error) {
	if len(data) < 4 {
		return nil, errors.New("SCCP message too short")
	}

	payload := &Payload{}
	offset := 0

	// Common header
	msgType := data[offset]
	offset++
	if msgType != MsgTypeUDT && msgType != MsgTypeXUDT && msgType != MsgTypeLUDT {
		return nil, fmt.Errorf("unsupported SCCP message type: 0x%02X", msgType)
	}

	protoClass := (data[offset] >> 1) & 0x01
	payload.ProtocolClass = protoClass
	offset++

	payload.HopCounter = data[offset]
	offset++

	_ = data[offset] // Reserved
	offset++

	// Parse parameters
	for offset+4 <= len(data) {
		if offset+4 > len(data) {
			break
		}

		tag := binary.BigEndian.Uint16(data[offset : offset+2])
		length := binary.BigEndian.Uint16(data[offset+2 : offset+4])

		if length < 4 || offset+int(length) > len(data) {
			break
		}

		value := data[offset+4 : offset+int(length)]

		switch tag {
		case ParamCalledPartyAddr:
			addr, err := s.decodeAddress(value)
			if err != nil {
				return nil, fmt.Errorf("decode called party: %w", err)
			}
			payload.CalledParty = addr
		case ParamCallingPartyAddr:
			addr, err := s.decodeAddress(value)
			if err != nil {
				return nil, fmt.Errorf("decode calling party: %w", err)
			}
			payload.CallingParty = addr
		case ParamData:
			payload.Data = value
		}

		offset += int(length)
	}

	return payload, nil
}

// encodedAddressLen calculates the encoded length of an address
func (s *SCCP) encodedAddressLen(addr Address) int {
	// Parameter header (4) + Address indicator (1) + SSN (1) + PC (3 or 4) + GT (variable)
	pcLen := 3 // ITU 14-bit
	if addr.PointCode > 0x3FFF {
		pcLen = 4 // ANSI 24-bit
	}
	gtLen := 0
	if addr.GlobalTitle != "" {
		gtLen = len(addr.GlobalTitle)
		if gtLen%2 != 0 {
			gtLen++ // BCD packing
		}
	}
	return 4 + 1 + 1 + pcLen + 1 + gtLen // param header + addr ind + SSN + PC + GT len + GT
}

// encodeAddress encodes an address parameter
func (s *SCCP) encodeAddress(buf []byte, offset int, tag uint16, addr Address) int {
	pcLen := 3
	pcBytes := make([]byte, 4)
	if addr.PointCode > 0x3FFF {
		pcLen = 4
		binary.BigEndian.PutUint32(pcBytes, addr.PointCode)
	} else {
		binary.BigEndian.PutUint32(pcBytes, addr.PointCode)
	}

	gtBytes := []byte{}
	if addr.GlobalTitle != "" {
		gtBytes = encodeBCD(addr.GlobalTitle)
	}

	addrInd := addr.RoutingInd
	if addr.GlobalTitle != "" {
		addrInd |= AddrIndRouteOnGT
		if addr.GTFormat != 0 {
			addrInd |= (addr.GTFormat << 4) & AddrIndGTFormatMask
		} else {
			addrInd |= (GTFormatCCITT_E164 << 4) & AddrIndGTFormatMask
		}
	}
	if addr.SSN != 0 {
		addrInd |= AddrIndRouteOnSSN
	}
	if addr.PointCode != 0 {
		addrInd |= AddrIndRouteOnPC
	}

	paramLen := 4 + 1 + 1 + pcLen + 1 + len(gtBytes)
	binary.BigEndian.PutUint16(buf[offset:offset+2], tag)
	binary.BigEndian.PutUint16(buf[offset+2:offset+4], uint16(paramLen))

	buf[offset+4] = addrInd
	buf[offset+5] = addr.SSN

	copy(buf[offset+6:offset+6+pcLen], pcBytes[4-pcLen:])
	gtOffset := offset + 6 + pcLen
	buf[gtOffset] = uint8(len(gtBytes))
	copy(buf[gtOffset+1:gtOffset+1+len(gtBytes)], gtBytes)

	return offset + paramLen
}

// decodeAddress decodes an address parameter
func (s *SCCP) decodeAddress(data []byte) (Address, error) {
	if len(data) < 8 {
		return Address{}, errors.New("address too short")
	}

	addr := Address{}
	addrInd := data[0]
	addr.SSN = data[1]

	// Point Code (3 or 4 bytes)
	// Determine from address indicator
	hasPC := (addrInd & AddrIndRouteOnPC) != 0
	hasGT := (addrInd & AddrIndRouteOnGT) != 0
	_ = (addrInd & AddrIndRouteOnSSN) != 0 // hasSSN

	offset := 2
	if hasPC {
		if len(data) < offset+3 {
			return Address{}, errors.New("truncated point code")
		}
		// ITU 14-bit
		addr.PointCode = uint32(data[offset])<<16 | uint32(data[offset+1])<<8 | uint32(data[offset+2])
		// Check if ANSI (24-bit) - would need more context
		offset += 3
	}

	if hasGT && offset < len(data) {
		gtLen := int(data[offset])
		offset++
		if offset+gtLen <= len(data) {
			gtDigits := data[offset : offset+gtLen]
			addr.GlobalTitle = decodeBCD(gtDigits)
			addr.GTFormat = (addrInd & AddrIndGTFormatMask) >> 4
			addr.NatureOfAddr = 4  // Default
			addr.NumberingPlan = 1 // Default
		}
	}

	addr.RoutingInd = addrInd & 0x03

	return addr, nil
}

// encodeBCD encodes a digit string to BCD (packed)
func encodeBCD(digits string) []byte {
	// Add filler if odd length
	if len(digits)%2 != 0 {
		digits += "F"
	}

	buf := make([]byte, len(digits)/2)
	for i := 0; i < len(digits); i += 2 {
		high := charToBCD(digits[i])
		low := charToBCD(digits[i+1])
		buf[i/2] = (high << 4) | low
	}
	return buf
}

// decodeBCD decodes BCD to digit string
func decodeBCD(data []byte) string {
	var result strings.Builder
	for _, b := range data {
		high := (b >> 4) & 0x0F
		low := b & 0x0F
		if high != 0x0F {
			result.WriteByte(bcdToChar(high))
		}
		if low != 0x0F {
			result.WriteByte(bcdToChar(low))
		}
	}
	return result.String()
}

func charToBCD(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c == 'F' || c == 'f':
		return 0x0F
	default:
		return 0x0F
	}
}

func bcdToChar(b byte) byte {
	if b <= 9 {
		return '0' + b
	}
	return 'F'
}

// GetLocalAddress returns the local SCCP address
func (s *SCCP) GetLocalAddress() Address {
	return s.localAddr
}

// RegisterHandler registers a handler for a specific SSN
func (s *SCCP) RegisterHandler(ssn uint8, handler HandlerFunc) {
	s.AddRoute(Route{
		Key:       RouteKey{DPC: s.config.LocalPC, SSN: ssn},
		TargetSSN: ssn,
		Handler:   handler,
	})
}

// GetM3UA returns the underlying M3UA instance
func (s *SCCP) GetM3UA() *m3ua.M3UA {
	return s.m3ua
}
