// Package cx implements the 3GPP Cx/Dx application (TS 29.229) used
// between an MME/SGSN and the HSS. The authentication exchange reuses the
// TS 29.272 Authentication-Info vector containers; see the interoperability
// note in docs/specs/04-diameter-applications-spec.md.
package cx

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
	AppID = 16777216 // 3GPP Cx

	// The AAR/AAA Go types are historical names for the Cx multimedia
	// authentication exchange; the wire command is MAR/MAA (303).
	CmdCodeAAR = 303 // Multimedia-Auth-Request / Answer
	CmdCodeSAR = 301 // Server-Assignment-Request / Answer
	CmdCodeLIR = 302 // Location-Info-Request / Answer
	CmdCodeMAR = CmdCodeAAR
)

// Auth-Request-Type values.
const (
	AuthRequestTypeAuthorizeOnly         = 0
	AuthRequestTypeAuthorizeAuthenticate = 1
)

// Auth-Session-State values (RFC 6733).
const (
	AuthSessionStateNoStateMaintained = 0
	AuthSessionStateStateMaintained   = 1
)

// Server-Assignment-Type values (TS 29.272).
const (
	ServerAssignmentTypeNoAssignment          = 0
	ServerAssignmentTypeRegistration          = 1
	ServerAssignmentTypeReRegistration        = 2
	ServerAssignmentTypeUnregisteredUser      = 3
	ServerAssignmentTypeTimeout               = 4
	ServerAssignmentTypeUserDeregistration    = 5
	ServerAssignmentTypeUpdateProcedure       = 6
	ServerAssignmentTypeAuthenticationFailure = 7
	ServerAssignmentTypeAuthenticationTimeout = 8
	ServerAssignmentTypeDeregistration        = 9
	ServerAssignmentTypeUserNotAvailable      = 10
)

// Result codes.
const (
	ResultCodeSuccess                = 2001
	ResultCodeLimitedSuccess         = 2002
	ResultCodeCommandUnsupported     = 3001
	ResultCodeUnableToComply         = 3002
	ResultCodeApplicationUnsupported = 3010
	ResultCodeInvalidAVPValue        = 3011
	ResultCodeUnknownSessionID       = 3012
	ResultCodeUserUnknown            = 5001
	ResultCodeIdentitiesDontMatch    = 5002
	ResultCodeAuthenticationFailed   = 5003
	ResultCodeAuthorizationRejected  = 5004
)

// Cx / TS 29.229 and TS 29.272 AVP codes. Cx itself does not define
// authentication vectors; they are the S6a (TS 29.272) containers reused here.
// For IMS HSS interop, the Cx MAR/MAA carries SIP-Auth-Data-Item (612) instead
// of Authentication-Info (1413). Both shapes are supported.
const (
	AVPCodeAuthRequestType        = 274  // RFC 6733 base AVP
	AVPCodeOriginatingRequest     = 633  // TS 29.229
	AVPCodeUserIdentity           = 700  // TS 29.229
	AVPCodeVisitedNetworkID       = 600  // TS 29.229
	AVPCodeAuthenticationInfo     = 1413 // TS 29.272 (S6a style)
	AVPCodeEUTRANVector           = 1414 // TS 29.272
	AVPCodeUTRANVector            = 1415 // TS 29.272
	AVPCodeGERANVector            = 1416 // TS 29.272
	AVPCodeAuthScheme             = 608  // SIP-Authentication-Scheme, TS 29.229
	AVPCodeReSynchronizationInfo  = 1411 // TS 29.272
	AVPCodeConfidentialityKey     = 625  // TS 29.272
	AVPCodeIntegrityKey           = 626  // TS 29.272
	AVPCodeKASME                  = 1450 // TS 29.272
	AVPCodeServerName             = 602  // TS 29.229
	AVPCodeServerAssignmentType   = 614  // TS 29.229
	AVPCodeItemNumber             = 1419 // TS 29.272
	AVPCodeRAND                   = 1447 // TS 29.272
	AVPCodeXRES                   = 1448 // TS 29.272
	AVPCodeAUTN                   = 1449 // TS 29.272
	AVPCodeSRES                   = 1454 // TS 29.272
	AVPCodeKC                     = 1453 // TS 29.272
	AVPCodeNumberRequestedVectors = 1410 // TS 29.272

	// IMS Cx specific AVPs (TS 29.229)
	AVPCodeSIPAuthDataItem         = 612 // SIP-Auth-Data-Item, grouped
	AVPCodeSIPAuthenticationScheme = 608 // SIP-Authentication-Scheme (same as AuthScheme)
	AVPCodeSIPItemNumber           = 613 // SIP-Item-Number
	AVPCodeSIPServerName           = 602 // SIP-Server-Name (same as ServerName)
	AVPCodeAuthenticate            = 615 // Authenticate (EAP-AKA/AKA'/SIM)
)

