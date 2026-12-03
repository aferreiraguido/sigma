package gx

import (
	"context"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/rs/zerolog/log"
)

// Gx Application Constants (3GPP TS 29.212)
const (
	AppID = 16777238 // 3GPP Gx

	// Command Codes
	CmdCodeCCR = 272 // Credit-Control-Request
	CmdCodeCCA = 272 // Credit-Control-Answer

	// CC-Request-Type
	CCRequestTypeInitial = 1
	CCRequestTypeUpdate  = 2
	CCRequestTypeTerm    = 3
	CCRequestTypeEvent   = 4

	// CC-Session-Failover
	CCSessionFailoverNotSupported = 0
	CCSessionFailoverSupported    = 1

	// Result Codes
	ResultCodeSuccess               = 2001
	ResultCodeLimitedSuccess        = 2002
	ResultCodeDiameterErrorUser     = 5010
	ResultCodeRatingFailed          = 5031
	ResultCodeServiceNotAuthorized  = 5003
	ResultCodeInsufficientResources = 5014
	ResultCodeUnknownSessionId      = 5002
	ResultCodeInvalidAVPValue       = 3011
)

// CCR represents Credit-Control-Request
type CCR struct {
	SessionID           string
	OriginHost          string
	OriginRealm         string
	DestinationRealm    string
	DestinationHost     string
	CCRequestType       uint32
	CCRequestNumber     uint32
	SubscriptionID      *SubscriptionID
	FramedIPAddress     []byte
	FramedIPv6Prefix    []byte
	CalledStationID     string
	RATType             uint32
	UserLocationInfo    []byte
	UserEquipmentInfo   *UserEquipmentInfo
	QoSInformation      *QoSInformation
	ChargingRuleInstall []*ChargingRuleDefinition
	ChargingRuleRemove  []string
	EventTrigger        []uint32
	ServiceContextID    string
}

// CCA represents Credit-Control-Answer
type CCA struct {
	SessionID           string
	ResultCode          uint32
	OriginHost          string
	OriginRealm         string
	CCRequestType       uint32
	CCRequestNumber     uint32
	ChargingRuleInstall []*ChargingRuleDefinition
	ChargingRuleRemove  []string
	EventTrigger        []uint32
	QoSInformation      *QoSInformation
	FailedAVP           []*avp.AVP
}

// SubscriptionID represents Subscription-Id AVP
type SubscriptionID struct {
	Type  uint32 // 0=END_USER_E164, 1=END_USER_IMSI, 2=END_USER_SIP_URI, 3=END_USER_NAI
	Value string
}

// UserEquipmentInfo represents User-Equipment-Info AVP
type UserEquipmentInfo struct {
	Type  uint32 // 0=IMEISV, 1=MAC, 2=EUI64, 3=IMEI, 4=PRIMARY_MEID
	Value []byte
}

// QoSInformation represents QoS-Information AVP
type QoSInformation struct {
	QCI                      uint32
	MaxRequestedBandwidthUL  uint64
	MaxRequestedBandwidthDL  uint64
	GuaranteedBitrateUL      uint64
	GuaranteedBitrateDL      uint64
	APNAggregateMaxBitrateUL uint64
	APNAggregateMaxBitrateDL uint64
}

// ChargingRuleDefinition represents Charging-Rule-Definition AVP
type ChargingRuleDefinition struct {
	ChargingRuleName     string
	ChargingRuleBaseName string
	Precedence           uint32
	FlowInformation      []*FlowInformation
	FlowStatus           uint32 // 0=ENABLED, 1=DISABLED, 2=REMOVED
	MonitoringKey        string
	QoSInformation       *QoSInformation
	ChargingRuleReport   []*ChargingRuleReport
}

// FlowInformation represents Flow-Information AVP
type FlowInformation struct {
	FlowDescription string
	FlowDirection   uint32 // 0=UNSPECIFIED, 1=DOWNLINK, 2=UPLINK, 3=BIDIRECTIONAL
	FlowStatus      uint32
	FlowUsage       uint32 // 0=NO_INFORMATION, 1=RTCP, 2=RTP
}

