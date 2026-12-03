// Package gy implements the 3GPP Gy online charging application
// (TS 32.299) on top of the SIGMA Diameter base protocol.
package gy

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/rs/zerolog/log"
)

// Application and command identifiers.
const (
	AppID     = 16777239 // 3GPP Gy
	CmdCodeCC = 272      // CCR / CCA
)

// CC-Request-Type values (RFC 4006).
const (
	CCRequestTypeInitial = 1
	CCRequestTypeUpdate  = 2
	CCRequestTypeTerm    = 3
	CCRequestTypeEvent   = 4
)

// Result codes used by the Gy application.
const (
	ResultCodeSuccess               = 2001
	ResultCodeLimitedSuccess        = 2002
	ResultCodeRatingFailed          = 5031
	ResultCodeServiceNotAuthorized  = 5003
	ResultCodeInsufficientResources = 5014
	ResultCodeUnknownSessionID      = 5002
	ResultCodeInvalidAVPValue       = 3011
	ResultCodeUserUnknown           = 5030
)

// Gy / RFC 4006 AVP codes.
const (
	AVPCodeCCInputOctets                 = 412
	AVPCodeCCOutputOctets                = 414
	AVPCodeCCServiceSpecificUnits        = 417
	AVPCodeCCTime                        = 420
	AVPCodeCCTotalOctets                 = 421
	AVPCodeFinalUnitIndication           = 430
	AVPCodeGrantedServiceUnit            = 431
	AVPCodeRatingGroup                   = 432
	AVPCodeRedirectAddressType           = 433
	AVPCodeRedirectServer                = 434
	AVPCodeRedirectServerAddress         = 435
	AVPCodeFinalUnitAction               = 449
	AVPCodeRequestedServiceUnit          = 437
	AVPCodeServiceIdentifier             = 439
	AVPCodeSubscriptionID                = 443
	AVPCodeSubscriptionIDData            = 444
	AVPCodeSubscriptionIDType            = 450
	AVPCodeUsedServiceUnit               = 446
	AVPCodeValidityTime                  = 448
	AVPCodeMultipleServicesCreditControl = 456
	AVPCodeTimeQuotaThreshold            = 868
	AVPCodeVolumeQuotaThreshold          = 869
	AVPCodeQuotaHoldingTime              = 871
	AVPCodeReportingReason               = 872
	AVPCodeServiceInformation            = 873
	AVPCodePSInformation                 = 874
	AVPCodeQuotaConsumptionTime          = 881

	// 3GPP specific AVPs (vendor 10415).
	AVPCode3GPPIMSI                    = 1
	AVPCode3GPPChargingID              = 2
	AVPCode3GPPPDPType                 = 3
	AVPCode3GPPChargingCharacteristics = 13
	AVPCode3GPPMSISDN                  = 701
)

// Subscription-Id-Type values (RFC 4006).
const (
	SubscriptionIDTypeE164 = 0
	SubscriptionIDTypeIMSI = 1
	SubscriptionIDTypeSIP  = 2
	SubscriptionIDTypeNAI  = 3
)

// SubscriptionID represents the Subscription-Id grouped AVP.
type SubscriptionID struct {
	Type  uint32
	Value string
}

// ServiceUnit represents a Requested/Granted/Used-Service-Unit.
type ServiceUnit struct {
	TimeQuota       uint32 // seconds
	VolumeQuota     uint64 // total octets
	InputOctets     uint64
	OutputOctets    uint64
	ServiceSpecific uint64
}

// FinalUnitIndication describes the action to take when the final unit is
// consumed (RFC 4006 section 8.34).
type FinalUnitIndication struct {
	FinalUnitAction   uint32 // 0=TERMINATE, 1=REDIRECT, 2=RESTRICT_ACCESS
	RedirectServer    string
	RestrictionFilter string
}

// CCR is a Credit-Control-Request.
type CCR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	CCRequestType   uint32
	CCRequestNumber uint32

	SubscriptionID       *SubscriptionID
	RatingGroup          uint32
	ServiceIdentifier    uint32
	ServiceContextID     string
	RequestedServiceUnit *ServiceUnit
	UsedServiceUnit      *ServiceUnit
	MultipleServicesInd  bool
	RequestedAction      uint32
}

