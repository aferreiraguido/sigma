package hlr

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/org/sigma/pkg/sigma-core/diameter/cx"
	"github.com/org/sigma/pkg/sigma-core/diameter/sh"
)

// NormalizeIdentity strips the common IMPI/IMPU prefixes used on Diameter.
func NormalizeIdentity(identity string) string {
	identity = strings.TrimSpace(identity)
	identity = strings.TrimPrefix(identity, "imsi-")
	identity = strings.TrimPrefix(identity, "sip:")
	identity = strings.TrimPrefix(identity, "tel:")
	if at := strings.IndexByte(identity, '@'); at >= 0 {
		identity = identity[:at]
	}
	return identity
}

// CxAdapter implements cx.ApplicationHandler on top of the HLR service.
type CxAdapter struct {
	service     *Service
	originHost  string
	originRealm string
	imsMode     bool // when true, emit SIP-Auth-Data-Item (IMS Cx) instead of Authentication-Info (S6a)
}

// NewCxAdapter creates a Cx application handler.
func NewCxAdapter(service *Service, originHost, originRealm string, imsMode bool) *CxAdapter {
	return &CxAdapter{service: service, originHost: originHost, originRealm: originRealm, imsMode: imsMode}
}

// HandleAAR answers an authentication request with generated EPS vectors.
// When imsMode is true, emits SIP-Auth-Data-Item (IMS Cx style).
// Otherwise emits Authentication-Info (S6a style).
func (a *CxAdapter) HandleAAR(ctx context.Context, aar *cx.AAR) (*cx.AAA, error) {
	answer := &cx.AAA{
		SessionID: aar.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm,
		UserName: aar.UserName, AuthRequestType: aar.AuthRequestType,
		AuthSessionState: aar.AuthSessionState,
	}
	imsi := NormalizeIdentity(aar.UserName)
	count := int(aar.NumberOfVectors)
	if count <= 0 {
		count = 1
	}
	vectors, err := a.service.Vectors(ctx, imsi, count, "EUTRAN")
	if err != nil {
		answer.ResultCode = cx.ResultCodeUserUnknown
		answer.ErrorMessage = err.Error()
		return answer, nil
	}
	info := &cx.AuthenticationInfo{}
	for i, v := range vectors {
		info.EUTRAN = append(info.EUTRAN, &cx.EUTRANVector{
			ItemNumber: uint32(i + 1),
			RAND:       v.RAND,
			XRES:       v.XRES,
			AUTN:       v.AUTN,
			KASME:      v.KASME,
		})
	}
	answer.ResultCode = cx.ResultCodeSuccess

	if a.imsMode {
		// IMS Cx style: SIP-Auth-Data-Item (AVP 612)
		answer.SIPAuthDataItem = &cx.SIPAuthDataItem{
			ItemNumber:              1,
			SIPAuthenticationScheme: "EAP-AKA",
			SIPServerName:           a.originHost,
			AuthenticationInfo:      info,
		}
	} else {
		// S6a style: Authentication-Info (AVP 1413)
		answer.AuthenticationInfo = info
	}
	return answer, nil
}

// HandleSAR answers a server assignment request with the subscriber profile.
func (a *CxAdapter) HandleSAR(ctx context.Context, sar *cx.SAR) (*cx.SAA, error) {
	answer := &cx.SAA{
		SessionID: sar.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm,
		UserName: sar.UserName, ServerName: sar.ServerName, AuthSessionState: sar.AuthSessionState,
	}
	imsi := NormalizeIdentity(sar.UserName)
	sub, err := a.service.Get(ctx, imsi)
	if err != nil {
		answer.ResultCode = cx.ResultCodeUserUnknown
		answer.ErrorMessage = "unknown subscriber"
		return answer, nil
	}
	answer.ResultCode = cx.ResultCodeSuccess
	switch sar.ServerAssignmentType {
	case cx.ServerAssignmentTypeUserDeregistration, cx.ServerAssignmentTypeDeregistration:
		answer.UserData = nil
	default:
		answer.UserData = a.service.UserData(sub)
	}
	return answer, nil
}

// HandleLIR answers a location info request.
func (a *CxAdapter) HandleLIR(ctx context.Context, lir *cx.LIR) (*cx.LIA, error) {
	answer := &cx.LIA{
		SessionID: lir.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm,
		UserName: lir.UserName,
	}
	info, err := a.service.Location(ctx, NormalizeIdentity(lir.UserName))
	if err != nil {
		answer.ResultCode = cx.ResultCodeUserUnknown
		answer.ErrorMessage = "unknown subscriber"
		return answer, nil
	}
	data, _ := json.Marshal(info)
	answer.ResultCode = cx.ResultCodeSuccess
	answer.UserData = data
	return answer, nil
}

