package tcap

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/pkg/sigma-core/sccp"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

// TCAP Protocol Constants (ITU-T Q.771-Q.775)
const (
	// Message Types
	MsgTypeBegin    = 0x62 // uni-directional
	MsgTypeContinue = 0x65
	MsgTypeEnd      = 0x64
	MsgTypeAbort    = 0x67 // uni-directional
	MsgTypeUAbort   = 0x66 // provider abort
	MsgTypePAbort   = 0x63 // user abort

	// Component Types
	CompTypeInvoke       = 0xA1
	CompTypeReturnResult = 0xA2
	CompTypeReturnError  = 0xA3
	CompTypeReject       = 0xA4

	// Invoke Flags
	InvokeFlagMore = 0x00
	InvokeFlagLast = 0x01

	// Dialog Portion Tags
	TagDialogPortion  = 0x2B
	TagDialogControl  = 0x28
	TagDialogRequest  = 0x28
	TagDialogResponse = 0x29
	TagDialogAbort    = 0x2B

	// Dialog Control Tags
	TagDialogID           = 0x01
	TagOriginatingTID     = 0x02
	TagDestinationTID     = 0x03
	TagProtocolVersion    = 0x04
	TagApplicationContext = 0x06
	TagUserInfo           = 0x07

	// Component Portion Tags
	TagComponentPortion = 0x2C
	TagInvokeID         = 0x02
	TagOperationCode    = 0x03 // Changed from 0x02 to avoid conflict with TagInvokeID in simplified parser
	TagParameters       = 0x30

	// Default timeouts
	DefaultDialogTTL  = 180 * time.Second
	DefaultGuardTimer = 30 * time.Second
)

// DialogState represents the TCAP dialog state
type DialogState int

const (
	DialogStateIdle DialogState = iota
	DialogStateBeginSent
	DialogStateBeginReceived
	DialogStateActive
	DialogStateEndSent
	DialogStateEndReceived
	DialogStateAborted
)

// String returns string representation of DialogState
func (s DialogState) String() string {
	switch s {
	case DialogStateIdle:
		return "IDLE"
	case DialogStateBeginSent:
		return "BEGIN_SENT"
	case DialogStateBeginReceived:
		return "BEGIN_RECEIVED"
	case DialogStateActive:
		return "ACTIVE"
	case DialogStateEndSent:
		return "END_SENT"
	case DialogStateEndReceived:
		return "END_RECEIVED"
	case DialogStateAborted:
		return "ABORTED"
	default:
		return "UNKNOWN"
	}
}

// Dialog represents a TCAP dialog
type Dialog struct {
	LocalTID   uint32 // Originating Transaction ID (OTID)
	RemoteTID  uint32 // Destination Transaction ID (DTID)
	State      DialogState
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Metadata   map[string]string // Free context (USSD menu state, OMEGA ID, etc.)
	AppContext string            // Application Context Name
	Version    uint8             // Protocol Version
}

// DialogManager manages TCAP dialog lifecycle
type DialogManager interface {
	StartDialog(ctx context.Context, remoteTID uint32, ttl time.Duration) (*Dialog, error)
	GetDialog(ctx context.Context, localTID uint32) (*Dialog, error)
	ContinueDialog(ctx context.Context, localTID uint32, payload []byte) error
	EndDialog(ctx context.Context, localTID uint32, payload []byte) error
	AbortDialog(ctx context.Context, localTID uint32, cause uint8) error
	DeleteDialog(ctx context.Context, localTID uint32) error
}

// Config holds TCAP configuration
type Config struct {
	LocalPC        uint32
	LocalSSN       uint8
	DialogTTL      time.Duration
	GuardTimer     time.Duration
	RedisClient    *redis.Client
	RedisKeyPrefix string
	SCCP           *sccp.SCCP
}

// DefaultConfig returns default TCAP configuration
func DefaultConfig() *Config {
	return &Config{
		DialogTTL:      DefaultDialogTTL,
		GuardTimer:     DefaultGuardTimer,
		RedisKeyPrefix: "sigma:tcap:dialog:",
	}
}

// TCAP handles TCAP protocol over SCCP
type TCAP struct {
	config          *Config
	sccp            *sccp.SCCP
	redis           *redis.Client
	dialogs         map[uint32]*Dialog // LocalTID -> Dialog
	dialogsByRemote map[uint32]*Dialog // RemoteTID -> Dialog
	mu              sync.RWMutex
	ctx             context.Context
	cancel          context.CancelFunc
	wg              sync.WaitGroup

	// Channels
	sendCh  chan *Message
	recvCh  chan *Message
	eventCh chan Event

	// Invoke ID generator
	invokeIDGen uint32
}

