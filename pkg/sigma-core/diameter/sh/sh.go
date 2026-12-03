// Package sh implements the 3GPP Sh application (TS 29.328) used between
// application servers and the HSS for transparent and non-transparent user
// data access.
package sh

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
	AppID = 16777217 // 3GPP Sh

	CmdCodeUDR = 306 // User-Data-Request / Answer
	CmdCodePUR = 307 // Profile-Update-Request / Answer
	CmdCodeSNR = 308 // Subscribe-Notifications-Request / Answer
	CmdCodePNR = 309 // Push-Notification-Request / Answer
)

// Data-Reference values (TS 29.328).
const (
	DataReferenceRepositoryData        = 0
	DataReferenceIMSUserState          = 1
	DataReferenceSCSF                  = 2
	DataReferenceInitialFilterCriteria = 3
	DataReferenceLocationInformation   = 4
	DataReferenceUserState             = 5
	DataReferenceChargingInfo          = 6
	DataReferenceMSISDN                = 7
	DataReferencePSIActivation         = 8
	DataReferenceDSAI                  = 9
	DataReferenceUEReachability        = 10
	DataReferenceUserIdentity          = 11
	DataReferenceAliasedPublicIdentity = 12
)

// Result codes.
const (
	ResultCodeSuccess               = 2001
	ResultCodeLimitedSuccess        = 2002
	ResultCodeCommandUnsupported    = 3001
	ResultCodeUnableToComply        = 3002
	ResultCodeInvalidAVPValue       = 3011
	ResultCodeUnknownSessionID      = 3012
	ResultCodeUserUnknown           = 5001
	ResultCodeIdentitiesDontMatch   = 5002
	ResultCodeAuthorizationRejected = 5004
	ResultCodeUserDataNotAvailable  = 5005
	ResultCodeServiceNotAuthorized  = 5006
)

// Sh AVP codes (TS 29.328). Note that Sh User-Data (702) differs from the
// Cx User-Data AVP (606).
const (
	AVPCodeUserIdentity       = 700
	AVPCodeMSISDN             = 701
	AVPCodeUserData           = 702
	AVPCodeDataReference      = 703
	AVPCodeServiceIndication  = 704
	AVPCodeSubsReqType        = 705
	AVPCodeExpiryTime         = 709
	AVPCodeSendDataIndication = 710
	AVPCodeDSAITag            = 711
	AVPCodeRequestedNodes     = 713
	AVPCodeRepositoryData     = 715

	AVPCodePublicIdentity      = 601
	AVPCodeVisitedNetworkID    = 600
	AVPCodeServerName          = 602
	AVPCodeServerCapabilities  = 603
	AVPCodeMandatoryCapability = 604
	AVPCodeOptionalCapability  = 605
	AVPCodeApplicationServer   = 836
	AVPCodeServiceInformation  = 873
)

// Subscription-Request-Type values.
const (
	SubsReqTypeSubscribe   = 0
	SubsReqTypeUnsubscribe = 1
)

// UserIdentity represents the Sh User-Identity grouped AVP.
type UserIdentity struct {
	PublicIdentity string
	MSISDN         string
}

// UDR is a User-Data-Request.
type UDR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	UserIdentity      *UserIdentity
	DataReference     []uint32
	ServiceIndication []string
	RequestedNodes    uint32
}

// UDA is a User-Data-Answer.
type UDA struct {
	SessionID     string
	ResultCode    uint32
	OriginHost    string
	OriginRealm   string
	UserData      []byte
	DataReference []uint32
	ErrorMessage  string
}

// PUR is a Profile-Update-Request.
type PUR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	UserIdentity  *UserIdentity
	DataReference []uint32
	UserData      []byte
}

// PUA is a Profile-Update-Answer.
type PUA struct {
	SessionID    string
	ResultCode   uint32
	OriginHost   string
	OriginRealm  string
	ErrorMessage string
}