// ChargingRuleReport represents Charging-Rule-Report AVP
type ChargingRuleReport struct {
	ChargingRuleName string
	PCCRuleStatus    uint32 // 0=ACTIVE, 1=INACTIVE, 2=TEMP_INACTIVE
	RuleFailureCode  uint32
	BearerID         []uint32
}

// GxSession represents a Gx session
type GxSession struct {
	SessionID string
	IMSI      string
	MSISDN    string
	IPAddress string
	APN       string
	RATType   uint32
	State     SessionState
	Rules     map[string]*ChargingRuleDefinition
	CreatedAt time.Time
	UpdatedAt time.Time
}

// SessionState represents Gx session state
type SessionState int

const (
	SessionStateInitial SessionState = iota
	SessionStateActive
	SessionStateTerminating
	SessionStateTerminated
)

// GxHandler handles Gx messages
type GxHandler struct {
	peer     *base.Peer
	sessions map[string]*GxSession
	mu       sync.RWMutex
	handler  GxApplicationHandler
}

// GxApplicationHandler defines the interface for application-specific handling
type GxApplicationHandler interface {
	HandleCCRInitial(ctx context.Context, ccr *CCR) (*CCA, error)
	HandleCCRUpdate(ctx context.Context, session *GxSession, ccr *CCR) (*CCA, error)
	HandleCCRTerminate(ctx context.Context, session *GxSession, ccr *CCR) (*CCA, error)
}

// NewGxHandler creates a new Gx handler
func NewGxHandler(peer *base.Peer, handler GxApplicationHandler) *GxHandler {
	return &GxHandler{
		peer:     peer,
		sessions: make(map[string]*GxSession),
		handler:  handler,
	}
}

// GetAppID implements the Diameter dispatcher application contract.
func (h *GxHandler) GetAppID() uint32 { return AppID }

// HandleRequest implements the Diameter dispatcher application contract.
func (h *GxHandler) HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error) {
	return h.HandleCCR(ctx, msg)
}

// HandleAnswer implements the Diameter dispatcher application contract. Gx is
// request/answer oriented on the server side, so answers are ignored.
func (h *GxHandler) HandleAnswer(context.Context, *base.Message) error { return nil }