// Message represents a TCAP message
type Message struct {
	Dialog      *Dialog
	Type        uint8
	Components  []Component
	RawData     []byte
	CalledAddr  sccp.Address
	CallingAddr sccp.Address
}

// Component represents a TCAP component (Invoke, ReturnResult, ReturnError, Reject)
type Component struct {
	Type          uint8
	InvokeID      uint32
	OpCode        int
	Parameters    []byte
	LastComponent bool
}

// Event represents a TCAP event
type Event struct {
	Type    EventType
	Dialog  *Dialog
	Message *Message
	Error   error
}

// EventType represents TCAP event types
type EventType int

const (
	EventDialogCreated EventType = iota
	EventDialogReceived
	EventDialogContinued
	EventDialogEnded
	EventDialogAborted
	EventComponentReceived
	EventError
	EventTimeout
)

// NewTCAP creates a new TCAP instance
func NewTCAP(config *Config, sccp *sccp.SCCP) (*TCAP, error) {
	if config == nil {
		config = DefaultConfig()
	}

	ctx, cancel := context.WithCancel(context.Background())

	t := &TCAP{
		config:          config,
		sccp:            sccp,
		redis:           config.RedisClient,
		dialogs:         make(map[uint32]*Dialog),
		dialogsByRemote: make(map[uint32]*Dialog),
		ctx:             ctx,
		cancel:          cancel,
		sendCh:          make(chan *Message, 100),
		recvCh:          make(chan *Message, 100),
		eventCh:         make(chan Event, 100),
	}

	// Register SCCP handler for our SSN
	sccp.RegisterHandler(config.LocalSSN, t.handleSCCPMessage)

	// Start loops
	t.wg.Add(3)
	go t.sendLoop()
	go t.receiveLoop()
	go t.timeoutLoop()

	log.Info().
		Uint32("local_pc", config.LocalPC).
		Uint8("local_ssn", config.LocalSSN).
		Msg("TCAP initialized")

	return t, nil
}

// Start starts the TCAP layer
func (t *TCAP) Start() error {
	return nil
}

// Stop stops the TCAP layer
func (t *TCAP) Stop() error {
	t.cancel()
	t.wg.Wait()
	close(t.sendCh)
	close(t.recvCh)
	close(t.eventCh)
	log.Info().Msg("TCAP stopped")
	return nil
}

// SendCh returns the send channel
func (t *TCAP) SendCh() chan<- *Message {
	return t.sendCh
}

// RecvCh returns the receive channel
func (t *TCAP) RecvCh() <-chan *Message {
	return t.recvCh
}

// EventCh returns the event channel
func (t *TCAP) EventCh() <-chan Event {
	return t.eventCh
}

// StartDialog starts a new TCAP dialog (originating side)
func (t *TCAP) StartDialog(ctx context.Context, remoteTID uint32, ttl time.Duration) (*Dialog, error) {
	if ttl == 0 {
		ttl = t.config.DialogTTL
	}

	t.mu.Lock()
	defer t.mu.Unlock()

	// Generate unique local TID
	localTID := t.generateTID()
	for _, exists := t.dialogs[localTID]; exists; _, exists = t.dialogs[localTID] {
		localTID = t.generateTID()
	}

	dialog := &Dialog{
		LocalTID:   localTID,
		RemoteTID:  remoteTID,
		State:      DialogStateBeginSent,
		CreatedAt:  time.Now(),
		ExpiresAt:  time.Now().Add(ttl),
		Metadata:   make(map[string]string),
		Version:    1,
		AppContext: "MAP",
	}

	t.dialogs[localTID] = dialog
	t.dialogsByRemote[remoteTID] = dialog

	// Persist to Redis
	if t.redis != nil {
		if err := t.persistDialog(ctx, dialog); err != nil {
			log.Error().Err(err).Uint32("tid", localTID).Msg("Failed to persist dialog")
		}
	}

	log.Info().
		Uint32("local_tid", localTID).
		Uint32("remote_tid", remoteTID).
		Msg("TCAP dialog started (Begin sent)")

	t.eventCh <- Event{Type: EventDialogCreated, Dialog: dialog}
	return dialog, nil
}