// SNR is a Subscribe-Notifications-Request.
type SNR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	UserIdentity       *UserIdentity
	DataReference      []uint32
	ServiceIndication  []string
	SubsReqType        uint32
	SendDataIndication bool
}

// SNA is a Subscribe-Notifications-Answer.
type SNA struct {
	SessionID      string
	ResultCode     uint32
	OriginHost     string
	OriginRealm    string
	SubscriptionID string
	ExpiryTime     time.Time
	ErrorMessage   string
}

// PNR is a Push-Notification-Request.
type PNR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	UserIdentity  *UserIdentity
	DataReference []uint32
	UserData      []byte
}

// PNA is a Push-Notification-Answer.
type PNA struct {
	SessionID    string
	ResultCode   uint32
	OriginHost   string
	OriginRealm  string
	ErrorMessage string
}

// Encode serialises a UDR into AVPs.
func (u *UDR) Encode() ([]*avp.AVP, error) {
	if u.SessionID == "" {
		return nil, errors.New("sh: missing Session-Id")
	}
	if u.UserIdentity == nil || (u.UserIdentity.PublicIdentity == "" && u.UserIdentity.MSISDN == "") {
		return nil, errors.New("sh: missing User-Identity")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, u.SessionID, true),
		EncodeUserIdentity(u.UserIdentity),
	}
	avps = append(avps, originAVPs(u.OriginHost, u.OriginRealm, u.DestinationRealm, u.DestinationHost)...)
	for _, ref := range u.DataReference {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeDataReference, avp.VendorID3GPP, ref, true))
	}
	for _, si := range u.ServiceIndication {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeServiceIndication, avp.VendorID3GPP, si, false))
	}
	if u.RequestedNodes > 0 {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeRequestedNodes, avp.VendorID3GPP, u.RequestedNodes, false))
	}
	return avps, nil
}

// DecodeUDR decodes a UDR from AVPs.
func DecodeUDR(avps []*avp.AVP) (*UDR, error) {
	u := &UDR{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			u.SessionID = a.GetString()
		case avp.AVPCodeOriginHost:
			u.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			u.OriginRealm = a.GetString()
		case avp.AVPCodeDestinationRealm:
			u.DestinationRealm = a.GetString()
		case avp.AVPCodeDestinationHost:
			u.DestinationHost = a.GetString()
		case AVPCodeUserIdentity:
			u.UserIdentity = DecodeUserIdentity(a)
		case AVPCodeDataReference:
			ref, _ := a.GetUnsigned32()
			u.DataReference = append(u.DataReference, ref)
		case AVPCodeServiceIndication:
			u.ServiceIndication = append(u.ServiceIndication, a.GetString())
		case AVPCodeRequestedNodes:
			u.RequestedNodes, _ = a.GetUnsigned32()
		}
	}
	if u.SessionID == "" || u.UserIdentity == nil {
		return nil, errors.New("sh: invalid UDR")
	}
	return u, nil
}