// HandleCCR handles incoming CCR
func (h *GxHandler) HandleCCR(ctx context.Context, msg *base.Message) (*base.Message, error) {
	ccr, err := h.decodeCCR(msg)
	if err != nil {
		return h.createErrorAnswer(msg, ResultCodeDiameterErrorUser, "Failed to decode CCR"), err
	}

	var cca *CCA
	var session *GxSession

	h.mu.Lock()
	session = h.sessions[ccr.SessionID]
	h.mu.Unlock()

	switch ccr.CCRequestType {
	case CCRequestTypeInitial:
		if session != nil {
			return h.createErrorAnswer(msg, ResultCodeDiameterErrorUser, "Session already exists"), nil
		}
		cca, err = h.handler.HandleCCRInitial(ctx, ccr)
		if err == nil && cca.ResultCode == ResultCodeSuccess {
			imsi := ""
			if ccr.SubscriptionID != nil {
				imsi = ccr.SubscriptionID.Value
			}
			session = &GxSession{
				SessionID: ccr.SessionID,
				IMSI:      imsi,
				State:     SessionStateActive,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
			h.mu.Lock()
			h.sessions[ccr.SessionID] = session
			h.mu.Unlock()
		}

	case CCRequestTypeUpdate:
		if session == nil {
			return h.createErrorAnswer(msg, ResultCodeUnknownSessionId, "Session not found"), nil
		}
		cca, err = h.handler.HandleCCRUpdate(ctx, session, ccr)

	case CCRequestTypeTerm:
		if session == nil {
			return h.createErrorAnswer(msg, ResultCodeUnknownSessionId, "Session not found"), nil
		}
		cca, err = h.handler.HandleCCRTerminate(ctx, session, ccr)
		if err == nil && cca.ResultCode == ResultCodeSuccess {
			h.mu.Lock()
			delete(h.sessions, ccr.SessionID)
			h.mu.Unlock()
		}

	default:
		return h.createErrorAnswer(msg, ResultCodeInvalidAVPValue, "Invalid CC-Request-Type"), nil
	}

	if err != nil {
		log.Error().Err(err).Str("session", ccr.SessionID).Msg("Gx handler error")
		return h.createErrorAnswer(msg, ResultCodeDiameterErrorUser, err.Error()), nil
	}

	return h.encodeCCA(msg, cca)
}

// decodeCCR decodes CCR from Diameter message
func (h *GxHandler) decodeCCR(msg *base.Message) (*CCR, error) {
	ccr := &CCR{}

	for _, a := range msg.AVPs {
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
		case avp.AVPCodeSubscriptionId:
			ccr.SubscriptionID = h.decodeSubscriptionID(a)
		case avp.AVPCodeFramedIPAddress:
			ccr.FramedIPAddress = a.Data
		case avp.AVPCodeFramedIPv6Prefix:
			ccr.FramedIPv6Prefix = a.Data
		case avp.AVPCodeCalledStationId:
			ccr.CalledStationID = a.GetString()
		case avp.AVPCode3GPPRATType:
			ccr.RATType, _ = a.GetUnsigned32()
		case avp.AVPCode3GPPUserLocationInfo:
			ccr.UserLocationInfo = a.Data
		case avp.AVPCodeUserEquipmentInfo:
			ccr.UserEquipmentInfo = h.decodeUserEquipmentInfo(a)
		case avp.AVPCodeQoSInformation:
			ccr.QoSInformation = h.decodeQoSInformation(a)
		case avp.AVPCodeChargingRuleInstall:
			for _, child := range a.Children {
				if child.Code == avp.AVPCodeChargingRuleDefinition {
					ccr.ChargingRuleInstall = append(ccr.ChargingRuleInstall, h.decodeChargingRuleDefinition(child))
				}
			}
		case avp.AVPCodeChargingRuleRemove:
			for _, child := range a.Children {
				switch child.Code {
				case avp.AVPCodeChargingRuleName, avp.AVPCodeChargingRuleBaseName:
					ccr.ChargingRuleRemove = append(ccr.ChargingRuleRemove, child.GetString())
				}
			}
		case avp.AVPCodeEventTrigger:
			val, _ := a.GetUnsigned32()
			ccr.EventTrigger = append(ccr.EventTrigger, val)
		case avp.AVPCodeServiceContextId:
			ccr.ServiceContextID = a.GetString()
		}
	}

	return ccr, nil
}

// decodeSubscriptionID decodes Subscription-Id grouped AVP
func (h *GxHandler) decodeSubscriptionID(a *avp.AVP) *SubscriptionID {
	sub := &SubscriptionID{}
	for _, child := range a.Children {
		switch child.Code {
		case avp.AVPCodeSubscriptionIdType:
			sub.Type, _ = child.GetUnsigned32()
		case avp.AVPCodeSubscriptionIdData:
			sub.Value = child.GetString()
		}
	}
	return sub
}

// decodeUserEquipmentInfo decodes User-Equipment-Info grouped AVP
func (h *GxHandler) decodeUserEquipmentInfo(a *avp.AVP) *UserEquipmentInfo {
	uei := &UserEquipmentInfo{}
	for _, child := range a.Children {
		switch child.Code {
		case avp.AVPCodeUserEquipmentInfoType:
			uei.Type, _ = child.GetUnsigned32()
		case avp.AVPCodeUserEquipmentInfoValue:
			uei.Value = child.Data
		}
	}
	return uei
}

// decodeQoSInformation decodes QoS-Information grouped AVP
func (h *GxHandler) decodeQoSInformation(a *avp.AVP) *QoSInformation {
	qos := &QoSInformation{}
	for _, child := range a.Children {
		switch child.Code {
		case avp.AVPCodeQCI:
			qos.QCI, _ = child.GetUnsigned32()
		case avp.AVPCodeMaxRequestedBandwidthUL:
			v, _ := child.GetUnsigned32()
			qos.MaxRequestedBandwidthUL = uint64(v)
		case avp.AVPCodeMaxRequestedBandwidthDL:
			v, _ := child.GetUnsigned32()
			qos.MaxRequestedBandwidthDL = uint64(v)
		case avp.AVPCodeGuaranteedBitrateUL:
			v, _ := child.GetUnsigned32()
			qos.GuaranteedBitrateUL = uint64(v)
		case avp.AVPCodeGuaranteedBitrateDL:
			v, _ := child.GetUnsigned32()
			qos.GuaranteedBitrateDL = uint64(v)
		case avp.AVPCodeAPNAggregateMaxBitrateUL:
			v, _ := child.GetUnsigned32()
			qos.APNAggregateMaxBitrateUL = uint64(v)
		case avp.AVPCodeAPNAggregateMaxBitrateDL:
			v, _ := child.GetUnsigned32()
			qos.APNAggregateMaxBitrateDL = uint64(v)
		}
	}
	return qos
}