// GetDialog retrieves a dialog by local TID
func (t *TCAP) GetDialog(ctx context.Context, localTID uint32) (*Dialog, error) {
	t.mu.RLock()
	dialog, ok := t.dialogs[localTID]
	t.mu.RUnlock()

	if ok {
		return dialog, nil
	}

	// Try Redis
	if t.redis != nil {
		key := t.config.RedisKeyPrefix + fmt.Sprintf("%d", localTID)
		_, err := t.redis.Get(ctx, key).Bytes()
		if err == nil {
			dialog = &Dialog{}
			// Deserialize (simplified - use JSON in production)
			return dialog, nil
		}
	}

	return nil, errors.New("dialog not found")
}

// ContinueDialog continues an existing dialog
func (t *TCAP) ContinueDialog(ctx context.Context, localTID uint32, payload []byte) error {
	t.mu.RLock()
	dialog, ok := t.dialogs[localTID]
	t.mu.RUnlock()

	if !ok {
		return errors.New("dialog not found")
	}

	if dialog.State != DialogStateActive && dialog.State != DialogStateBeginReceived {
		return fmt.Errorf("invalid dialog state for continue: %s", dialog.State)
	}

	// Update expiry
	dialog.ExpiresAt = time.Now().Add(t.config.DialogTTL)
	dialog.State = DialogStateActive

	// Persist
	if t.redis != nil {
		t.persistDialog(ctx, dialog)
	}

	msg := &Message{
		Dialog:     dialog,
		Type:       MsgTypeContinue,
		Components: []Component{},
		RawData:    payload,
	}

	select {
	case t.sendCh <- msg:
		t.eventCh <- Event{Type: EventDialogContinued, Dialog: dialog}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// EndDialog ends a dialog gracefully
func (t *TCAP) EndDialog(ctx context.Context, localTID uint32, payload []byte) error {
	t.mu.Lock()
	dialog, ok := t.dialogs[localTID]
	if ok {
		dialog.State = DialogStateEndSent
		dialog.ExpiresAt = time.Now().Add(t.config.GuardTimer)
	}
	t.mu.Unlock()

	if !ok {
		return errors.New("dialog not found")
	}

	msg := &Message{
		Dialog:     dialog,
		Type:       MsgTypeEnd,
		Components: []Component{},
		RawData:    payload,
	}

	select {
	case t.sendCh <- msg:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// AbortDialog aborts a dialog
func (t *TCAP) AbortDialog(ctx context.Context, localTID uint32, cause uint8) error {
	t.mu.Lock()
	dialog, ok := t.dialogs[localTID]
	if ok {
		dialog.State = DialogStateAborted
	}
	t.mu.Unlock()

	if !ok {
		return errors.New("dialog not found")
	}

	msg := &Message{
		Dialog:     dialog,
		Type:       MsgTypeAbort,
		Components: []Component{},
	}

	select {
	case t.sendCh <- msg:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// DeleteDialog removes a dialog
func (t *TCAP) DeleteDialog(ctx context.Context, localTID uint32) error {
	t.mu.Lock()
	dialog, ok := t.dialogs[localTID]
	if ok {
		delete(t.dialogs, localTID)
		if dialog.RemoteTID != 0 {
			delete(t.dialogsByRemote, dialog.RemoteTID)
		}
	}
	t.mu.Unlock()

	if t.redis != nil && ok {
		key := t.config.RedisKeyPrefix + fmt.Sprintf("%d", localTID)
		t.redis.Del(ctx, key)
	}

	return nil
}

// sendLoop sends messages to SCCP
func (t *TCAP) sendLoop() {
	defer t.wg.Done()

	for {
		select {
		case <-t.ctx.Done():
			return
		case msg := <-t.sendCh:
			if msg == nil {
				return
			}
			t.sendMessage(msg)
		}
	}
}

// sendMessage encodes and sends a TCAP message
func (t *TCAP) sendMessage(msg *Message) {
	data, err := t.encodeMessage(msg)
	if err != nil {
		t.eventCh <- Event{Type: EventError, Error: fmt.Errorf("encode TCAP: %w", err)}
		return
	}

	payload := sccp.Payload{
		CalledParty:   msg.CalledAddr,
		CallingParty:  msg.CallingAddr,
		Data:          data,
		ProtocolClass: sccp.ProtocolClass0,
		HopCounter:    sccp.DefaultHopCounter,
	}

	ctx, cancel := context.WithTimeout(t.ctx, 5*time.Second)
	defer cancel()

	select {
	case t.sccp.SendCh() <- &payload:
	case <-ctx.Done():
		t.eventCh <- Event{Type: EventError, Error: ctx.Err()}
	}
}

// receiveLoop receives messages from SCCP
func (t *TCAP) receiveLoop() {
	defer t.wg.Done()

	for {
		select {
		case <-t.ctx.Done():
			return
		case payload := <-t.sccp.RecvCh():
			t.handleSCCPPayload(payload)
		}
	}
}

// handleSCCPMessage is the SCCP handler registered for our SSN
func (t *TCAP) handleSCCPMessage(ctx context.Context, payload *sccp.Payload) error {
	t.handleSCCPPayload(payload)
	return nil
}

// handleSCCPPayload processes incoming SCCP payload
func (t *TCAP) handleSCCPPayload(payload *sccp.Payload) {
	msg, err := t.decodeMessage(payload.Data, payload.CallingParty, payload.CalledParty)
	if err != nil {
		t.eventCh <- Event{Type: EventError, Error: fmt.Errorf("decode TCAP: %w", err)}
		return
	}

	switch msg.Type {
	case MsgTypeBegin:
		t.handleBegin(msg)
	case MsgTypeContinue:
		t.handleContinue(msg)
	case MsgTypeEnd:
		t.handleEnd(msg)
	case MsgTypeAbort, MsgTypeUAbort, MsgTypePAbort:
		t.handleAbort(msg)
	default:
		log.Warn().Uint8("type", msg.Type).Msg("Unknown TCAP message type")
	}
}

// handleBegin handles TCAP Begin message
func (t *TCAP) handleBegin(msg *Message) {
	t.mu.Lock()
	defer t.mu.Unlock()

	// Check if dialog already exists for this remote TID
	remoteTID := msg.Dialog.RemoteTID
	if existing, ok := t.dialogsByRemote[remoteTID]; ok {
		// Duplicate Begin, possibly retransmission
		if existing.State == DialogStateBeginReceived || existing.State == DialogStateActive {
			log.Debug().Uint32("remote_tid", remoteTID).Msg("Duplicate Begin received")
			return
		}
	}

	// Create new dialog
	localTID := t.generateTID()
	dialog := &Dialog{
		LocalTID:   localTID,
		RemoteTID:  remoteTID,
		State:      DialogStateBeginReceived,
		CreatedAt:  time.Now(),
		ExpiresAt:  time.Now().Add(t.config.DialogTTL),
		Metadata:   make(map[string]string),
		Version:    msg.Dialog.Version,
		AppContext: msg.Dialog.AppContext,
	}

	t.dialogs[localTID] = dialog
	t.dialogsByRemote[remoteTID] = dialog
	msg.Dialog = dialog

	// Persist
	if t.redis != nil {
		t.persistDialog(t.ctx, dialog)
	}

	log.Info().
		Uint32("local_tid", localTID).
		Uint32("remote_tid", remoteTID).
		Msg("TCAP Begin received")

	t.eventCh <- Event{Type: EventDialogReceived, Dialog: dialog, Message: msg}
}

// handleContinue handles TCAP Continue message
func (t *TCAP) handleContinue(msg *Message) {
	t.mu.Lock()
	dialog, ok := t.dialogs[msg.Dialog.LocalTID]
	t.mu.Unlock()

	if !ok {
		// Try to find by remote TID
		t.mu.Lock()
		dialog, ok = t.dialogsByRemote[msg.Dialog.RemoteTID]
		t.mu.Unlock()
	}

	if !ok {
		log.Warn().
			Uint32("local_tid", msg.Dialog.LocalTID).
			Uint32("remote_tid", msg.Dialog.RemoteTID).
			Msg("Continue for unknown dialog")
		return
	}

	dialog.State = DialogStateActive
	dialog.ExpiresAt = time.Now().Add(t.config.DialogTTL)
	msg.Dialog = dialog

	// Persist
	if t.redis != nil {
		t.persistDialog(t.ctx, dialog)
	}

	t.eventCh <- Event{Type: EventDialogContinued, Dialog: dialog, Message: msg}
}

// handleEnd handles TCAP End message
func (t *TCAP) handleEnd(msg *Message) {
	t.mu.Lock()
	dialog, ok := t.dialogs[msg.Dialog.LocalTID]
	if ok {
		dialog.State = DialogStateEndReceived
		dialog.ExpiresAt = time.Now().Add(t.config.GuardTimer)
	}
	t.mu.Unlock()

	if !ok {
		log.Warn().Uint32("local_tid", msg.Dialog.LocalTID).Msg("End for unknown dialog")
		return
	}

	msg.Dialog = dialog
	t.eventCh <- Event{Type: EventDialogEnded, Dialog: dialog, Message: msg}

	// Clean up after guard timer
	go func() {
		time.Sleep(t.config.GuardTimer)
		t.DeleteDialog(t.ctx, dialog.LocalTID)
	}()
}

// handleAbort handles TCAP Abort message
func (t *TCAP) handleAbort(msg *Message) {
	t.mu.Lock()
	dialog, ok := t.dialogs[msg.Dialog.LocalTID]
	if ok {
		dialog.State = DialogStateAborted
	}
	t.mu.Unlock()

	if !ok {
		log.Warn().Uint32("local_tid", msg.Dialog.LocalTID).Msg("Abort for unknown dialog")
		return
	}

	msg.Dialog = dialog
	t.eventCh <- Event{Type: EventDialogAborted, Dialog: dialog, Message: msg}

	// Clean up immediately
	t.DeleteDialog(t.ctx, dialog.LocalTID)
}

// timeoutLoop checks for expired dialogs
func (t *TCAP) timeoutLoop() {
	defer t.wg.Done()

	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-t.ctx.Done():
			return
		case <-ticker.C:
			t.checkTimeouts()
		}
	}
}

// checkTimeouts checks and cleans up expired dialogs
func (t *TCAP) checkTimeouts() {
	now := time.Now()
	var expired []uint32

	t.mu.RLock()
	for tid, dialog := range t.dialogs {
		if now.After(dialog.ExpiresAt) {
			expired = append(expired, tid)
		}
	}
	t.mu.RUnlock()

	for _, tid := range expired {
		log.Info().Uint32("tid", tid).Msg("Dialog expired")
		t.mu.Lock()
		dialog := t.dialogs[tid]
		if dialog != nil {
			dialog.State = DialogStateAborted
		}
		t.mu.Unlock()

		t.eventCh <- Event{Type: EventTimeout, Dialog: dialog}
		t.DeleteDialog(t.ctx, tid)
	}
}

// generateTID generates a unique transaction ID
func (t *TCAP) generateTID() uint32 {
	return uint32(uuid.New().ID() & 0xFFFFFFFF)
}

// encodeMessage encodes a TCAP message
func (t *TCAP) encodeMessage(msg *Message) ([]byte, error) {
	// Simplified encoding - in production use proper ASN.1 BER
	// This is a minimal implementation for the spec

	var buf []byte

	// TCAP Header: Tag (1) + Length (1-3) + Dialog Portion + Component Portion
	// For simplicity, we'll encode a basic structure

	// Dialog portion
	dialogBuf := t.encodeDialogPortion(msg)

	// Component portion
	compBuf := t.encodeComponentPortion(msg)

	// Total length
	totalLen := len(dialogBuf) + len(compBuf)
	if totalLen > 65535 {
		return nil, errors.New("message too large")
	}

	buf = make([]byte, 2+totalLen)
	buf[0] = msg.Type        // Message type tag
	buf[1] = uint8(totalLen) // Simplified length
	copy(buf[2:], dialogBuf)
	copy(buf[2+len(dialogBuf):], compBuf)

	return buf, nil
}

// encodeDialogPortion encodes the dialog portion
func (t *TCAP) encodeDialogPortion(msg *Message) []byte {
	// Simplified - just encode OTID/DTID
	var buf []byte

	// Originating TID
	if msg.Dialog.LocalTID != 0 {
		buf = append(buf, TagOriginatingTID, 0x04)
		binary.BigEndian.PutUint32(buf, msg.Dialog.LocalTID)
	}

	// Destination TID
	if msg.Dialog.RemoteTID != 0 {
		buf = append(buf, TagDestinationTID, 0x04)
		binary.BigEndian.PutUint32(buf, msg.Dialog.RemoteTID)
	}

	return buf
}

// encodeComponentPortion encodes the component portion
func (t *TCAP) encodeComponentPortion(msg *Message) []byte {
	var buf []byte

	for _, comp := range msg.Components {
		// Component tag
		buf = append(buf, comp.Type)
		// Length placeholder
		compStart := len(buf)
		buf = append(buf, 0x00)

		// Invoke ID
		buf = append(buf, TagInvokeID, 0x04)
		binary.BigEndian.PutUint32(buf, comp.InvokeID)

		// Operation Code
		buf = append(buf, TagOperationCode, 0x02)
		binary.BigEndian.PutUint16(buf, uint16(comp.OpCode))

		// Parameters
		if len(comp.Parameters) > 0 {
			buf = append(buf, TagParameters)
			buf = append(buf, uint8(len(comp.Parameters)))
			buf = append(buf, comp.Parameters...)
		}

		// Fill length
		compLen := len(buf) - compStart - 1
		buf[compStart] = uint8(compLen)
	}

	return buf
}

// decodeMessage decodes a TCAP message
func (t *TCAP) decodeMessage(data []byte, calling, called sccp.Address) (*Message, error) {
	if len(data) < 2 {
		return nil, errors.New("TCAP message too short")
	}

	msg := &Message{
		Type:        data[0],
		CalledAddr:  called,
		CallingAddr: calling,
		RawData:     data,
		Dialog:      &Dialog{},
	}

	// Simplified decoding
	offset := 1
	_ = int(data[offset]) // length (unused in simplified decoder)
	offset++

	// Parse dialog portion
	if offset < len(data) && data[offset] == TagDialogPortion {
		offset++
		dlgLen := int(data[offset])
		offset++

		for offset < len(data) && offset < dlgLen {
			tag := data[offset]
			offset++
			if offset >= len(data) {
				break
			}
			tagLen := int(data[offset])
			offset++

			switch tag {
			case TagOriginatingTID:
				if tagLen == 4 && offset+4 <= len(data) {
					msg.Dialog.RemoteTID = binary.BigEndian.Uint32(data[offset : offset+4])
				}
			case TagDestinationTID:
				if tagLen == 4 && offset+4 <= len(data) {
					msg.Dialog.LocalTID = binary.BigEndian.Uint32(data[offset : offset+4])
				}
			}
			offset += tagLen
		}
	}

	// Parse component portion
	if offset < len(data) && data[offset] == TagComponentPortion {
		offset++
		compLen := int(data[offset])
		offset++

		for offset < len(data) && offset < compLen {
			compTag := data[offset]
			offset++
			if offset >= len(data) {
				break
			}
			compTagLen := int(data[offset])
			offset++

			comp := Component{Type: compTag}

			for offset < len(data) && offset < compTagLen {
				subTag := data[offset]
				offset++
				if offset >= len(data) {
					break
				}
				subLen := int(data[offset])
				offset++

				switch subTag {
				case TagInvokeID:
					if subLen == 4 && offset+4 <= len(data) {
						comp.InvokeID = binary.BigEndian.Uint32(data[offset : offset+4])
					}
				case TagOperationCode:
					if subLen == 2 && offset+2 <= len(data) {
						comp.OpCode = int(binary.BigEndian.Uint16(data[offset : offset+2]))
					}
				case TagParameters:
					comp.Parameters = data[offset : offset+subLen]
				}
				offset += subLen
			}

			msg.Components = append(msg.Components, comp)
		}
	}

	return msg, nil
}

// persistDialog persists dialog to Redis
func (t *TCAP) persistDialog(ctx context.Context, dialog *Dialog) error {
	if t.redis == nil {
		return nil
	}

	key := t.config.RedisKeyPrefix + fmt.Sprintf("%d", dialog.LocalTID)
	// In production, use proper serialization (JSON, msgpack)
	data := fmt.Sprintf("%d|%d|%d|%s|%d",
		dialog.LocalTID, dialog.RemoteTID, dialog.State,
		dialog.AppContext, dialog.ExpiresAt.Unix())

	return t.redis.Set(ctx, key, data, t.config.DialogTTL).Err()
}

// GetActiveDialogs returns count of active dialogs
func (t *TCAP) GetActiveDialogs() int {
	t.mu.RLock()
	defer t.mu.RUnlock()
	count := 0
	for _, d := range t.dialogs {
		if d.State == DialogStateActive || d.State == DialogStateBeginReceived {
			count++
		}
	}
	return count
}

// NewInvokeID generates a new invoke ID
func (t *TCAP) NewInvokeID() uint32 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.invokeIDGen++
	return t.invokeIDGen
}