// Encode serialises a UDA into AVPs.
func (u *UDA) Encode() ([]*avp.AVP, error) {
	if u.SessionID == "" {
		return nil, errors.New("sh: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, u.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, u.ResultCode, true),
	}
	avps = append(avps, originAVPs(u.OriginHost, u.OriginRealm, "", "")...)
	if len(u.UserData) > 0 {
		avps = append(avps, avp.NewVendorOctetStringAVP(AVPCodeUserData, avp.VendorID3GPP, u.UserData, false))
	}
	for _, ref := range u.DataReference {
		avps = append(avps, avp.NewUnsigned32AVP(AVPCodeDataReference, ref, false))
	}
	if u.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, u.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeUDA decodes a UDA from AVPs.
func DecodeUDA(avps []*avp.AVP) (*UDA, error) {
	u := &UDA{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			u.SessionID = a.GetString()
		case avp.AVPCodeResultCode:
			u.ResultCode, _ = a.GetUnsigned32()
		case AVPCodeUserData:
			u.UserData = a.Data
		case AVPCodeDataReference:
			ref, _ := a.GetUnsigned32()
			u.DataReference = append(u.DataReference, ref)
		case avp.AVPCodeErrorMessage:
			u.ErrorMessage = a.GetString()
		}
	}
	if u.SessionID == "" {
		return nil, errors.New("sh: invalid UDA")
	}
	return u, nil
}

// Encode serialises a PUR into AVPs.
func (p *PUR) Encode() ([]*avp.AVP, error) {
	if p.SessionID == "" || p.UserIdentity == nil {
		return nil, errors.New("sh: invalid PUR")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, p.SessionID, true),
		EncodeUserIdentity(p.UserIdentity),
	}
	avps = append(avps, originAVPs(p.OriginHost, p.OriginRealm, p.DestinationRealm, p.DestinationHost)...)
	for _, ref := range p.DataReference {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeDataReference, avp.VendorID3GPP, ref, true))
	}
	if len(p.UserData) > 0 {
		avps = append(avps, avp.NewVendorOctetStringAVP(AVPCodeUserData, avp.VendorID3GPP, p.UserData, false))
	}
	return avps, nil
}

// DecodePUR decodes a PUR from AVPs.
func DecodePUR(avps []*avp.AVP) (*PUR, error) {
	p := &PUR{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			p.SessionID = a.GetString()
		case avp.AVPCodeOriginHost:
			p.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			p.OriginRealm = a.GetString()
		case avp.AVPCodeDestinationRealm:
			p.DestinationRealm = a.GetString()
		case avp.AVPCodeDestinationHost:
			p.DestinationHost = a.GetString()
		case AVPCodeUserIdentity:
			p.UserIdentity = DecodeUserIdentity(a)
		case AVPCodeDataReference:
			ref, _ := a.GetUnsigned32()
			p.DataReference = append(p.DataReference, ref)
		case AVPCodeUserData:
			p.UserData = a.Data
		}
	}
	if p.SessionID == "" || p.UserIdentity == nil {
		return nil, errors.New("sh: invalid PUR")
	}
	return p, nil
}

// Encode serialises a PUA into AVPs.
func (p *PUA) Encode() ([]*avp.AVP, error) {
	if p.SessionID == "" {
		return nil, errors.New("sh: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, p.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, p.ResultCode, true),
	}
	avps = append(avps, originAVPs(p.OriginHost, p.OriginRealm, "", "")...)
	if p.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, p.ErrorMessage, false))
	}
	return avps, nil
}

// DecodePUA decodes a PUA from AVPs.
func DecodePUA(avps []*avp.AVP) (*PUA, error) {
	p := &PUA{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			p.SessionID = a.GetString()
		case avp.AVPCodeResultCode:
			p.ResultCode, _ = a.GetUnsigned32()
		case avp.AVPCodeErrorMessage:
			p.ErrorMessage = a.GetString()
		}
	}
	if p.SessionID == "" {
		return nil, errors.New("sh: invalid PUA")
	}
	return p, nil
}

// Encode serialises an SNR into AVPs.
func (s *SNR) Encode() ([]*avp.AVP, error) {
	if s.SessionID == "" || s.UserIdentity == nil {
		return nil, errors.New("sh: invalid SNR")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, s.SessionID, true),
		EncodeUserIdentity(s.UserIdentity),
		avp.NewVendorUnsigned32AVP(AVPCodeSubsReqType, avp.VendorID3GPP, s.SubsReqType, true),
	}
	avps = append(avps, originAVPs(s.OriginHost, s.OriginRealm, s.DestinationRealm, s.DestinationHost)...)
	for _, ref := range s.DataReference {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeDataReference, avp.VendorID3GPP, ref, true))
	}
	for _, si := range s.ServiceIndication {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeServiceIndication, avp.VendorID3GPP, si, false))
	}
	if s.SendDataIndication {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeSendDataIndication, avp.VendorID3GPP, 1, false))
	}
	return avps, nil
}