// CCA is a Credit-Control-Answer.
type CCA struct {
	SessionID       string
	ResultCode      uint32
	OriginHost      string
	OriginRealm     string
	CCRequestType   uint32
	CCRequestNumber uint32

	GrantedServiceUnit  *ServiceUnit
	RatingGroup         uint32
	ValidityTime        uint32
	QuotaHoldingTime    uint32
	FinalUnitIndication *FinalUnitIndication
	ReportingReason     uint32
	ErrorMessage        string
}

// QuotaGrant describes the quota granted for a rating group.
type QuotaGrant struct {
	RatingGroup       uint32
	ServiceIdentifier uint32
	TimeQuota         time.Duration
	VolumeQuota       uint64
	EventQuota        uint32
	ValidityTime      time.Time
	QuotaHoldingTime  time.Duration
	ReportingReason   uint32
}

// QuotaConsumption tracks usage against a grant.
type QuotaConsumption struct {
	RatingGroup uint32
	TimeUsed    time.Duration
	VolumeUsed  uint64
	EventsUsed  uint32
	LastUpdate  time.Time
}

// SessionState is the Gy credit-control session state.
type SessionState int

const (
	SessionStateIdle SessionState = iota
	SessionStateActive
	SessionStateTerminating
	SessionStateAborted
)

// String returns the textual state name.
func (s SessionState) String() string {
	switch s {
	case SessionStateIdle:
		return "IDLE"
	case SessionStateActive:
		return "ACTIVE"
	case SessionStateTerminating:
		return "TERMINATING"
	case SessionStateAborted:
		return "ABORTED"
	default:
		return "UNKNOWN"
	}
}

// Session is an active Gy credit-control session.
type Session struct {
	SessionID     string
	IMSI          string
	MSISDN        string
	State         SessionState
	RequestNumber uint32
	Grants        map[uint32]*QuotaGrant
	Consumption   map[uint32]*QuotaConsumption
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// QuotaManager tracks grants and consumption per session and rating group.
type QuotaManager struct {
	mu          sync.RWMutex
	grants      map[string]map[uint32]*QuotaGrant
	consumption map[string]map[uint32]*QuotaConsumption
	now         func() time.Time
}

// NewQuotaManager creates an empty quota manager.
func NewQuotaManager() *QuotaManager {
	return &QuotaManager{
		grants:      make(map[string]map[uint32]*QuotaGrant),
		consumption: make(map[string]map[uint32]*QuotaConsumption),
		now:         time.Now,
	}
}

// Grant stores a quota grant for a session/rating group.
func (m *QuotaManager) Grant(sessionID string, grant *QuotaGrant) error {
	if sessionID == "" {
		return errors.New("gy: empty session id")
	}
	if grant == nil {
		return errors.New("gy: nil quota grant")
	}
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.grants[sessionID] == nil {
		m.grants[sessionID] = make(map[uint32]*QuotaGrant)
		m.consumption[sessionID] = make(map[uint32]*QuotaConsumption)
	}
	m.grants[sessionID][grant.RatingGroup] = grant
	if m.consumption[sessionID][grant.RatingGroup] == nil {
		m.consumption[sessionID][grant.RatingGroup] = &QuotaConsumption{
			RatingGroup: grant.RatingGroup,
			LastUpdate:  m.now(),
		}
	}
	return nil
}

// GetGrant returns the current grant for a rating group.
func (m *QuotaManager) GetGrant(sessionID string, ratingGroup uint32) (*QuotaGrant, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	g, ok := m.grants[sessionID][ratingGroup]
	return g, ok
}

// Consume records usage and returns the resulting consumption. It fails when
// the requested usage exceeds the remaining quota.
func (m *QuotaManager) Consume(sessionID string, ratingGroup uint32, seconds time.Duration, volume uint64, events uint32) (*QuotaConsumption, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	grant, ok := m.grants[sessionID][ratingGroup]
	if !ok {
		return nil, fmt.Errorf("gy: no grant for session %s rating group %d", sessionID, ratingGroup)
	}
	consumption := m.consumption[sessionID][ratingGroup]
	if consumption == nil {
		consumption = &QuotaConsumption{RatingGroup: ratingGroup}
		m.consumption[sessionID][ratingGroup] = consumption
	}

	if grant.ValidityTime.IsZero() == false && m.now().After(grant.ValidityTime) {
		return nil, errors.New("gy: quota grant expired")
	}

	newTime := consumption.TimeUsed + seconds
	newVolume := consumption.VolumeUsed + volume
	newEvents := consumption.EventsUsed + events
	if grant.TimeQuota > 0 && newTime > grant.TimeQuota {
		return nil, errors.New("gy: time quota exceeded")
	}
	if grant.VolumeQuota > 0 && newVolume > grant.VolumeQuota {
		return nil, errors.New("gy: volume quota exceeded")
	}
	if grant.EventQuota > 0 && newEvents > grant.EventQuota {
		return nil, errors.New("gy: event quota exceeded")
	}

	consumption.TimeUsed = newTime
	consumption.VolumeUsed = newVolume
	consumption.EventsUsed = newEvents
	consumption.LastUpdate = m.now()

	snapshot := *consumption
	return &snapshot, nil
}

// Remaining returns the quota left for a rating group.
func (m *QuotaManager) Remaining(sessionID string, ratingGroup uint32) (time.Duration, uint64, uint32) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	grant, ok := m.grants[sessionID][ratingGroup]
	if !ok {
		return 0, 0, 0
	}
	consumption := m.consumption[sessionID][ratingGroup]
	if consumption == nil {
		return grant.TimeQuota, grant.VolumeQuota, grant.EventQuota
	}
	remainingTime := grant.TimeQuota - consumption.TimeUsed
	remainingVolume := uint64(0)
	if grant.VolumeQuota > consumption.VolumeUsed {
		remainingVolume = grant.VolumeQuota - consumption.VolumeUsed
	}
	remainingEvents := uint32(0)
	if grant.EventQuota > consumption.EventsUsed {
		remainingEvents = grant.EventQuota - consumption.EventsUsed
	}
	return remainingTime, remainingVolume, remainingEvents
}

