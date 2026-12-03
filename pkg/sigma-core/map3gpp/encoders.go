package map3gpp

import (
	"errors"

	"github.com/org/sigma/pkg/sigma-core/asn1"
)

// ============================================================
// USSD Encoders
// ============================================================

func encodeUSSDArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*USSDArg)
	if !ok {
		return nil, errors.New("invalid USSDArg type")
	}

	children := []*asn1.Element{
		asn1.MakeContextPrimitive(0, []byte{a.DataCodingScheme}),
		asn1.MakeContextPrimitive(1, a.USSDString),
	}
	return asn1.MakeSequence(children), nil
}

func encodeUSSDRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*USSDRes)
	if !ok {
		return nil, errors.New("invalid USSDRes type")
	}

	children := []*asn1.Element{
		asn1.MakeContextPrimitive(0, []byte{a.DataCodingScheme}),
		asn1.MakeContextPrimitive(1, a.USSDString),
	}
	return asn1.MakeSequence(children), nil
}

// ============================================================
// SMS Encoders
// ============================================================

func encodeSRIForSMArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*SRIForSMArg)
	if !ok {
		return nil, errors.New("invalid SRIForSMArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.MSISDN))
	if len(a.ServiceCentreAddr) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.ServiceCentreAddr))
	}
	if a.SMRPPRI > 0 {
		children = append(children, asn1.MakeContextPrimitive(2, asn1.EncodeInteger(int64(a.SMRPPRI))))
	}
	if a.AlertReason > 0 {
		children = append(children, asn1.MakeContextPrimitive(3, asn1.EncodeInteger(int64(a.AlertReason))))
	}
	return asn1.MakeSequence(children), nil
}

func encodeSRIForSMRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*SRIForSMRes)
	if !ok {
		return nil, errors.New("invalid SRIForSMRes type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMSI))
	children = append(children, asn1.MakeContextPrimitive(1, a.MSCNumber))
	if len(a.LMSI) > 0 {
		children = append(children, asn1.MakeContextPrimitive(2, a.LMSI))
	}
	if a.SMSSupport {
		children = append(children, asn1.MakeContextPrimitive(3, []byte{0x01}))
	}
	return asn1.MakeSequence(children), nil
}

func encodeMTForwardSMArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*MTForwardSMArg)
	if !ok {
		return nil, errors.New("invalid MTForwardSMArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMSI))
	children = append(children, asn1.MakeContextPrimitive(1, a.TPDU))
	if a.MoreMessagesToSend {
		children = append(children, asn1.MakeContextPrimitive(2, []byte{0x01}))
	}
	if a.AlertReason > 0 {
		children = append(children, asn1.MakeContextPrimitive(3, asn1.EncodeInteger(int64(a.AlertReason))))
	}
	return asn1.MakeSequence(children), nil
}

func encodeMTForwardSMRes(arg interface{}) (*asn1.Element, error) {
	// Empty result
	return asn1.MakeSequence([]*asn1.Element{}), nil
}

func encodeMOForwardSMArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*MOForwardSMArg)
	if !ok {
		return nil, errors.New("invalid MOForwardSMArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.TPDU))
	if len(a.ServiceCentreAddr) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.ServiceCentreAddr))
	}
	return asn1.MakeSequence(children), nil
}

func encodeMOForwardSMRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*MOForwardSMRes)
	if !ok {
		return nil, errors.New("invalid MOForwardSMRes type")
	}

	var children []*asn1.Element
	if len(a.RPACK) > 0 {
		children = append(children, asn1.MakeContextPrimitive(0, a.RPACK))
	}
	if len(a.RPDU) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.RPDU))
	}
	return asn1.MakeSequence(children), nil
}

func encodeReportSMDeliveryStatusArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*ReportSMDeliveryStatusArg)
	if !ok {
		return nil, errors.New("invalid ReportSMDeliveryStatusArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMSI))
	children = append(children, asn1.MakeContextPrimitive(1, a.ServiceCentreAddr))
	children = append(children, asn1.MakeContextPrimitive(2, asn1.EncodeInteger(int64(a.DeliveryOutcome))))
	if a.FailureCause > 0 {
		children = append(children, asn1.MakeContextPrimitive(3, asn1.EncodeInteger(int64(a.FailureCause))))
	}
	if a.MoreMessagesToSend {
		children = append(children, asn1.MakeContextPrimitive(4, []byte{0x01}))
	}
	return asn1.MakeSequence(children), nil
}

func encodeReportSMDeliveryStatusRes(arg interface{}) (*asn1.Element, error) {
	return asn1.MakeSequence([]*asn1.Element{}), nil
}

// ============================================================
// HLR Encoders
// ============================================================

func encodeInsertSubscriberDataArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*InsertSubscriberDataArg)
	if !ok {
		return nil, errors.New("invalid InsertSubscriberDataArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMSI))
	if len(a.MSISDN) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.MSISDN))
	}
	children = append(children, asn1.MakeContextPrimitive(2, asn1.EncodeInteger(int64(a.Category))))
	children = append(children, asn1.MakeContextPrimitive(3, asn1.EncodeInteger(int64(a.SubscriberStatus))))
	if len(a.RegionalSubscription) > 0 {
		children = append(children, asn1.MakeContextPrimitive(4, a.RegionalSubscription))
	}
	if len(a.CAMELSubscriptionInfo) > 0 {
		children = append(children, asn1.MakeContextPrimitive(5, a.CAMELSubscriptionInfo))
	}
	if len(a.ODB) > 0 {
		children = append(children, asn1.MakeContextPrimitive(6, a.ODB))
	}
	if a.SupportedCAMELPhases > 0 {
		children = append(children, asn1.MakeContextPrimitive(7, asn1.EncodeInteger(int64(a.SupportedCAMELPhases))))
	}
	if a.VLRSupervision {
		children = append(children, asn1.MakeContextPrimitive(8, []byte{0x01}))
	}
	if len(a.LSAInformation) > 0 {
		children = append(children, asn1.MakeContextPrimitive(9, a.LSAInformation))
	}
	if a.ISTAlertTimer > 0 {
		children = append(children, asn1.MakeContextPrimitive(10, asn1.EncodeInteger(int64(a.ISTAlertTimer))))
	}
	return asn1.MakeSequence(children), nil
}

func encodeDeleteSubscriberDataArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*DeleteSubscriberDataArg)
	if !ok {
		return nil, errors.New("invalid DeleteSubscriberDataArg type")
	}

	children := []*asn1.Element{
		asn1.MakeContextPrimitive(0, a.IMSI),
		asn1.MakeContextPrimitive(1, a.VLRNumber),
		asn1.MakeContextPrimitive(2, asn1.EncodeInteger(int64(a.CancellationType))),
	}
	return asn1.MakeSequence(children), nil
}

func encodeProvideRoamingNumberArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*ProvideRoamingNumberArg)
	if !ok {
		return nil, errors.New("invalid ProvideRoamingNumberArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.MSISDN))
	if a.RequestedNumberType > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, asn1.EncodeInteger(int64(a.RequestedNumberType))))
	}
	if len(a.LMSI) > 0 {
		children = append(children, asn1.MakeContextPrimitive(2, a.LMSI))
	}
	return asn1.MakeSequence(children), nil
}

func encodeProvideRoamingNumberRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*ProvideRoamingNumberRes)
	if !ok {
		return nil, errors.New("invalid ProvideRoamingNumberRes type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.RoamingNumber))
	if len(a.LMSI) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.LMSI))
	}
	return asn1.MakeSequence(children), nil
}

func encodeSendAuthenticationInfoArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*SendAuthenticationInfoArg)
	if !ok {
		return nil, errors.New("invalid SendAuthenticationInfoArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMSI))
	for _, v := range a.AuthenticationSetList {
		children = append(children, asn1.MakeContextPrimitive(1, asn1.EncodeInteger(int64(v))))
	}
	if len(a.ResyncInfo) > 0 {
		children = append(children, asn1.MakeContextPrimitive(2, a.ResyncInfo))
	}
	return asn1.MakeSequence(children), nil
}

func encodeSendAuthenticationInfoRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*SendAuthenticationInfoRes)
	if !ok {
		return nil, errors.New("invalid SendAuthenticationInfoRes type")
	}

	var vecChildren []*asn1.Element
	for _, info := range a.AuthenticationInfoList {
		var infoChildren []*asn1.Element
		if info.EUTRANVector != nil {
			infoChildren = append(infoChildren, asn1.MakeContextTag(0, encodeEUTRANVector(info.EUTRANVector)))
		}
		if info.UTRANVector != nil {
			infoChildren = append(infoChildren, asn1.MakeContextTag(1, encodeUTRANVector(info.UTRANVector)))
		}
		if info.GERANVector != nil {
			infoChildren = append(infoChildren, asn1.MakeContextTag(2, encodeGERANVector(info.GERANVector)))
		}
		vecChildren = append(vecChildren, asn1.MakeSequence(infoChildren))
	}

	children := []*asn1.Element{
		asn1.MakeContextTag(0, asn1.MakeSequence(vecChildren)),
	}
	return asn1.MakeSequence(children), nil
}

func encodeUpdateLocationArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*UpdateLocationArg)
	if !ok {
		return nil, errors.New("invalid UpdateLocationArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMSI))
	if len(a.MSISDN) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.MSISDN))
	}
	children = append(children, asn1.MakeContextPrimitive(2, a.LMSI))
	if len(a.CellGlobalID) > 0 {
		children = append(children, asn1.MakeContextPrimitive(3, a.CellGlobalID))
	}
	children = append(children, asn1.MakeContextPrimitive(4, a.LocationAreaID))
	children = append(children, asn1.MakeContextPrimitive(5, a.VLRNumber))
	if len(a.MSCNumber) > 0 {
		children = append(children, asn1.MakeContextPrimitive(6, a.MSCNumber))
	}
	if a.SupportedCAMELPhases > 0 {
		children = append(children, asn1.MakeContextPrimitive(7, asn1.EncodeInteger(int64(a.SupportedCAMELPhases))))
	}
	if a.ISTAlertTimer > 0 {
		children = append(children, asn1.MakeContextPrimitive(8, asn1.EncodeInteger(int64(a.ISTAlertTimer))))
	}
	if len(a.IMEI) > 0 {
		children = append(children, asn1.MakeContextPrimitive(9, a.IMEI))
	}
	if len(a.IMEISV) > 0 {
		children = append(children, asn1.MakeContextPrimitive(10, a.IMEISV))
	}
	return asn1.MakeSequence(children), nil
}