// DecodeSNR decodes an SNR from AVPs.
func DecodeSNR(avps []*avp.AVP) (*SNR, error) {
	s := &SNR{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			s.SessionID = a.GetString()
		case avp.AVPCodeOriginHost:
			s.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			s.OriginRealm = a.GetString()
		case avp.AVPCodeDestinationRealm:
			s.DestinationRealm = a.GetString()
		case avp.AVPCodeDestinationHost:
			s.DestinationHost = a.GetString()
		case AVPCodeUserIdentity:
			s.UserIdentity = DecodeUserIdentity(a)
		case AVPCodeDataReference:
			ref, _ := a.GetUnsigned32()
			s.DataReference = append(s.DataReference, ref)
		case AVPCodeServiceIndication:
			s.ServiceIndication = append(s.ServiceIndication, a.GetString())
		case AVPCodeSubsReqType:
			s.SubsReqType, _ = a.GetUnsigned32()
		case AVPCodeSendDataIndication:
			v, _ := a.GetUnsigned32()
			s.SendDataIndication = v == 1
		}
	}
	if s.SessionID == "" || s.UserIdentity == nil {
		return nil, errors.New("sh: invalid SNR")
	}
	return s, nil
}

// Encode serialises an SNA into AVPs.
func (s *SNA) Encode() ([]*avp.AVP, error) {
	if s.SessionID == "" {
		return nil, errors.New("sh: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, s.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, s.ResultCode, true),
	}
	avps = append(avps, originAVPs(s.OriginHost, s.OriginRealm, "", "")...)
	// Sh has no dedicated subscription identifier AVP; DSAI-Tag (711) is the
	// standard opaque correlation tag carried on notification subscriptions.
	if s.SubscriptionID != "" {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeDSAITag, avp.VendorID3GPP, s.SubscriptionID, false))
	}
	if !s.ExpiryTime.IsZero() {
		avps = append(avps, avp.NewVendorTimeAVP(AVPCodeExpiryTime, avp.VendorID3GPP, s.ExpiryTime, false))
	}
	if s.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, s.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeSNA decodes an SNA from AVPs.
func DecodeSNA(avps []*avp.AVP) (*SNA, error) {
	s := &SNA{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			s.SessionID = a.GetString()
		case avp.AVPCodeResultCode:
			s.ResultCode, _ = a.GetUnsigned32()
		case AVPCodeDSAITag:
			s.SubscriptionID = a.GetString()
		case AVPCodeExpiryTime:
			s.ExpiryTime, _ = a.GetTime()
		case avp.AVPCodeErrorMessage:
			s.ErrorMessage = a.GetString()
		}
	}
	if s.SessionID == "" {
		return nil, errors.New("sh: invalid SNA")
	}
	return s, nil
}

// Encode serialises a PNR into AVPs.
func (p *PNR) Encode() ([]*avp.AVP, error) {
	if p.SessionID == "" || p.UserIdentity == nil {
		return nil, errors.New("sh: invalid PNR")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, p.SessionID, true),
		EncodeUserIdentity(p.UserIdentity),
	}
	avps = append(avps, originAVPs(p.OriginHost, p.OriginRealm, p.DestinationRealm, p.DestinationHost)...)
	for _, ref := range p.DataReference {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeDataReference, avp.VendorID3GPP, ref, true))
	}
	if len(p.UserData) > 0 {
		avps = append(avps, avp.NewVendorOctetStringAVP(AVPCodeUserData, avp.VendorID3GPP, p.UserData, false))
	}
	return avps, nil
}