// EUTRANVector is an EPS authentication vector.
type EUTRANVector struct {
	ItemNumber uint32
	RAND       []byte
	XRES       []byte
	AUTN       []byte
	KASME      []byte
}

// UTRANVector is a UMTS authentication vector.
type UTRANVector struct {
	ItemNumber uint32
	RAND       []byte
	XRES       []byte
	AUTN       []byte
	CK         []byte
	IK         []byte
}

// GERANVector is a GSM authentication vector.
type GERANVector struct {
	ItemNumber uint32
	RAND       []byte
	SRES       []byte
	Kc         []byte
}

// AuthenticationInfo groups the vectors returned by the HSS (S6a style).
type AuthenticationInfo struct {
	EUTRAN []*EUTRANVector
	UTRAN  []*UTRANVector
	GERAN  []*GERANVector
}

// SIPAuthDataItem is the IMS Cx authentication container (TS 29.229).
// It carries one or more authentication schemes (EAP-AKA, EAP-AKA', EAP-SIM)
// with their associated vectors.
type SIPAuthDataItem struct {
	ItemNumber              uint32
	SIPAuthenticationScheme string
	SIPServerName           string
	AuthenticationInfo      *AuthenticationInfo // Reused S6a vectors
}

// ReSynchronizationInfo carries the AUTS/RAND pair for a resync.
type ReSynchronizationInfo struct {
	RAND []byte
	AUTS []byte
}

// AAR is an Authentication-Auth-Request.
type AAR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string

	UserName         string
	AuthRequestType  uint32
	AuthSessionState uint32
	VisitedNetworkID string
	AuthScheme       string
	NumberOfVectors  uint32
	ResyncInfo       *ReSynchronizationInfo
}

// AAA is an Authentication-Auth-Answer.
type AAA struct {
	SessionID          string
	ResultCode         uint32
	OriginHost         string
	OriginRealm        string
	UserName           string
	AuthRequestType    uint32
	AuthSessionState   uint32
	AuthenticationInfo *AuthenticationInfo // S6a style (TS 29.272)
	SIPAuthDataItem    *SIPAuthDataItem    // IMS Cx style (TS 29.229)
	ErrorMessage       string
}

// SAR is a Server-Assignment-Request.
type SAR struct {
	SessionID            string
	OriginHost           string
	OriginRealm          string
	DestinationRealm     string
	DestinationHost      string
	UserName             string
	ServerName           string
	ServerAssignmentType uint32
	AuthSessionState     uint32
}

// SAA is a Server-Assignment-Answer.
type SAA struct {
	SessionID        string
	ResultCode       uint32
	OriginHost       string
	OriginRealm      string
	UserName         string
	ServerName       string
	UserData         []byte
	AuthSessionState uint32
	ErrorMessage     string
}

// LIR is a Location-Info-Request.
type LIR struct {
	SessionID        string
	OriginHost       string
	OriginRealm      string
	DestinationRealm string
	DestinationHost  string
	UserName         string
}

// LIA is a Location-Info-Answer.
type LIA struct {
	SessionID    string
	ResultCode   uint32
	OriginHost   string
	OriginRealm  string
	UserName     string
	ServerName   string
	UserData     []byte
	ErrorMessage string
}