func encodeUpdateLocationRes(arg interface{}) (*asn1.Element, error) {
	return encodeInsertSubscriberDataArg(arg)
}

func encodeCancelLocationArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*CancelLocationArg)
	if !ok {
		return nil, errors.New("invalid CancelLocationArg type")
	}

	children := []*asn1.Element{
		asn1.MakeContextPrimitive(0, a.IMSI),
		asn1.MakeContextPrimitive(1, asn1.EncodeInteger(int64(a.CancellationType))),
	}
	return asn1.MakeSequence(children), nil
}

func encodePurgeMSArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*PurgeMSArg)
	if !ok {
		return nil, errors.New("invalid PurgeMSArg type")
	}

	children := []*asn1.Element{
		asn1.MakeContextPrimitive(0, a.IMSI),
		asn1.MakeContextPrimitive(1, a.VLR),
	}
	return asn1.MakeSequence(children), nil
}

func encodeAnyTimeInterrogationArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*AnyTimeInterrogationArg)
	if !ok {
		return nil, errors.New("invalid AnyTimeInterrogationArg type")
	}

	children := []*asn1.Element{
		asn1.MakeContextPrimitive(0, a.IMSI),
		asn1.MakeContextPrimitive(1, asn1.EncodeInteger(int64(a.RequestedInfo))),
	}
	return asn1.MakeSequence(children), nil
}

func encodeAnyTimeInterrogationRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*AnyTimeInterrogationRes)
	if !ok {
		return nil, errors.New("invalid AnyTimeInterrogationRes type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, asn1.EncodeInteger(int64(a.SubscriberStatus))))
	if len(a.CurrentLocation) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.CurrentLocation))
	}
	if len(a.IMSI) > 0 {
		children = append(children, asn1.MakeContextPrimitive(2, a.IMSI))
	}
	if len(a.MSISDN) > 0 {
		children = append(children, asn1.MakeContextPrimitive(3, a.MSISDN))
	}
	if a.RoamingRestricted {
		children = append(children, asn1.MakeContextPrimitive(4, []byte{0x01}))
	}
	return asn1.MakeSequence(children), nil
}

// ============================================================
// EIR Encoders
// ============================================================

func encodeCheckIMEIArg(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*CheckIMEIArg)
	if !ok {
		return nil, errors.New("invalid CheckIMEIArg type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, a.IMEI))
	if a.EquipmentStatus > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, asn1.EncodeInteger(int64(a.EquipmentStatus))))
	}
	return asn1.MakeSequence(children), nil
}

func encodeCheckIMEIRes(arg interface{}) (*asn1.Element, error) {
	a, ok := arg.(*CheckIMEIRes)
	if !ok {
		return nil, errors.New("invalid CheckIMEIRes type")
	}

	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, asn1.EncodeInteger(int64(a.EquipmentStatus))))
	if len(a.IMEI) > 0 {
		children = append(children, asn1.MakeContextPrimitive(1, a.IMEI))
	}
	return asn1.MakeSequence(children), nil
}

// ============================================================
// Authentication Vector Encoders
// ============================================================

func encodeEUTRANVector(v *EUTRANVector) *asn1.Element {
	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, v.RAND))
	children = append(children, asn1.MakeContextPrimitive(1, v.XRES))
	children = append(children, asn1.MakeContextPrimitive(2, v.AUTN))
	children = append(children, asn1.MakeContextPrimitive(3, v.KASME))
	return asn1.MakeSequence(children)
}

func encodeUTRANVector(v *UTRANVector) *asn1.Element {
	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, v.RAND))
	children = append(children, asn1.MakeContextPrimitive(1, v.XRES))
	children = append(children, asn1.MakeContextPrimitive(2, v.AUTN))
	children = append(children, asn1.MakeContextPrimitive(3, v.CK))
	children = append(children, asn1.MakeContextPrimitive(4, v.IK))
	return asn1.MakeSequence(children)
}

func encodeGERANVector(v *GERANVector) *asn1.Element {
	var children []*asn1.Element
	children = append(children, asn1.MakeContextPrimitive(0, v.RAND))
	children = append(children, asn1.MakeContextPrimitive(1, v.SRES))
	children = append(children, asn1.MakeContextPrimitive(2, v.Kc))
	return asn1.MakeSequence(children)
}