// DecodePNR decodes a PNR from AVPs.
func DecodePNR(avps []*avp.AVP) (*PNR, error) {
	p := &PNR{}
	for _, a := range avps {
		switch a.Code {
		case avp.AVPCodeSessionId:
			p.SessionID = a.GetString()
		case avp.AVPCodeOriginHost:
			p.OriginHost = a.GetString()
		case avp.AVPCodeOriginRealm:
			p.OriginRealm = a.GetString()
		case avp.AVPCodeDestinationRealm:
			p.DestinationRealm = a.GetString()
		case avp.AVPCodeDestinationHost:
			p.DestinationHost = a.GetString()
		case AVPCodeUserIdentity:
			p.UserIdentity = DecodeUserIdentity(a)
		case AVPCodeDataReference:
			ref, _ := a.GetUnsigned32()
			p.DataReference = append(p.DataReference, ref)
		case AVPCodeUserData:
			p.UserData = a.Data
		}
	}
	if p.SessionID == "" || p.UserIdentity == nil {
		return nil, errors.New("sh: invalid PNR")
	}
	return p, nil
}

// Encode serialises a PNA into AVPs.
func (p *PNA) Encode() ([]*avp.AVP, error) {
	if p.SessionID == "" {
		return nil, errors.New("sh: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, p.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, p.ResultCode, true),
	}
	avps = append(avps, originAVPs(p.OriginHost, p.OriginRealm, "", "")...)
	if p.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, p.ErrorMessage, false))
	}
	return avps, nil
}

// EncodeUserIdentity encodes the User-Identity grouped AVP.
func EncodeUserIdentity(id *UserIdentity) *avp.AVP {
	var children []*avp.AVP
	if id.PublicIdentity != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(AVPCodePublicIdentity, avp.VendorID3GPP, id.PublicIdentity, true))
	}
	if id.MSISDN != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(AVPCodeMSISDN, avp.VendorID3GPP, id.MSISDN, false))
	}
	return avp.NewGroupedAVP(AVPCodeUserIdentity, children, avp.VendorID3GPP, true)
}

// DecodeUserIdentity decodes the User-Identity grouped AVP.
func DecodeUserIdentity(a *avp.AVP) *UserIdentity {
	id := &UserIdentity{}
	for _, child := range a.Children {
		switch child.Code {
		case AVPCodePublicIdentity:
			id.PublicIdentity = child.GetString()
		case AVPCodeMSISDN:
			id.MSISDN = child.GetString()
		}
	}
	return id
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

// Subscription is an active Sh notification subscription.
type Subscription struct {
	ID            string
	UserIdentity  *UserIdentity
	DataReference []uint32
	ExpiresAt     time.Time
	CreatedAt     time.Time
}

// ApplicationHandler is implemented by the HSS/application-server logic.
type ApplicationHandler interface {
	HandleUDR(ctx context.Context, udr *UDR) (*UDA, error)
	HandlePUR(ctx context.Context, pur *PUR) (*PUA, error)
	HandleSNR(ctx context.Context, snr *SNR) (*SNA, error)
	HandlePNR(ctx context.Context, pnr *PNR) (*PNA, error)
}

// Handler dispatches Sh commands and tracks notification subscriptions.
type Handler struct {
	peer          *base.Peer
	handler       ApplicationHandler
	subscriptions map[string]*Subscription
	mu            sync.RWMutex
}

// NewHandler creates an Sh application handler.
func NewHandler(peer *base.Peer, handler ApplicationHandler) *Handler {
	return &Handler{peer: peer, handler: handler, subscriptions: make(map[string]*Subscription)}
}

// GetAppID implements the dispatcher contract.
func (h *Handler) GetAppID() uint32 { return AppID }

// GetSupportedCommands implements the dispatcher contract.
func (h *Handler) GetSupportedCommands() []uint32 {
	return []uint32{CmdCodeUDR, CmdCodePUR, CmdCodeSNR, CmdCodePNR}
}

// HandleAnswer processes Sh answers.
func (h *Handler) HandleAnswer(_ context.Context, _ *base.Message) error { return nil }

// HandleRequest dispatches an Sh request by command code.
func (h *Handler) HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error) {
	switch msg.CommandCode {
	case CmdCodeUDR:
		udr, err := DecodeUDR(msg.AVPs)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		uda, err := h.handler.HandleUDR(ctx, udr)
		if err != nil {
			log.Error().Err(err).Str("session", udr.SessionID).Msg("sh: UDR handler error")
			return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
		}
		avps, err := uda.Encode()
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		answer := h.peer.NewAnswer(msg, uda.ResultCode)
		base.AppendAVPsUnique(answer, avps...)
		return answer, nil

	case CmdCodePUR:
		pur, err := DecodePUR(msg.AVPs)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		pua, err := h.handler.HandlePUR(ctx, pur)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
		}
		avps, err := pua.Encode()
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		answer := h.peer.NewAnswer(msg, pua.ResultCode)
		base.AppendAVPsUnique(answer, avps...)
		return answer, nil

	case CmdCodeSNR:
		snr, err := DecodeSNR(msg.AVPs)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		sna, err := h.handler.HandleSNR(ctx, snr)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
		}
		if sna.ResultCode == ResultCodeSuccess && sna.SubscriptionID != "" {
			h.mu.Lock()
			h.subscriptions[sna.SubscriptionID] = &Subscription{
				ID:            sna.SubscriptionID,
				UserIdentity:  snr.UserIdentity,
				DataReference: snr.DataReference,
				ExpiresAt:     sna.ExpiryTime,
				CreatedAt:     time.Now(),
			}
			h.mu.Unlock()
		}
		avps, err := sna.Encode()
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		answer := h.peer.NewAnswer(msg, sna.ResultCode)
		base.AppendAVPsUnique(answer, avps...)
		return answer, nil

	case CmdCodePNR:
		pnr, err := DecodePNR(msg.AVPs)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		pna, err := h.handler.HandlePNR(ctx, pnr)
		if err != nil {
			return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
		}
		avps, err := pna.Encode()
		if err != nil {
			return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
		}
		answer := h.peer.NewAnswer(msg, pna.ResultCode)
		base.AppendAVPsUnique(answer, avps...)
		return answer, nil

	default:
		return h.errorAnswer(msg, ResultCodeCommandUnsupported, "unsupported Sh command"), nil
	}
}