// Encode serialises an AAR into AVPs.
func (a *AAR) Encode() ([]*avp.AVP, error) {
	if a.SessionID == "" {
		return nil, errors.New("cx: missing Session-Id")
	}
	if a.UserName == "" {
		return nil, errors.New("cx: missing User-Name")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, a.SessionID, true),
		avp.NewUTF8StringAVP(avp.AVPCodeUserName, a.UserName, true),
		avp.NewUnsigned32AVP(AVPCodeAuthRequestType, a.AuthRequestType, true),
		avp.NewUnsigned32AVP(avp.AVPCodeAuthSessionState, a.AuthSessionState, true),
	}
	avps = append(avps, originAVPs(a.OriginHost, a.OriginRealm, a.DestinationRealm, a.DestinationHost)...)
	if a.VisitedNetworkID != "" {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeVisitedNetworkID, avp.VendorID3GPP, a.VisitedNetworkID, false))
	}
	if a.AuthScheme != "" {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeAuthScheme, avp.VendorID3GPP, a.AuthScheme, false))
	}
	if a.NumberOfVectors > 0 {
		avps = append(avps, avp.NewVendorUnsigned32AVP(AVPCodeNumberRequestedVectors, avp.VendorID3GPP, a.NumberOfVectors, false))
	}
	if a.ResyncInfo != nil {
		avps = append(avps, avp.NewGroupedAVP(AVPCodeReSynchronizationInfo, []*avp.AVP{
			avp.NewVendorOctetStringAVP(AVPCodeRAND, avp.VendorID3GPP, a.ResyncInfo.RAND, true),
			avp.NewVendorOctetStringAVP(AVPCodeAUTN, avp.VendorID3GPP, a.ResyncInfo.AUTS, true),
		}, avp.VendorID3GPP, false))
	}
	return avps, nil
}

// DecodeAAR decodes an AAR from AVPs.
func DecodeAAR(avps []*avp.AVP) (*AAR, error) {
	a := &AAR{}
	for _, v := range avps {
		switch v.Code {
		case avp.AVPCodeSessionId:
			a.SessionID = v.GetString()
		case avp.AVPCodeUserName:
			a.UserName = v.GetString()
		case avp.AVPCodeOriginHost:
			a.OriginHost = v.GetString()
		case avp.AVPCodeOriginRealm:
			a.OriginRealm = v.GetString()
		case avp.AVPCodeDestinationRealm:
			a.DestinationRealm = v.GetString()
		case avp.AVPCodeDestinationHost:
			a.DestinationHost = v.GetString()
		case AVPCodeAuthRequestType:
			a.AuthRequestType, _ = v.GetUnsigned32()
		case avp.AVPCodeAuthSessionState:
			a.AuthSessionState, _ = v.GetUnsigned32()
		case AVPCodeVisitedNetworkID:
			a.VisitedNetworkID = v.GetString()
		case AVPCodeAuthScheme:
			a.AuthScheme = v.GetString()
		case AVPCodeNumberRequestedVectors:
			a.NumberOfVectors, _ = v.GetUnsigned32()
		case AVPCodeReSynchronizationInfo:
			a.ResyncInfo = &ReSynchronizationInfo{}
			for _, child := range v.Children {
				switch child.Code {
				case AVPCodeRAND:
					a.ResyncInfo.RAND = child.Data
				case AVPCodeAUTN:
					a.ResyncInfo.AUTS = child.Data
				}
			}
		}
	}
	if a.SessionID == "" || a.UserName == "" {
		return nil, errors.New("cx: invalid AAR")
	}
	return a, nil
}

// Encode serialises an AAA into AVPs.
func (a *AAA) Encode() ([]*avp.AVP, error) {
	if a.SessionID == "" {
		return nil, errors.New("cx: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, a.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, a.ResultCode, true),
		avp.NewUnsigned32AVP(AVPCodeAuthRequestType, a.AuthRequestType, true),
		avp.NewUnsigned32AVP(avp.AVPCodeAuthSessionState, a.AuthSessionState, true),
	}
	if a.UserName != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeUserName, a.UserName, true))
	}
	avps = append(avps, originAVPs(a.OriginHost, a.OriginRealm, "", "")...)
	if a.AuthenticationInfo != nil {
		avps = append(avps, EncodeAuthenticationInfo(a.AuthenticationInfo))
	}
	if a.SIPAuthDataItem != nil {
		avps = append(avps, EncodeSIPAuthDataItem(a.SIPAuthDataItem))
	}
	if a.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, a.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeAAA decodes an AAA from AVPs.
