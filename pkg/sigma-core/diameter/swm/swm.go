// Package swm implements the 3GPP equipment identity check application used
// between an EIR and a peer. Despite the historical package name (Swm), the
// wire protocol implemented here is 3GPP S13 (TS 29.272): application id
// 16777252 and command 324 (ME-Identity-Check-Request/Answer).
package swm

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/rs/zerolog/log"
)

// Application and command identifiers (3GPP S13, TS 29.272).
const (
	AppID = 16777252 // 3GPP S13

	CmdCodeESR = 324 // ME-Identity-Check-Request / Answer
)

// Equipment status values.
const (
	EquipmentStatusWhitelist = 0
	EquipmentStatusGreylist  = 1
	EquipmentStatusBlacklist = 2
)

// Result codes.
const (
	ResultCodeSuccess            = 2001
	ResultCodeLimitedSuccess     = 2002
	ResultCodeCommandUnsupported = 3001
	ResultCodeUnableToComply     = 3002
	ResultCodeInvalidAVPValue    = 3011
	ResultCodeEquipmentUnknown   = 5031
	ResultCodeUserUnknown        = 5030
)

// S13 AVP codes (TS 29.272).
const (
	AVPCodeTerminalInformation = 1401 // Grouped
	AVPCodeIMEI                = 1402 // OctetString
	AVPCodeSoftwareVersion     = 1403 // UTF8String
	AVPCodeEquipmentStatus     = 1445 // Enumerated
	AVPCodeIMEISV              = 20   // 3GPP-IMEISV, OctetString
)

// TerminalInformation describes the terminal reporting the IMEI.
type TerminalInformation struct {
	IMEI            string
	SoftwareVersion string
}

// ESR is an Equipment-Status-Request.
type ESR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	IMEI                string
	IMEISV              string
	TerminalInformation *TerminalInformation
	EquipmentStatus     uint32 // optional, used by EIR-initiated updates
}

// ESA is an Equipment-Status-Answer.
type ESA struct {
	SessionID       string
	ResultCode      uint32
	OriginHost      string
	OriginRealm     string
	IMEI            string
	IMEISV          string
	EquipmentStatus uint32
	ErrorMessage    string
}

// Encode serialises an ESR into AVPs.
func (e *ESR) Encode() ([]*avp.AVP, error) {
	if e.SessionID == "" {
		return nil, errors.New("swm: missing Session-Id")
	}
	if e.IMEI == "" && e.IMEISV == "" {
		return nil, errors.New("swm: missing IMEI/IMEISV")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, e.SessionID, true),
	}
	avps = append(avps, originAVPs(e.OriginHost, e.OriginRealm, e.DestinationRealm, e.DestinationHost)...)

	imei := e.IMEI
	softwareVersion := ""
	if e.TerminalInformation != nil {
		if e.TerminalInformation.IMEI != "" {
			imei = e.TerminalInformation.IMEI
		}
		softwareVersion = e.TerminalInformation.SoftwareVersion
	}

	var children []*avp.AVP
	if imei != "" {
		children = append(children, avp.NewVendorOctetStringAVP(AVPCodeIMEI, avp.VendorID3GPP, []byte(imei), true))
	}
	if softwareVersion != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(AVPCodeSoftwareVersion, avp.VendorID3GPP, softwareVersion, false))
	}
	if len(children) > 0 {
		avps = append(avps, avp.NewGroupedAVP(AVPCodeTerminalInformation, children, avp.VendorID3GPP, true))
	}
	if e.IMEISV != "" {
		avps = append(avps, avp.NewVendorOctetStringAVP(AVPCodeIMEISV, avp.VendorID3GPP, []byte(e.IMEISV), false))
	}
	return avps, nil
}