// decodeChargingRuleDefinition decodes Charging-Rule-Definition grouped AVP
func (h *GxHandler) decodeChargingRuleDefinition(a *avp.AVP) *ChargingRuleDefinition {
	crd := &ChargingRuleDefinition{}
	for _, child := range a.Children {
		switch child.Code {
		case avp.AVPCodeChargingRuleName:
			crd.ChargingRuleName = child.GetString()
		case avp.AVPCodeChargingRuleBaseName:
			crd.ChargingRuleBaseName = child.GetString()
		case avp.AVPCodePrecedence:
			crd.Precedence, _ = child.GetUnsigned32()
		case avp.AVPCodeFlowInformation:
			crd.FlowInformation = append(crd.FlowInformation, h.decodeFlowInformation(child))
		case avp.AVPCodeFlowStatus:
			crd.FlowStatus, _ = child.GetUnsigned32()
		case avp.AVPCodeMonitoringKey:
			crd.MonitoringKey = child.GetString()
		case avp.AVPCodeQoSInformation:
			crd.QoSInformation = h.decodeQoSInformation(child)
		}
	}
	return crd
}

// decodeFlowInformation decodes Flow-Information grouped AVP
func (h *GxHandler) decodeFlowInformation(a *avp.AVP) *FlowInformation {
	fi := &FlowInformation{}
	for _, child := range a.Children {
		switch child.Code {
		case avp.AVPCodeFlowDescription:
			fi.FlowDescription = child.GetString()
		case avp.AVPCodeFlowDirection:
			fi.FlowDirection, _ = child.GetUnsigned32()
		}
	}
	return fi
}

// encodeCCA encodes CCA to Diameter message
func (h *GxHandler) encodeCCA(req *base.Message, cca *CCA) (*base.Message, error) {
	answer := h.peer.NewAnswer(req, cca.ResultCode)
	answer.AVPs = append(answer.AVPs,
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, cca.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeCCRequestType, cca.CCRequestType, true),
		avp.NewUnsigned32AVP(avp.AVPCodeCCRequestNumber, cca.CCRequestNumber, true),
	)

	if len(cca.ChargingRuleInstall) > 0 {
		definitions := make([]*avp.AVP, 0, len(cca.ChargingRuleInstall))
		for _, rule := range cca.ChargingRuleInstall {
			definitions = append(definitions, h.encodeChargingRuleDefinition(rule))
		}
		answer.AVPs = append(answer.AVPs,
			avp.NewGroupedAVP(avp.AVPCodeChargingRuleInstall, definitions, avp.VendorID3GPP, true))
	}

	if len(cca.ChargingRuleRemove) > 0 {
		names := make([]*avp.AVP, 0, len(cca.ChargingRuleRemove))
		for _, name := range cca.ChargingRuleRemove {
			names = append(names, avp.NewVendorUTF8StringAVP(avp.AVPCodeChargingRuleName, avp.VendorID3GPP, name, true))
		}
		answer.AVPs = append(answer.AVPs,
			avp.NewGroupedAVP(avp.AVPCodeChargingRuleRemove, names, avp.VendorID3GPP, true))
	}

	for _, trigger := range cca.EventTrigger {
		answer.AVPs = append(answer.AVPs,
			avp.NewVendorUnsigned32AVP(avp.AVPCodeEventTrigger, avp.VendorID3GPP, trigger, true))
	}

	if cca.QoSInformation != nil {
		answer.AVPs = append(answer.AVPs, h.encodeQoSInformation(cca.QoSInformation))
	}

	for _, failed := range cca.FailedAVP {
		answer.AVPs = append(answer.AVPs, avp.NewGroupedAVP(avp.AVPCodeFailedAVP, []*avp.AVP{failed}, 0, true))
	}

	return answer, nil
}