func DecodeAAA(avps []*avp.AVP) (*AAA, error) {
	a := &AAA{}
	for _, v := range avps {
		switch v.Code {
		case avp.AVPCodeSessionId:
			a.SessionID = v.GetString()
		case avp.AVPCodeResultCode:
			a.ResultCode, _ = v.GetUnsigned32()
		case avp.AVPCodeUserName:
			a.UserName = v.GetString()
		case AVPCodeAuthRequestType:
			a.AuthRequestType, _ = v.GetUnsigned32()
		case avp.AVPCodeAuthSessionState:
			a.AuthSessionState, _ = v.GetUnsigned32()
		case AVPCodeAuthenticationInfo:
			a.AuthenticationInfo = DecodeAuthenticationInfo(v)
		case AVPCodeSIPAuthDataItem:
			a.SIPAuthDataItem = DecodeSIPAuthDataItem(v)
		case avp.AVPCodeErrorMessage:
			a.ErrorMessage = v.GetString()
		}
	}
	if a.SessionID == "" {
		return nil, errors.New("cx: invalid AAA")
	}
	return a, nil
}

// EncodeAuthenticationInfo encodes the 3GPP Authentication-Info grouped AVP.
func EncodeAuthenticationInfo(info *AuthenticationInfo) *avp.AVP {
	var children []*avp.AVP
	for _, vec := range info.EUTRAN {
		var sub []*avp.AVP
		if vec.ItemNumber > 0 {
			sub = append(sub, avp.NewVendorUnsigned32AVP(AVPCodeItemNumber, avp.VendorID3GPP, vec.ItemNumber, true))
		}
		sub = append(sub,
			avp.NewVendorOctetStringAVP(AVPCodeRAND, avp.VendorID3GPP, vec.RAND, true),
			avp.NewVendorOctetStringAVP(AVPCodeXRES, avp.VendorID3GPP, vec.XRES, true),
			avp.NewVendorOctetStringAVP(AVPCodeAUTN, avp.VendorID3GPP, vec.AUTN, true),
			avp.NewVendorOctetStringAVP(AVPCodeKASME, avp.VendorID3GPP, vec.KASME, true),
		)
		children = append(children, avp.NewGroupedAVP(AVPCodeEUTRANVector, sub, avp.VendorID3GPP, true))
	}
	for _, vec := range info.UTRAN {
		var sub []*avp.AVP
		if vec.ItemNumber > 0 {
			sub = append(sub, avp.NewVendorUnsigned32AVP(AVPCodeItemNumber, avp.VendorID3GPP, vec.ItemNumber, true))
		}
		sub = append(sub,
			avp.NewVendorOctetStringAVP(AVPCodeRAND, avp.VendorID3GPP, vec.RAND, true),
			avp.NewVendorOctetStringAVP(AVPCodeXRES, avp.VendorID3GPP, vec.XRES, true),
			avp.NewVendorOctetStringAVP(AVPCodeAUTN, avp.VendorID3GPP, vec.AUTN, true),
			avp.NewVendorOctetStringAVP(AVPCodeConfidentialityKey, avp.VendorID3GPP, vec.CK, true),
			avp.NewVendorOctetStringAVP(AVPCodeIntegrityKey, avp.VendorID3GPP, vec.IK, true),
		)
		children = append(children, avp.NewGroupedAVP(AVPCodeUTRANVector, sub, avp.VendorID3GPP, true))
	}
	for _, vec := range info.GERAN {
		var sub []*avp.AVP
		if vec.ItemNumber > 0 {
			sub = append(sub, avp.NewVendorUnsigned32AVP(AVPCodeItemNumber, avp.VendorID3GPP, vec.ItemNumber, true))
		}
		sub = append(sub,
			avp.NewVendorOctetStringAVP(AVPCodeRAND, avp.VendorID3GPP, vec.RAND, true),
			avp.NewVendorOctetStringAVP(AVPCodeSRES, avp.VendorID3GPP, vec.SRES, true),
			avp.NewVendorOctetStringAVP(AVPCodeKC, avp.VendorID3GPP, vec.Kc, true),
		)
		children = append(children, avp.NewGroupedAVP(AVPCodeGERANVector, sub, avp.VendorID3GPP, true))
	}
	return avp.NewGroupedAVP(AVPCodeAuthenticationInfo, children, avp.VendorID3GPP, true)
}