// Release removes all state for a session.
func (m *QuotaManager) Release(sessionID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.grants, sessionID)
	delete(m.consumption, sessionID)
}

// Encode serialises the CCR into Diameter AVPs.
func (c *CCR) Encode() ([]*avp.AVP, error) {
	if c.SessionID == "" {
		return nil, errors.New("gy: missing Session-Id")
	}
	if c.CCRequestType == 0 {
		return nil, errors.New("gy: missing CC-Request-Type")
	}

	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, c.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeCCRequestType, c.CCRequestType, true),
		avp.NewUnsigned32AVP(avp.AVPCodeCCRequestNumber, c.CCRequestNumber, true),
	}
	if c.OriginHost != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, c.OriginHost, true))
	}
	if c.OriginRealm != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, c.OriginRealm, true))
	}
	if c.DestinationRealm != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeDestinationRealm, c.DestinationRealm, true))
	}
	if c.DestinationHost != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeDestinationHost, c.DestinationHost, false))
	}
	if c.ServiceContextID != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeServiceContextId, c.ServiceContextID, true))
	}
	if c.SubscriptionID != nil {
		avps = append(avps, encodeSubscriptionID(c.SubscriptionID))
	}
	if c.RatingGroup > 0 {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeRatingGroup, c.RatingGroup, true))
	}
	if c.ServiceIdentifier > 0 {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeServiceIdentifier, c.ServiceIdentifier, true))
	}
	if c.RequestedServiceUnit != nil {
		avps = append(avps, encodeServiceUnit(AVPCodeRequestedServiceUnit, c.RequestedServiceUnit))
	}
	if c.UsedServiceUnit != nil {
		avps = append(avps, encodeServiceUnit(AVPCodeUsedServiceUnit, c.UsedServiceUnit))
	}
	return avps, nil
}

// DecodeCCR decodes a CCR from Diameter AVPs.
func DecodeCCR(avps []*avp.AVP) (*CCR, error) {
	ccr := &CCR{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			ccr.SessionID = a.GetString()
		case avp.AVPCodeOriginHost:
			ccr.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			ccr.OriginRealm = a.GetString()
		case avp.AVPCodeDestinationRealm:
			ccr.DestinationRealm = a.GetString()
		case avp.AVPCodeDestinationHost:
			ccr.DestinationHost = a.GetString()
		case avp.AVPCodeCCRequestType:
			ccr.CCRequestType, _ = a.GetUnsigned32()
		case avp.AVPCodeCCRequestNumber:
			ccr.CCRequestNumber, _ = a.GetUnsigned32()
		case avp.AVPCodeServiceContextId:
			ccr.ServiceContextID = a.GetString()
		case AVPCodeSubscriptionID:
			ccr.SubscriptionID = decodeSubscriptionID(a)
		case AVPCodeRatingGroup:
			ccr.RatingGroup, _ = a.GetUnsigned32()
		case AVPCodeServiceIdentifier:
			ccr.ServiceIdentifier, _ = a.GetUnsigned32()
		case AVPCodeRequestedServiceUnit:
			ccr.RequestedServiceUnit = decodeServiceUnit(a)
		case AVPCodeUsedServiceUnit:
			ccr.UsedServiceUnit = decodeServiceUnit(a)
		}
	}
	if ccr.SessionID == "" {
		return nil, errors.New("gy: missing Session-Id")
	}
	if ccr.CCRequestType == 0 {
		return nil, errors.New("gy: missing CC-Request-Type")
	}
	return ccr, nil
}