func (h *Handler) errorAnswer(req *base.Message, resultCode uint32, msg string) *base.Message {
	answer := h.peer.NewAnswer(req, resultCode)
	if msg != "" {
		answer.AVPs = append(answer.AVPs, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, msg, false))
	}
	return answer
}

// Subscriptions returns a snapshot of the active notification subscriptions.
func (h *Handler) Subscriptions() []*Subscription {
	h.mu.RLock()
	defer h.mu.RUnlock()
	out := make([]*Subscription, 0, len(h.subscriptions))
	for _, s := range h.subscriptions {
		out = append(out, s)
	}
	return out
}

// SubscriptionCount returns the number of active subscriptions.
func (h *Handler) SubscriptionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subscriptions)
}

// DataReferenceName maps a Data-Reference value to its name.
func DataReferenceName(ref uint32) string {
	switch ref {
	case DataReferenceRepositoryData:
		return "RepositoryData"
	case DataReferenceIMSUserState:
		return "IMSUserState"
	case DataReferenceSCSF:
		return "SCSF"
	case DataReferenceInitialFilterCriteria:
		return "InitialFilterCriteria"
	case DataReferenceLocationInformation:
		return "LocationInformation"
	case DataReferenceUserState:
		return "UserState"
	case DataReferenceChargingInfo:
		return "ChargingInfo"
	case DataReferenceMSISDN:
		return "MSISDN"
	case DataReferencePSIActivation:
		return "PSIActivation"
	case DataReferenceDSAI:
		return "DSAI"
	case DataReferenceUEReachability:
		return "UEReachability"
	case DataReferenceUserIdentity:
		return "UserIdentity"
	case DataReferenceAliasedPublicIdentity:
		return "AliasedPublicIdentity"
	default:
		return fmt.Sprintf("Unknown(%d)", ref)
	}
}