// DecodeAuthenticationInfo decodes a 3GPP Authentication-Info AVP.
func DecodeAuthenticationInfo(a *avp.AVP) *AuthenticationInfo {
	info := &AuthenticationInfo{}
	for _, vec := range a.Children {
		switch vec.Code {
		case AVPCodeEUTRANVector:
			v := &EUTRANVector{}
			for _, child := range vec.Children {
				switch child.Code {
				case AVPCodeItemNumber:
					v.ItemNumber, _ = child.GetUnsigned32()
				case AVPCodeRAND:
					v.RAND = child.Data
				case AVPCodeXRES:
					v.XRES = child.Data
				case AVPCodeAUTN:
					v.AUTN = child.Data
				case AVPCodeKASME:
					v.KASME = child.Data
				}
			}
			info.EUTRAN = append(info.EUTRAN, v)
		case AVPCodeUTRANVector:
			v := &UTRANVector{}
			for _, child := range vec.Children {
				switch child.Code {
				case AVPCodeItemNumber:
					v.ItemNumber, _ = child.GetUnsigned32()
				case AVPCodeRAND:
					v.RAND = child.Data
				case AVPCodeXRES:
					v.XRES = child.Data
				case AVPCodeAUTN:
					v.AUTN = child.Data
				case AVPCodeConfidentialityKey:
					v.CK = child.Data
				case AVPCodeIntegrityKey:
					v.IK = child.Data
				}
			}
			info.UTRAN = append(info.UTRAN, v)
		case AVPCodeGERANVector:
			v := &GERANVector{}
			for _, child := range vec.Children {
				switch child.Code {
				case AVPCodeItemNumber:
					v.ItemNumber, _ = child.GetUnsigned32()
				case AVPCodeRAND:
					v.RAND = child.Data
				case AVPCodeSRES:
					v.SRES = child.Data
				case AVPCodeKC:
					v.Kc = child.Data
				}
			}
			info.GERAN = append(info.GERAN, v)
		}
	}
	return info
}

// EncodeSIPAuthDataItem encodes a SIP-Auth-Data-Item grouped AVP (TS 29.229).
func EncodeSIPAuthDataItem(item *SIPAuthDataItem) *avp.AVP {
	var children []*avp.AVP
	if item.ItemNumber > 0 {
		children = append(children, avp.NewVendorUnsigned32AVP(AVPCodeSIPItemNumber, avp.VendorID3GPP, item.ItemNumber, true))
	}
	if item.SIPAuthenticationScheme != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(AVPCodeSIPAuthenticationScheme, avp.VendorID3GPP, item.SIPAuthenticationScheme, true))
	}
	if item.SIPServerName != "" {
		children = append(children, avp.NewVendorUTF8StringAVP(AVPCodeSIPServerName, avp.VendorID3GPP, item.SIPServerName, false))
	}
	if item.AuthenticationInfo != nil {
		children = append(children, EncodeAuthenticationInfo(item.AuthenticationInfo))
	}
	return avp.NewGroupedAVP(AVPCodeSIPAuthDataItem, children, avp.VendorID3GPP, true)
}

// DecodeSIPAuthDataItem decodes a SIP-Auth-Data-Item AVP.
func DecodeSIPAuthDataItem(a *avp.AVP) *SIPAuthDataItem {
	item := &SIPAuthDataItem{}
	for _, child := range a.Children {
		switch child.Code {
		case AVPCodeSIPItemNumber:
			item.ItemNumber, _ = child.GetUnsigned32()
		case AVPCodeSIPAuthenticationScheme:
			item.SIPAuthenticationScheme = child.GetString()
		case AVPCodeSIPServerName:
			item.SIPServerName = child.GetString()
		case AVPCodeAuthenticationInfo:
			item.AuthenticationInfo = DecodeAuthenticationInfo(child)
		}
	}
	return item
}