// Encode serialises the CCA into Diameter AVPs.
func (c *CCA) Encode() ([]*avp.AVP, error) {
	if c.SessionID == "" {
		return nil, errors.New("gy: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, c.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, c.ResultCode, true),
		avp.NewUnsigned32AVP(avp.AVPCodeCCRequestType, c.CCRequestType, true),
		avp.NewUnsigned32AVP(avp.AVPCodeCCRequestNumber, c.CCRequestNumber, true),
	}
	if c.OriginHost != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeOriginHost, c.OriginHost, true))
	}
	if c.OriginRealm != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeOriginRealm, c.OriginRealm, true))
	}
	if c.GrantedServiceUnit != nil {
		avps = append(avps, encodeServiceUnit(AVPCodeGrantedServiceUnit, c.GrantedServiceUnit))
	}
	if c.RatingGroup > 0 {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeRatingGroup, c.RatingGroup, true))
	}
	if c.ValidityTime > 0 {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeValidityTime, c.ValidityTime, false))
	}
	if c.QuotaHoldingTime > 0 {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeQuotaHoldingTime, c.QuotaHoldingTime, false))
	}
	if c.ReportingReason > 0 {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeReportingReason, c.ReportingReason, false))
	}
	if c.FinalUnitIndication != nil {
		children := []*avp.AVP{
			avp.NewUnsigned32AVP(AVPCodeFinalUnitAction, c.FinalUnitIndication.FinalUnitAction, true),
		}
		if c.FinalUnitIndication.RedirectServer != "" {
			children = append(children, avp.NewGroupedAVP(AVPCodeRedirectServer, []*avp.AVP{
				avp.NewUnsigned32AVP(AVPCodeRedirectAddressType, 1, true), // SIP_URI
				avp.NewUTF8StringAVP(AVPCodeRedirectServerAddress, c.FinalUnitIndication.RedirectServer, true),
			}, 0, false))
		}
		avps = append(avps, avp.NewGroupedAVP(AVPCodeFinalUnitIndication, children, 0, false))
	}
	if c.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, c.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeCCA decodes a CCA from Diameter AVPs.
func DecodeCCA(avps []*avp.AVP) (*CCA, error) {
	cca := &CCA{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			cca.SessionID = a.GetString()
		case avp.AVPCodeResultCode:
			cca.ResultCode, _ = a.GetUnsigned32()
		case avp.AVPCodeOriginHost:
			cca.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			cca.OriginRealm = a.GetString()
		case avp.AVPCodeCCRequestType:
			cca.CCRequestType, _ = a.GetUnsigned32()
		case avp.AVPCodeCCRequestNumber:
			cca.CCRequestNumber, _ = a.GetUnsigned32()
		case AVPCodeGrantedServiceUnit:
			cca.GrantedServiceUnit = decodeServiceUnit(a)
		case AVPCodeRatingGroup:
			cca.RatingGroup, _ = a.GetUnsigned32()
		case AVPCodeValidityTime:
			cca.ValidityTime, _ = a.GetUnsigned32()
		case AVPCodeQuotaHoldingTime:
			cca.QuotaHoldingTime, _ = a.GetUnsigned32()
		case AVPCodeReportingReason:
			cca.ReportingReason, _ = a.GetUnsigned32()
		case avp.AVPCodeErrorMessage:
			cca.ErrorMessage = a.GetString()
		}
	}
	if cca.SessionID == "" {
		return nil, errors.New("gy: missing Session-Id")
	}
	return cca, nil
}