// DecodeESR decodes an ESR from AVPs.
func DecodeESR(avps []*avp.AVP) (*ESR, error) {
	e := &ESR{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			e.SessionID = a.GetString()
		case avp.AVPCodeOriginHost:
			e.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			e.OriginRealm = a.GetString()
		case avp.AVPCodeDestinationRealm:
			e.DestinationRealm = a.GetString()
		case avp.AVPCodeDestinationHost:
			e.DestinationHost = a.GetString()
		case AVPCodeIMEI:
			// Tolerate peers that send IMEI outside Terminal-Information.
			e.IMEI = a.GetString()
		case AVPCodeIMEISV:
			e.IMEISV = a.GetString()
		case AVPCodeEquipmentStatus:
			e.EquipmentStatus, _ = a.GetUnsigned32()
		case AVPCodeTerminalInformation:
			ti := &TerminalInformation{}
			for _, child := range a.Children {
				switch child.Code {
				case AVPCodeIMEI:
					ti.IMEI = child.GetString()
					e.IMEI = ti.IMEI
				case AVPCodeSoftwareVersion:
					ti.SoftwareVersion = child.GetString()
				case AVPCodeIMEISV:
					e.IMEISV = child.GetString()
				}
			}
			e.TerminalInformation = ti
		}
	}
	if e.SessionID == "" {
		return nil, errors.New("swm: invalid ESR")
	}
	if e.IMEI == "" && e.IMEISV == "" {
		return nil, errors.New("swm: missing IMEI/IMEISV")
	}
	return e, nil
}

// Encode serialises an ESA into AVPs.
func (e *ESA) Encode() ([]*avp.AVP, error) {
	if e.SessionID == "" {
		return nil, errors.New("swm: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, e.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, e.ResultCode, true),
	}
	avps = append(avps, originAVPs(e.OriginHost, e.OriginRealm, "", "")...)
	if e.IMEI != "" {
		avps = append(avps, avp.NewGroupedAVP(AVPCodeTerminalInformation, []*avp.AVP{
			avp.NewVendorOctetStringAVP(AVPCodeIMEI, avp.VendorID3GPP, []byte(e.IMEI), true),
		}, avp.VendorID3GPP, false))
	}
	if e.IMEISV != "" {
		avps = append(avps, avp.NewVendorOctetStringAVP(AVPCodeIMEISV, avp.VendorID3GPP, []byte(e.IMEISV), false))
	}
	if e.EquipmentStatus <= EquipmentStatusBlacklist {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeEquipmentStatus, avp.VendorID3GPP, e.EquipmentStatus, true))
	}
	if e.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, e.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeESA decodes an ESA from AVPs.
func DecodeESA(avps []*avp.AVP) (*ESA, error) {
	e := &ESA{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			e.SessionID = a.GetString()
		case avp.AVPCodeResultCode:
			e.ResultCode, _ = a.GetUnsigned32()
		case AVPCodeIMEI:
			e.IMEI = a.GetString()
		case AVPCodeIMEISV:
			e.IMEISV = a.GetString()
		case AVPCodeEquipmentStatus:
			e.EquipmentStatus, _ = a.GetUnsigned32()
		case AVPCodeTerminalInformation:
			for _, child := range a.Children {
				switch child.Code {
				case AVPCodeIMEI:
					e.IMEI = child.GetString()
				case AVPCodeIMEISV:
					e.IMEISV = child.GetString()
				}
			}
		case avp.AVPCodeErrorMessage:
			e.ErrorMessage = a.GetString()
		}
	}
	if e.SessionID == "" {
		return nil, errors.New("swm: invalid ESA")
	}
	return e, nil
}

func originAVPs(originHost, originRealm, destRealm, destHost string) []*avp.AVP {
	var avps []*avp.AVP
	if originHost != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, originHost, true))
	}
	if originRealm != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, originRealm, true))
	}
	if destRealm != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeDestinationRealm, destRealm, true))
	}
	if destHost != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeDestinationHost, destHost, false))
	}
	return avps
}

// CacheEntry is a cached equipment status.
type CacheEntry struct {
	Status    uint32
	ExpiresAt time.Time
}

// Cache is a small TTL cache for equipment status lookups.
type Cache struct {
	mu      sync.RWMutex
	entries map[string]CacheEntry
	ttl     time.Duration
	now     func() time.Time
}

// NewCache creates a cache with the given TTL.
func NewCache(ttl time.Duration) *Cache {
	return &Cache{entries: make(map[string]CacheEntry), ttl: ttl, now: time.Now}
}