// Encode serialises a SAR into AVPs.
func (s *SAR) Encode() ([]*avp.AVP, error) {
	if s.SessionID == "" || s.UserName == "" {
		return nil, errors.New("cx: invalid SAR")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, s.SessionID, true),
		avp.NewUTF8StringAVP(avp.AVPCodeUserName, s.UserName, true),
		avp.NewUnsigned32AVP(AVPCodeServerAssignmentType, s.ServerAssignmentType, true),
		avp.NewUnsigned32AVP(avp.AVPCodeAuthSessionState, s.AuthSessionState, true),
	}
	avps = append(avps, originAVPs(s.OriginHost, s.OriginRealm, s.DestinationRealm, s.DestinationHost)...)
	if s.ServerName != "" {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeServerName, avp.VendorID3GPP, s.ServerName, false))
	}
	return avps, nil
}

// DecodeSAR decodes a SAR from AVPs.
func DecodeSAR(avps []*avp.AVP) (*SAR, error) {
	s := &SAR{}
	for _, v := range avps {
		switch v.Code {
		case avp.AVPCodeSessionId:
			s.SessionID = v.GetString()
		case avp.AVPCodeUserName:
			s.UserName = v.GetString()
		case avp.AVPCodeOriginHost:
			s.OriginHost = v.GetString()
		case avp.AVPCodeOriginRealm:
			s.OriginRealm = v.GetString()
		case avp.AVPCodeDestinationRealm:
			s.DestinationRealm = v.GetString()
		case avp.AVPCodeDestinationHost:
			s.DestinationHost = v.GetString()
		case AVPCodeServerName:
			s.ServerName = v.GetString()
		case AVPCodeServerAssignmentType:
			s.ServerAssignmentType, _ = v.GetUnsigned32()
		case avp.AVPCodeAuthSessionState:
			s.AuthSessionState, _ = v.GetUnsigned32()
		}
	}
	if s.SessionID == "" || s.UserName == "" {
		return nil, errors.New("cx: invalid SAR")
	}
	return s, nil
}

// Encode serialises an SAA into AVPs.
func (s *SAA) Encode() ([]*avp.AVP, error) {
	if s.SessionID == "" {
		return nil, errors.New("cx: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, s.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, s.ResultCode, true),
		avp.NewUnsigned32AVP(avp.AVPCodeAuthSessionState, s.AuthSessionState, true),
	}
	if s.UserName != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeUserName, s.UserName, true))
	}
	if s.ServerName != "" {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeServerName, avp.VendorID3GPP, s.ServerName, false))
	}
	if len(s.UserData) > 0 {
		avps = append(avps, avp.NewVendorOctetStringAVP(avp.AVPCodeUserData, avp.VendorID3GPP, s.UserData, false))
	}
	if s.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, s.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeSAA decodes an SAA from AVPs.
func DecodeSAA(avps []*avp.AVP) (*SAA, error) {
	s := &SAA{}
	for _, v := range avps {
		switch v.Code {
		case avp.AVPCodeSessionId:
			s.SessionID = v.GetString()
		case avp.AVPCodeResultCode:
			s.ResultCode, _ = v.GetUnsigned32()
		case avp.AVPCodeUserName:
			s.UserName = v.GetString()
		case AVPCodeServerName:
			s.ServerName = v.GetString()
		case avp.AVPCodeUserData:
			s.UserData = v.Data
		case avp.AVPCodeAuthSessionState:
			s.AuthSessionState, _ = v.GetUnsigned32()
		case avp.AVPCodeErrorMessage:
			s.ErrorMessage = v.GetString()
		}
	}
	if s.SessionID == "" {
		return nil, errors.New("cx: invalid SAA")
	}
	return s, nil
}

// Encode serialises a LIR into AVPs.
func (l *LIR) Encode() ([]*avp.AVP, error) {
	if l.SessionID == "" || l.UserName == "" {
		return nil, errors.New("cx: invalid LIR")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, l.SessionID, true),
		avp.NewUTF8StringAVP(avp.AVPCodeUserName, l.UserName, true),
	}
	return append(avps, originAVPs(l.OriginHost, l.OriginRealm, l.DestinationRealm, l.DestinationHost)...), nil
}