func encodeSubscriptionID(sub *SubscriptionID) *avp.AVP {
	return avp.NewGroupedAVP(AVPCodeSubscriptionID, []*avp.AVP{
		avp.NewUnsigned32AVP(AVPCodeSubscriptionIDType, sub.Type, true),
		avp.NewUTF8StringAVP(AVPCodeSubscriptionIDData, sub.Value, true),
	}, 0, true)
}

func decodeSubscriptionID(a *avp.AVP) *SubscriptionID {
	sub := &SubscriptionID{}
	for _, child := range a.Children {
		switch child.Code {
		case AVPCodeSubscriptionIDType:
			sub.Type, _ = child.GetUnsigned32()
		case AVPCodeSubscriptionIDData:
			sub.Value = child.GetString()
		}
	}
	return sub
}

func encodeServiceUnit(code uint32, u *ServiceUnit) *avp.AVP {
	var children []*avp.AVP
	if u.TimeQuota > 0 {
		children = append(children, avp.NewUnsigned32AVP(AVPCodeCCTime, u.TimeQuota, false))
	}
	if u.VolumeQuota > 0 {
		children = append(children, avp.NewUnsigned64AVP(AVPCodeCCTotalOctets, u.VolumeQuota, false))
	}
	if u.InputOctets > 0 {
		children = append(children, avp.NewUnsigned64AVP(AVPCodeCCInputOctets, u.InputOctets, false))
	}
	if u.OutputOctets > 0 {
		children = append(children, avp.NewUnsigned64AVP(AVPCodeCCOutputOctets, u.OutputOctets, false))
	}
	if u.ServiceSpecific > 0 {
		children = append(children, avp.NewUnsigned64AVP(AVPCodeCCServiceSpecificUnits, u.ServiceSpecific, false))
	}
	return avp.NewGroupedAVP(code, children, 0, true)
}

func decodeServiceUnit(a *avp.AVP) *ServiceUnit {
	u := &ServiceUnit{}
	for _, child := range a.Children {
		switch child.Code {
		case AVPCodeCCTime:
			v, _ := child.GetUnsigned32()
			u.TimeQuota = v
		case AVPCodeCCTotalOctets:
			u.VolumeQuota, _ = child.GetUnsigned64()
		case AVPCodeCCInputOctets:
			u.InputOctets, _ = child.GetUnsigned64()
		case AVPCodeCCOutputOctets:
			u.OutputOctets, _ = child.GetUnsigned64()
		case AVPCodeCCServiceSpecificUnits:
			u.ServiceSpecific, _ = child.GetUnsigned64()
		}
	}
	return u
}

// ApplicationHandler is implemented by the charging application logic.
type ApplicationHandler interface {
	HandleCCRInitial(ctx context.Context, ccr *CCR) (*CCA, error)
	HandleCCRUpdate(ctx context.Context, session *Session, ccr *CCR) (*CCA, error)
	HandleCCRTerminate(ctx context.Context, session *Session, ccr *CCR) (*CCA, error)
}

// Handler processes Gy CCR requests and keeps session state.
type Handler struct {
	peer     *base.Peer
	handler  ApplicationHandler
	sessions map[string]*Session
	quotas   *QuotaManager
	mu       sync.RWMutex
}

// NewHandler creates a Gy application handler.
func NewHandler(peer *base.Peer, handler ApplicationHandler) *Handler {
	return &Handler{
		peer:     peer,
		handler:  handler,
		sessions: make(map[string]*Session),
		quotas:   NewQuotaManager(),
	}
}

// GetAppID implements the dispatcher application handler contract.
func (h *Handler) GetAppID() uint32 { return AppID }

// GetSupportedCommands implements the dispatcher application handler contract.
func (h *Handler) GetSupportedCommands() []uint32 { return []uint32{CmdCodeCC} }

// HandleAnswer processes an incoming CCA.
func (h *Handler) HandleAnswer(_ context.Context, msg *base.Message) error {
	cca, err := DecodeCCA(msg.AVPs)
	if err != nil {
		return err
	}
	if cca.ResultCode != ResultCodeSuccess && cca.ResultCode != ResultCodeLimitedSuccess {
		h.mu.Lock()
		if s := h.sessions[cca.SessionID]; s != nil {
			s.State = SessionStateAborted
			s.UpdatedAt = time.Now()
		}
		h.mu.Unlock()
	}
	return nil
}