// Get returns a cached status.
func (c *Cache) Get(imei string) (uint32, bool) {
	c.mu.RLock()
	entry, ok := c.entries[imei]
	c.mu.RUnlock()
	if !ok || c.now().After(entry.ExpiresAt) {
		return 0, false
	}
	return entry.Status, true
}

// Set stores a status.
func (c *Cache) Set(imei string, status uint32) {
	c.mu.Lock()
	c.entries[imei] = CacheEntry{Status: status, ExpiresAt: c.now().Add(c.ttl)}
	c.mu.Unlock()
}

// Invalidate removes a cached status.
func (c *Cache) Invalidate(imei string) {
	c.mu.Lock()
	delete(c.entries, imei)
	c.mu.Unlock()
}

// Size returns the number of cached entries.
func (c *Cache) Size() int {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return len(c.entries)
}

// ApplicationHandler is implemented by the EIR logic.
type ApplicationHandler interface {
	HandleESR(ctx context.Context, esr *ESR) (*ESA, error)
}

// Handler dispatches Swm requests and caches equipment status.
type Handler struct {
	peer    *base.Peer
	handler ApplicationHandler
	cache   *Cache
}

// NewHandler creates a Swm handler.
func NewHandler(peer *base.Peer, handler ApplicationHandler, cacheTTL time.Duration) *Handler {
	if cacheTTL <= 0 {
		cacheTTL = 24 * time.Hour
	}
	return &Handler{peer: peer, handler: handler, cache: NewCache(cacheTTL)}
}

// GetAppID implements the dispatcher contract.
func (h *Handler) GetAppID() uint32 { return AppID }

// GetSupportedCommands implements the dispatcher contract.
func (h *Handler) GetSupportedCommands() []uint32 { return []uint32{CmdCodeESR} }

// HandleAnswer processes an ESA.
func (h *Handler) HandleAnswer(_ context.Context, msg *base.Message) error {
	esa, err := DecodeESA(msg.AVPs)
	if err != nil {
		return err
	}
	if esa.ResultCode == ResultCodeSuccess && esa.IMEI != "" {
		h.cache.Set(esa.IMEI, esa.EquipmentStatus)
	}
	return nil
}

// HandleRequest processes an ESR.
func (h *Handler) HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error) {
	esr, err := DecodeESR(msg.AVPs)
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}

	key := esr.IMEI
	if key == "" {
		key = esr.IMEISV
	}
	if status, ok := h.cache.Get(key); ok {
		esa := &ESA{
			SessionID:       esr.SessionID,
			ResultCode:      ResultCodeSuccess,
			IMEI:            esr.IMEI,
			IMEISV:          esr.IMEISV,
			EquipmentStatus: status,
		}
		return h.encodeAnswer(msg, esa)
	}

	esa, err := h.handler.HandleESR(ctx, esr)
	if err != nil {
		log.Error().Err(err).Str("imei", esr.IMEI).Msg("swm: ESR handler error")
		return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
	}
	if esa.ResultCode == ResultCodeSuccess {
		h.cache.Set(key, esa.EquipmentStatus)
	}
	return h.encodeAnswer(msg, esa)
}

func (h *Handler) encodeAnswer(req *base.Message, esa *ESA) (*base.Message, error) {
	avps, err := esa.Encode()
	if err != nil {
		return h.errorAnswer(req, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	answer := h.peer.NewAnswer(req, esa.ResultCode)
	base.AppendAVPsUnique(answer, avps...)
	return answer, nil
}

func (h *Handler) errorAnswer(req *base.Message, resultCode uint32, msg string) *base.Message {
	answer := h.peer.NewAnswer(req, resultCode)
	if msg != "" {
		answer.AVPs = append(answer.AVPs, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, msg, false))
	}
	return answer
}

// Cache exposes the status cache.
func (h *Handler) Cache() *Cache { return h.cache }

// StatusName maps an equipment status to its name.
func StatusName(status uint32) string {
	switch status {
	case EquipmentStatusWhitelist:
		return "WHITE_LIST"
	case EquipmentStatusGreylist:
		return "GREY_LIST"
	case EquipmentStatusBlacklist:
		return "BLACK_LIST"
	default:
		return "UNKNOWN"
	}
}