// DecodeLIR decodes a LIR from AVPs.
func DecodeLIR(avps []*avp.AVP) (*LIR, error) {
	l := &LIR{}
	for _, v := range avps {
		switch v.Code {
		case avp.AVPCodeSessionId:
			l.SessionID = v.GetString()
		case avp.AVPCodeUserName:
			l.UserName = v.GetString()
		case avp.AVPCodeOriginHost:
			l.OriginHost = v.GetString()
		case avp.AVPCodeOriginRealm:
			l.OriginRealm = v.GetString()
		case avp.AVPCodeDestinationRealm:
			l.DestinationRealm = v.GetString()
		case avp.AVPCodeDestinationHost:
			l.DestinationHost = v.GetString()
		}
	}
	if l.SessionID == "" || l.UserName == "" {
		return nil, errors.New("cx: invalid LIR")
	}
	return l, nil
}

// Encode serialises a LIA into AVPs.
func (l *LIA) Encode() ([]*avp.AVP, error) {
	if l.SessionID == "" {
		return nil, errors.New("cx: missing Session-Id")
	}
	avps := []*avp.AVP{
		avp.NewUTF8StringAVP(avp.AVPCodeSessionId, l.SessionID, true),
		avp.NewUnsigned32AVP(avp.AVPCodeResultCode, l.ResultCode, true),
	}
	if l.UserName != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeUserName, l.UserName, true))
	}
	if l.ServerName != "" {
		avps = append(avps, avp.NewVendorUTF8StringAVP(AVPCodeServerName, avp.VendorID3GPP, l.ServerName, false))
	}
	if len(l.UserData) > 0 {
		avps = append(avps, avp.NewVendorOctetStringAVP(avp.AVPCodeUserData, avp.VendorID3GPP, l.UserData, false))
	}
	if l.ErrorMessage != "" {
		avps = append(avps, avp.NewUTF8StringAVP(avp.AVPCodeErrorMessage, l.ErrorMessage, false))
	}
	return avps, nil
}