// encodeChargingRuleDefinition encodes Charging-Rule-Definition
func (h *GxHandler) encodeChargingRuleDefinition(crd *ChargingRuleDefinition) *avp.AVP {
	var children []*avp.AVP

	if crd.ChargingRuleName != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(avp.AVPCodeChargingRuleName, avp.VendorID3GPP, crd.ChargingRuleName, true))
	}
	if crd.ChargingRuleBaseName != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(avp.AVPCodeChargingRuleBaseName, avp.VendorID3GPP, crd.ChargingRuleBaseName, false))
	}
	if crd.Precedence > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodePrecedence, avp.VendorID3GPP, crd.Precedence, true))
	}
	for _, fi := range crd.FlowInformation {
		children = append(children, h.encodeFlowInformation(fi))
	}
	if crd.FlowStatus > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeFlowStatus, avp.VendorID3GPP, crd.FlowStatus, true))
	}
	if crd.MonitoringKey != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(avp.AVPCodeMonitoringKey, avp.VendorID3GPP, crd.MonitoringKey, false))
	}
	if crd.QoSInformation != nil {
		children = append(children, h.encodeQoSInformation(crd.QoSInformation))
	}

	return avp.NewGroupedAVP(avp.AVPCodeChargingRuleDefinition, children, avp.VendorID3GPP, true)
}

// encodeFlowInformation encodes Flow-Information
func (h *GxHandler) encodeFlowInformation(fi *FlowInformation) *avp.AVP {
	var children []*avp.AVP
	if fi.FlowDescription != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(avp.AVPCodeFlowDescription, avp.VendorID3GPP, fi.FlowDescription, true))
	}
	if fi.FlowDirection > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeFlowDirection, avp.VendorID3GPP, fi.FlowDirection, false))
	}
	return avp.NewGroupedAVP(avp.AVPCodeFlowInformation, children, avp.VendorID3GPP, true)
}

// encodeQoSInformation encodes QoS-Information
func (h *GxHandler) encodeQoSInformation(qos *QoSInformation) *avp.AVP {
	var children []*avp.AVP
	if qos.QCI > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeQCI, avp.VendorID3GPP, qos.QCI, true))
	}
	if qos.MaxRequestedBandwidthUL > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeMaxRequestedBandwidthUL, avp.VendorID3GPP, uint32(qos.MaxRequestedBandwidthUL), false))
	}
	if qos.MaxRequestedBandwidthDL > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeMaxRequestedBandwidthDL, avp.VendorID3GPP, uint32(qos.MaxRequestedBandwidthDL), false))
	}
	if qos.GuaranteedBitrateUL > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeGuaranteedBitrateUL, avp.VendorID3GPP, uint32(qos.GuaranteedBitrateUL), false))
	}
	if qos.GuaranteedBitrateDL > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeGuaranteedBitrateDL, avp.VendorID3GPP, uint32(qos.GuaranteedBitrateDL), false))
	}
	if qos.APNAggregateMaxBitrateUL > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeAPNAggregateMaxBitrateUL, avp.VendorID3GPP, uint32(qos.APNAggregateMaxBitrateUL), false))
	}
	if qos.APNAggregateMaxBitrateDL > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(avp.AVPCodeAPNAggregateMaxBitrateDL, avp.VendorID3GPP, uint32(qos.APNAggregateMaxBitrateDL), false))
	}
	return avp.NewGroupedAVP(avp.AVPCodeQoSInformation, children, avp.VendorID3GPP, true)
}

// createErrorAnswer creates an error answer
func (h *GxHandler) createErrorAnswer(req *base.Message, resultCode uint32, msg string) *base.Message {
	answer := h.peer.NewAnswer(req, resultCode)
	if msg != "" {
		answer.AVPs = append(answer.AVPs, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, msg, false))
	}
	return answer
}

// GetSession returns a Gx session by ID
func (h *GxHandler) GetSession(sessionID string) (*GxSession, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	session, ok := h.sessions[sessionID]
	return session, ok
}

// RemoveSession removes a Gx session
func (h *GxHandler) RemoveSession(sessionID string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.sessions, sessionID)
}