// ShAdapter implements sh.ApplicationHandler on top of the HLR service.
type ShAdapter struct {
	service     *Service
	originHost  string
	originRealm string
}

// NewShAdapter creates an Sh application handler.
func NewShAdapter(service *Service, originHost, originRealm string) *ShAdapter {
	return &ShAdapter{service: service, originHost: originHost, originRealm: originRealm}
}

func (a *ShAdapter) lookup(ctx context.Context, id *sh.UserIdentity) (string, error) {
	if id == nil {
		return "", fmt.Errorf("sh: missing user identity")
	}
	switch {
	case id.PublicIdentity != "":
		return NormalizeIdentity(id.PublicIdentity), nil
	case id.MSISDN != "":
		sub, err := a.service.GetByMSISDN(ctx, id.MSISDN)
		if err != nil {
			return "", err
		}
		return sub.IMSI, nil
	default:
		return "", fmt.Errorf("sh: empty user identity")
	}
}

// HandleUDR returns subscriber data.
func (a *ShAdapter) HandleUDR(ctx context.Context, udr *sh.UDR) (*sh.UDA, error) {
	answer := &sh.UDA{
		SessionID: udr.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm,
		DataReference: udr.DataReference,
	}
	imsi, err := a.lookup(ctx, udr.UserIdentity)
	if err != nil {
		answer.ResultCode = sh.ResultCodeUserUnknown
		answer.ErrorMessage = err.Error()
		return answer, nil
	}
	sub, err := a.service.Get(ctx, imsi)
	if err != nil {
		answer.ResultCode = sh.ResultCodeUserUnknown
		answer.ErrorMessage = "unknown subscriber"
		return answer, nil
	}
	answer.ResultCode = sh.ResultCodeSuccess
	answer.UserData = a.service.UserData(sub)
	if a.service.metrics != nil {
		a.service.metrics.Inc("sigma_hlr_sh_requests_total", map[string]string{"command": "UDR"})
	}
	return answer, nil
}

// HandlePUR applies a profile update.
func (a *ShAdapter) HandlePUR(ctx context.Context, pur *sh.PUR) (*sh.PUA, error) {
	answer := &sh.PUA{SessionID: pur.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm}
	imsi, err := a.lookup(ctx, pur.UserIdentity)
	if err != nil {
		answer.ResultCode = sh.ResultCodeUserUnknown
		answer.ErrorMessage = err.Error()
		return answer, nil
	}
	sub, err := a.service.Get(ctx, imsi)
	if err != nil {
		answer.ResultCode = sh.ResultCodeUserUnknown
		answer.ErrorMessage = "unknown subscriber"
		return answer, nil
	}
	if err := a.service.ApplyUserData(ctx, sub, pur.UserData); err != nil {
		answer.ResultCode = sh.ResultCodeUnableToComply
		answer.ErrorMessage = err.Error()
		return answer, nil
	}
	answer.ResultCode = sh.ResultCodeSuccess
	if a.service.metrics != nil {
		a.service.metrics.Inc("sigma_hlr_sh_requests_total", map[string]string{"command": "PUR"})
	}
	return answer, nil
}

// HandleSNR creates a notification subscription.
func (a *ShAdapter) HandleSNR(ctx context.Context, snr *sh.SNR) (*sh.SNA, error) {
	answer := &sh.SNA{SessionID: snr.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm}
	if snr.SubsReqType == sh.SubsReqTypeUnsubscribe {
		answer.ResultCode = sh.ResultCodeSuccess
		return answer, nil
	}
	if _, err := a.lookup(ctx, snr.UserIdentity); err != nil {
		answer.ResultCode = sh.ResultCodeUserUnknown
		answer.ErrorMessage = err.Error()
		return answer, nil
	}
	answer.ResultCode = sh.ResultCodeSuccess
	answer.SubscriptionID = a.service.SubscriptionID()
	if a.service.metrics != nil {
		a.service.metrics.Inc("sigma_hlr_sh_requests_total", map[string]string{"command": "SNR"})
	}
	return answer, nil
}

// HandlePNR acknowledges a push notification.
func (a *ShAdapter) HandlePNR(ctx context.Context, pnr *sh.PNR) (*sh.PNA, error) {
	answer := &sh.PNA{SessionID: pnr.SessionID, OriginHost: a.originHost, OriginRealm: a.originRealm}
	if _, err := a.lookup(ctx, pnr.UserIdentity); err != nil {
		answer.ResultCode = sh.ResultCodeUserUnknown
		answer.ErrorMessage = err.Error()
		return answer, nil
	}
	answer.ResultCode = sh.ResultCodeSuccess
	return answer, nil
}