// DecodeLIA decodes a LIA from AVPs.
func DecodeLIA(avps []*avp.AVP) (*LIA, error) {
	l := &LIA{}
	for _, v := range avps {
		switch v.Code {
		case avp.AVPCodeSessionId:
			l.SessionID = v.GetString()
		case avp.AVPCodeResultCode:
			l.ResultCode, _ = v.GetUnsigned32()
		case avp.AVPCodeUserName:
			l.UserName = v.GetString()
		case AVPCodeServerName:
			l.ServerName = v.GetString()
		case avp.AVPCodeUserData:
			l.UserData = v.Data
		case avp.AVPCodeErrorMessage:
			l.ErrorMessage = v.GetString()
		}
	}
	if l.SessionID == "" {
		return nil, errors.New("cx: invalid LIA")
	}
	return l, nil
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

// Session is an active Cx session.
type Session struct {
	SessionID       string
	UserName        string
	ServerName      string
	State           string
	AuthRequestType uint32
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

// ApplicationHandler is implemented by the HSS side logic.
type ApplicationHandler interface {
	HandleAAR(ctx context.Context, aar *AAR) (*AAA, error)
	HandleSAR(ctx context.Context, sar *SAR) (*SAA, error)
	HandleLIR(ctx context.Context, lir *LIR) (*LIA, error)
}

// Handler dispatches Cx commands and keeps session state.
type Handler struct {
	peer     *base.Peer
	handler  ApplicationHandler
	sessions map[string]*Session
	mu       sync.RWMutex
}

// NewHandler creates a Cx application handler.
func NewHandler(peer *base.Peer, handler ApplicationHandler) *Handler {
	return &Handler{peer: peer, handler: handler, sessions: make(map[string]*Session)}
}

// GetAppID implements the dispatcher contract.
func (h *Handler) GetAppID() uint32 { return AppID }

// GetSupportedCommands implements the dispatcher contract.
func (h *Handler) GetSupportedCommands() []uint32 {
	return []uint32{CmdCodeAAR, CmdCodeSAR, CmdCodeLIR}
}

// HandleAnswer processes Cx answers (no-op state maintenance).
func (h *Handler) HandleAnswer(_ context.Context, msg *base.Message) error {
	var sessionID string
	for _, a := range msg.AVPs {
		if a.Code == avp.AVPCodeSessionId {
			sessionID = a.GetString()
		}
	}
	if sessionID != "" {
		h.mu.Lock()
		if s := h.sessions[sessionID]; s != nil {
			s.UpdatedAt = time.Now()
		}
		h.mu.Unlock()
	}
	return nil
}

// HandleRequest dispatches a Cx request by command code.
func (h *Handler) HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error) {
	switch msg.CommandCode {
	case CmdCodeAAR:
		return h.handleAAR(ctx, msg)
	case CmdCodeSAR:
		return h.handleSAR(ctx, msg)
	case CmdCodeLIR:
		return h.handleLIR(ctx, msg)
	default:
		return h.errorAnswer(msg, ResultCodeCommandUnsupported, "unsupported Cx command"), nil
	}
}

func (h *Handler) handleAAR(ctx context.Context, msg *base.Message) (*base.Message, error) {
	aar, err := DecodeAAR(msg.AVPs)
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	aaa, err := h.handler.HandleAAR(ctx, aar)
	if err != nil {
		log.Error().Err(err).Str("session", aar.SessionID).Msg("cx: AAR handler error")
		return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
	}
	avps, err := aaa.Encode()
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	if aaa.ResultCode == ResultCodeSuccess {
		h.mu.Lock()
		h.sessions[aar.SessionID] = &Session{
			SessionID:       aar.SessionID,
			UserName:        aar.UserName,
			AuthRequestType: aar.AuthRequestType,
			State:           "AUTHENTICATED",
			CreatedAt:       time.Now(),
			UpdatedAt:       time.Now(),
		}
		h.mu.Unlock()
	}
	answer := h.peer.NewAnswer(msg, aaa.ResultCode)
	base.AppendAVPsUnique(answer, avps...)
	return answer, nil
}

func (h *Handler) handleSAR(ctx context.Context, msg *base.Message) (*base.Message, error) {
	sar, err := DecodeSAR(msg.AVPs)
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	saa, err := h.handler.HandleSAR(ctx, sar)
	if err != nil {
		log.Error().Err(err).Str("session", sar.SessionID).Msg("cx: SAR handler error")
		return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
	}
	avps, err := saa.Encode()
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	h.mu.Lock()
	session := h.sessions[sar.SessionID]
	if session == nil {
		session = &Session{SessionID: sar.SessionID, CreatedAt: time.Now()}
		h.sessions[sar.SessionID] = session
	}
	session.UserName = sar.UserName
	session.ServerName = sar.ServerName
	session.State = "REGISTERED"
	session.UpdatedAt = time.Now()
	h.mu.Unlock()

	answer := h.peer.NewAnswer(msg, saa.ResultCode)
	base.AppendAVPsUnique(answer, avps...)
	return answer, nil
}

func (h *Handler) handleLIR(ctx context.Context, msg *base.Message) (*base.Message, error) {
	lir, err := DecodeLIR(msg.AVPs)
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	lia, err := h.handler.HandleLIR(ctx, lir)
	if err != nil {
		log.Error().Err(err).Str("session", lir.SessionID).Msg("cx: LIR handler error")
		return h.errorAnswer(msg, ResultCodeUnableToComply, err.Error()), nil
	}
	avps, err := lia.Encode()
	if err != nil {
		return h.errorAnswer(msg, ResultCodeInvalidAVPValue, err.Error()), nil
	}
	answer := h.peer.NewAnswer(msg, lia.ResultCode)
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

// GetSession returns a Cx session by id.
func (h *Handler) GetSession(sessionID string) (*Session, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	s, ok := h.sessions[sessionID]
	return s, ok
}

// SessionCount returns the number of tracked sessions.
func (h *Handler) SessionCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.sessions)
}

// VectorCount returns the number of vectors in an AuthenticationInfo.
func (i *AuthenticationInfo) VectorCount() int {
	if i == nil {
		return 0
	}
	return len(i.EUTRAN) + len(i.UTRAN) + len(i.GERAN)
}

// Validate checks that every vector has the expected field lengths.
func (v *EUTRANVector) Validate() error {
	if len(v.RAND) != 16 {
		return fmt.Errorf("cx: EUTRAN RAND must be 16 bytes, got %d", len(v.RAND))
	}
	if len(v.AUTN) != 16 {
		return fmt.Errorf("cx: EUTRAN AUTN must be 16 bytes, got %d", len(v.AUTN))
	}
	if len(v.KASME) != 32 {
		return fmt.Errorf("cx: EUTRAN KASME must be 32 bytes, got %d", len(v.KASME))
	}
	return nil
}