// HandleRequest processes an incoming CCR.
func (h *Handler) HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error) {
	ccr, err := DecodeCCR(msg.AVPs)
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}

	var cca *CCA
	switch ccr.CCRequestType {
	case CCRequestTypeInitial, CCRequestTypeEvent:
		h.mu.Lock()
		existing := h.sessions[ccr.SessionID]
		h.mu.Unlock()
		if existing != nil && ccr.CCRequestType == CCRequestTypeInitial {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, "session already exists"), nil
		}
		cca, err = h.handler.HandleCCRInitial(ctx, ccr)
		if err == nil && cca.ResultCode == ResultCodeSuccess {
			session := &Session{
				SessionID:   ccr.SessionID,
				State:       SessionStateActive,
				Grants:      make(map[uint32]*QuotaGrant),
				Consumption: make(map[uint32]*QuotaConsumption),
				CreatedAt:   time.Now(),
				UpdatedAt:   time.Now(),
			}
			if ccr.SubscriptionID != nil {
				if ccr.SubscriptionID.Type == SubscriptionIDTypeIMSI {
					session.IMSI = ccr.SubscriptionID.Value
				} else if ccr.SubscriptionID.Type == SubscriptionIDTypeE164 {
					session.MSISDN = ccr.SubscriptionID.Value
				}
			}
			h.mu.Lock()
			h.sessions[ccr.SessionID] = session
			h.mu.Unlock()
			h.storeGrant(session.SessionID, cca)
		}

	case CCRequestTypeUpdate:
		session := h.getSession(ccr.SessionID)
		if session == nil {
			return h.errorAnswer(msg, ResultCodeUnknownSessionID, "session not found"), nil
		}
		cca, err = h.handler.HandleCCRUpdate(ctx, session, ccr)
		if err == nil {
			h.storeGrant(session.SessionID, cca)
		}

	case CCRequestTypeTerm:
		session := h.getSession(ccr.SessionID)
		if session == nil {
			return h.errorAnswer(msg, ResultCodeUnknownSessionID, "session not found"), nil
		}
		h.mu.Lock()
		session.State = SessionStateTerminating
		session.UpdatedAt = time.Now()
		h.mu.Unlock()
		cca, err = h.handler.HandleCCRTerminate(ctx, session, ccr)
		if err == nil && cca.ResultCode == ResultCodeSuccess {
			h.mu.Lock()
			delete(h.sessions, ccr.SessionID)
			h.mu.Unlock()
			h.quotas.Release(ccr.SessionID)
		}

	default:
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, "invalid CC-Request-Type"), nil
	}

	if err != nil {
		log.Error().Err(err).Str("session", ccr.SessionID).Msg("gy: handler error")
		return h.errorAnswer(msg, ResultCodeRatingFailed, err.Error()), nil
	}
	if cca == nil {
		return h.errorAnswer(msg, ResultCodeRatingFailed, "empty answer"), nil
	}

	return h.encodeAnswer(msg, cca)
}

func (h *Handler) storeGrant(sessionID string, cca *CCA) {
	if cca == nil || cca.GrantedServiceUnit == nil {
		return
	}
	grant := &QuotaGrant{
		RatingGroup:      cca.RatingGroup,
		TimeQuota:        time.Duration(cca.GrantedServiceUnit.TimeQuota) * time.Second,
		VolumeQuota:      cca.GrantedServiceUnit.VolumeQuota,
		QuotaHoldingTime: time.Duration(cca.QuotaHoldingTime) * time.Second,
		ReportingReason:  cca.ReportingReason,
	}
	if cca.ValidityTime > 0 {
		grant.ValidityTime = time.Now().Add(time.Duration(cca.ValidityTime) * time.Second)
	}
	if err := h.quotas.Grant(sessionID, grant); err != nil {
		log.Warn().Err(err).Str("session", sessionID).Msg("gy: failed to store quota grant")
	}
}

func (h *Handler) encodeAnswer(req *base.Message, cca *CCA) (*base.Message, error) {
	avps, err := cca.Encode()
	if err != nil {
		return h.errorAnswer(req, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	answer := h.peer.NewAnswer(req, cca.ResultCode)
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

func (h *Handler) getSession(sessionID string) *Session {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sessions[sessionID]
}

// GetSession returns a session by id.
func (h *Handler) GetSession(sessionID string) (*Session, bool) {
	s := h.getSession(sessionID)
	return s, s != nil
}

// Quotas exposes the quota manager.
func (h *Handler) Quotas() *QuotaManager { return h.quotas }

// SessionCount returns the number of tracked sessions.
func (h *Handler) SessionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.sessions)
}
