package map3gpp

import (
	"errors"
	"fmt"

	"github.com/org/sigma/pkg/sigma-core/asn1"
)

// MAPLayer provides high-level MAP operations
type MAPLayer struct {
	codec *Codec
}

// NewMAPLayer creates a new MAP layer
func NewMAPLayer() *MAPLayer {
	return &MAPLayer{
		codec: NewCodec(),
	}
}

// EncodeMAPOperation encodes a complete MAP operation
func (m *MAPLayer) EncodeMAPOperation(opCode int, invokeID int, arg interface{}) ([]byte, error) {
	op := &Operation{
		OpCode:   opCode,
		InvokeID: invokeID,
		Argument: arg,
	}
	return m.codec.EncodeOperation(op)
}

// DecodeMAPRequest decodes a MAP request
func (m *MAPLayer) DecodeMAPRequest(data []byte) (*Operation, error) {
	return m.codec.DecodeRequest(data)
}

// DecodeMAPResponse decodes a MAP response
func (m *MAPLayer) DecodeMAPResponse(data []byte) (*Operation, error) {
	return m.codec.DecodeResponse(data)
}

// DecodeMAPOperation decodes a complete MAP operation (tries request then response)
func (m *MAPLayer) DecodeMAPOperation(data []byte) (*Operation, error) {
	return m.codec.DecodeOperation(data)
}

// EncodeArgument encodes a MAP argument
func (m *MAPLayer) EncodeArgument(opCode int, arg interface{}) (*asn1.Element, error) {
	return m.codec.EncodeArgument(opCode, arg)
}

// DecodeArgument decodes a MAP argument
func (m *MAPLayer) DecodeArgument(opCode int, elem *asn1.Element) (interface{}, error) {
	return m.codec.DecodeArgument(opCode, elem)
}

// ============================================================
// High-level USSD Operations
// ============================================================

// EncodeUSSDRequest encodes a USSD request
func (m *MAPLayer) EncodeUSSDRequest(invokeID int, ussdString string, dcs byte) ([]byte, error) {
	arg := &USSDArg{
		DataCodingScheme: dcs,
		USSDString:       EncodeUSSDString(ussdString, dcs),
	}
	return m.EncodeMAPOperation(OpCodeProcessUnstructuredSSRequest, invokeID, arg)
}

// DecodeUSSDRequest decodes a USSD request
func (m *MAPLayer) DecodeUSSDRequest(data []byte) (*USSDArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	if op.OpCode != OpCodeProcessUnstructuredSSRequest {
		return nil, errors.New("not a USSD request")
	}
	arg, ok := op.Argument.(*USSDArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeUSSDResponse encodes a USSD response
func (m *MAPLayer) EncodeUSSDResponse(invokeID int, ussdString string, dcs byte) ([]byte, error) {
	res := &USSDRes{
		DataCodingScheme: dcs,
		USSDString:       EncodeUSSDString(ussdString, dcs),
	}
	return m.EncodeMAPOperation(OpCodeProcessUnstructuredSSResponse, invokeID, res)
}

// DecodeUSSDResponse decodes a USSD response
func (m *MAPLayer) DecodeUSSDResponse(data []byte) (*USSDRes, error) {
	op, err := m.DecodeMAPResponse(data)
	if err != nil {
		return nil, err
	}
	if op.OpCode != OpCodeProcessUnstructuredSSResponse {
		return nil, errors.New("not a USSD response")
	}
	res, ok := op.Result.(*USSDRes)
	if !ok {
		return nil, errors.New("invalid result type")
	}
	return res, nil
}

// ============================================================
// High-level SMS Operations
// ============================================================

// EncodeSRIForSM encodes SendRoutingInfoForSM
func (m *MAPLayer) EncodeSRIForSM(invokeID int, msisdn, serviceCentreAddr []byte) ([]byte, error) {
	arg := &SRIForSMArg{
		MSISDN:            msisdn,
		ServiceCentreAddr: serviceCentreAddr,
	}
	return m.EncodeMAPOperation(OpCodeSendRoutingInfoForSM, invokeID, arg)
}

// DecodeSRIForSM decodes SendRoutingInfoForSM
func (m *MAPLayer) DecodeSRIForSM(data []byte) (*SRIForSMArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*SRIForSMArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeSRIForSMResponse encodes SRIForSM response
func (m *MAPLayer) EncodeSRIForSMResponse(invokeID int, imsi, mscNumber []byte) ([]byte, error) {
	res := &SRIForSMRes{
		IMSI:      imsi,
		MSCNumber: mscNumber,
	}
	return m.EncodeMAPOperation(OpCodeSendRoutingInfoForSM, invokeID, res)
}

// DecodeSRIForSMResponse decodes SRIForSM response
func (m *MAPLayer) DecodeSRIForSMResponse(data []byte) (*SRIForSMRes, error) {
	op, err := m.DecodeMAPResponse(data)
	if err != nil {
		return nil, err
	}
	res, ok := op.Result.(*SRIForSMRes)
	if !ok {
		return nil, errors.New("invalid result type")
	}
	return res, nil
}

// EncodeMTForwardSM encodes MT-ForwardSM
func (m *MAPLayer) EncodeMTForwardSM(invokeID int, imsi, tpdu []byte) ([]byte, error) {
	arg := &MTForwardSMArg{
		IMSI: imsi,
		TPDU: tpdu,
	}
	return m.EncodeMAPOperation(OpCodeMTForwardSM, invokeID, arg)
}

// DecodeMTForwardSM decodes MT-ForwardSM
func (m *MAPLayer) DecodeMTForwardSM(data []byte) (*MTForwardSMArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*MTForwardSMArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeMTForwardSMResponse encodes MT-ForwardSM response
func (m *MAPLayer) EncodeMTForwardSMResponse(invokeID int) ([]byte, error) {
	return m.EncodeMAPOperation(OpCodeMTForwardSM, invokeID, &MTForwardSMRes{})
}

// ============================================================
// High-level HLR Operations
// ============================================================

// EncodeInsertSubscriberData encodes InsertSubscriberData
func (m *MAPLayer) EncodeInsertSubscriberData(invokeID int, arg *InsertSubscriberDataArg) ([]byte, error) {
	return m.EncodeMAPOperation(OpCodeInsertSubscriberData, invokeID, arg)
}

// DecodeInsertSubscriberData decodes InsertSubscriberData
func (m *MAPLayer) DecodeInsertSubscriberData(data []byte) (*InsertSubscriberDataArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*InsertSubscriberDataArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeUpdateLocation encodes UpdateLocation
func (m *MAPLayer) EncodeUpdateLocation(invokeID int, arg *UpdateLocationArg) ([]byte, error) {
	return m.EncodeMAPOperation(OpCodeUpdateLocation, invokeID, arg)
}

// DecodeUpdateLocation decodes UpdateLocation
func (m *MAPLayer) DecodeUpdateLocation(data []byte) (*UpdateLocationArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*UpdateLocationArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeSendAuthenticationInfo encodes SendAuthenticationInfo
func (m *MAPLayer) EncodeSendAuthenticationInfo(invokeID int, imsi []byte, numVectors int) ([]byte, error) {
	arg := &SendAuthenticationInfoArg{
		IMSI:                  imsi,
		AuthenticationSetList: []int{numVectors},
	}
	return m.EncodeMAPOperation(OpCodeSendAuthenticationInfo, invokeID, arg)
}

// DecodeSendAuthenticationInfo decodes SendAuthenticationInfo
func (m *MAPLayer) DecodeSendAuthenticationInfo(data []byte) (*SendAuthenticationInfoArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*SendAuthenticationInfoArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeProvideRoamingNumber encodes ProvideRoamingNumber
func (m *MAPLayer) EncodeProvideRoamingNumber(invokeID int, msisdn []byte) ([]byte, error) {
	arg := &ProvideRoamingNumberArg{
		MSISDN: msisdn,
	}
	return m.EncodeMAPOperation(OpCodeProvideRoamingNumber, invokeID, arg)
}

// DecodeProvideRoamingNumber decodes ProvideRoamingNumber
func (m *MAPLayer) DecodeProvideRoamingNumber(data []byte) (*ProvideRoamingNumberArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*ProvideRoamingNumberArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeProvideRoamingNumberResponse encodes ProvideRoamingNumber response
func (m *MAPLayer) EncodeProvideRoamingNumberResponse(invokeID int, roamingNumber, lmsi []byte) ([]byte, error) {
	res := &ProvideRoamingNumberRes{
		RoamingNumber: roamingNumber,
		LMSI:          lmsi,
	}
	return m.EncodeMAPOperation(OpCodeProvideRoamingNumber, invokeID, res)
}

// DecodeProvideRoamingNumberResponse decodes ProvideRoamingNumber response
func (m *MAPLayer) DecodeProvideRoamingNumberResponse(data []byte) (*ProvideRoamingNumberRes, error) {
	op, err := m.DecodeMAPResponse(data)
	if err != nil {
		return nil, err
	}
	res, ok := op.Result.(*ProvideRoamingNumberRes)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return res, nil
}

// EncodeAnyTimeInterrogation encodes AnyTimeInterrogation
func (m *MAPLayer) EncodeAnyTimeInterrogation(invokeID int, imsi []byte, requestedInfo int) ([]byte, error) {
	arg := &AnyTimeInterrogationArg{
		IMSI:          imsi,
		RequestedInfo: requestedInfo,
	}
	return m.EncodeMAPOperation(OpCodeAnyTimeInterrogation, invokeID, arg)
}

// DecodeAnyTimeInterrogation decodes AnyTimeInterrogation
func (m *MAPLayer) DecodeAnyTimeInterrogation(data []byte) (*AnyTimeInterrogationArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*AnyTimeInterrogationArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeAnyTimeInterrogationResponse encodes AnyTimeInterrogation response
func (m *MAPLayer) EncodeAnyTimeInterrogationResponse(invokeID int, res *AnyTimeInterrogationRes) ([]byte, error) {
	return m.EncodeMAPOperation(OpCodeAnyTimeInterrogation, invokeID, res)
}

// DecodeAnyTimeInterrogationResponse decodes AnyTimeInterrogation response
func (m *MAPLayer) DecodeAnyTimeInterrogationResponse(data []byte) (*AnyTimeInterrogationRes, error) {
	op, err := m.DecodeMAPResponse(data)
	if err != nil {
		return nil, err
	}
	res, ok := op.Result.(*AnyTimeInterrogationRes)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return res, nil
}

// ============================================================
// High-level EIR Operations
// ============================================================

// EncodeCheckIMEI encodes CheckIMEI
func (m *MAPLayer) EncodeCheckIMEI(invokeID int, imei []byte) ([]byte, error) {
	arg := &CheckIMEIArg{
		IMEI: imei,
	}
	return m.EncodeMAPOperation(OpCodeCheckIMEI, invokeID, arg)
}

// DecodeCheckIMEI decodes CheckIMEI
func (m *MAPLayer) DecodeCheckIMEI(data []byte) (*CheckIMEIArg, error) {
	op, err := m.DecodeMAPOperation(data)
	if err != nil {
		return nil, err
	}
	arg, ok := op.Argument.(*CheckIMEIArg)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return arg, nil
}

// EncodeCheckIMEResponse encodes CheckIMEI response
func (m *MAPLayer) EncodeCheckIMEResponse(invokeID int, status int, imei []byte) ([]byte, error) {
	res := &CheckIMEIRes{
		EquipmentStatus: status,
		IMEI:            imei,
	}
	return m.EncodeMAPOperation(OpCodeCheckIMEI, invokeID, res)
}

// DecodeCheckIMEResponse decodes CheckIMEI response
func (m *MAPLayer) DecodeCheckIMEResponse(data []byte) (*CheckIMEIRes, error) {
	op, err := m.DecodeMAPResponse(data)
	if err != nil {
		return nil, err
	}
	res, ok := op.Result.(*CheckIMEIRes)
	if !ok {
		return nil, errors.New("invalid argument type")
	}
	return res, nil
}

// ============================================================
// SMS TPDU Helpers
// ============================================================

// BuildSMSDeliverTPDU builds an SMS-DELIVER TPDU
func BuildSMSDeliverTPDU(oa *Address, pid, dcs byte, scts, ud []byte) ([]byte, error) {
	tpdu := &SMSDeliverTPDU{
		TPMTI:  TPMTISMSDeliver,
		TPMMS:  false,
		TPRP:   false,
		TPUDHI: false,
		TPSRI:  false,
		TPLP:   false,
		TPVPF:  TPVPFNotPresent,
		TPOA:   *oa,
		TPPID:  pid,
		TPDCS:  dcs,
		TPSCTS: scts,
		TPUDL:  byte(len(ud)),
		TPUD:   ud,
	}

	return EncodeSMSDeliverTPDU(tpdu)
}

// BuildSMSSubmitTPDU builds an SMS-SUBMIT TPDU
func BuildSMSSubmitTPDU(da *Address, pid, dcs, vp byte, ud []byte) ([]byte, error) {
	tpdu := &SMSSubmitTPDU{
		TPMTI:  TPMTISMSSubmit,
		TPRD:   false,
		TPVPF:  TPVPFRelative,
		TPRP:   false,
		TPUDHI: false,
		TPSRR:  false,
		TPMR:   0,
		TPDA:   *da,
		TPPID:  pid,
		TPDCS:  dcs,
		TPSVP:  []byte{vp},
		TPUDL:  byte(len(ud)),
		TPUD:   ud,
	}

	return EncodeSMSSubmitTPDU(tpdu)
}

// EncodeSMSDeliverTPDU encodes SMS-DELIVER TPDU
func EncodeSMSDeliverTPDU(tpdu *SMSDeliverTPDU) ([]byte, error) {
	var buf []byte

	// First octet: TP-MTI | TP-MMS | TP-RP | TP-UDHI | TP-SRI | TP-LP | TP-VPF
	firstOctet := tpdu.TPMTI
	if tpdu.TPMMS {
		firstOctet |= 0x04
	}
	if tpdu.TPRP {
		firstOctet |= 0x08
	}
	if tpdu.TPUDHI {
		firstOctet |= 0x10
	}
	if tpdu.TPSRI {
		firstOctet |= 0x20
	}
	if tpdu.TPLP {
		firstOctet |= 0x40
	}
	firstOctet |= byte(tpdu.TPVPF << 6)
	buf = append(buf, firstOctet)

	// TP-OA
	buf = append(buf, tpdu.TPOA.Encode()...)

	// TP-PID
	buf = append(buf, tpdu.TPPID)

	// TP-DCS
	buf = append(buf, tpdu.TPDCS)

	// TP-SCTS (7 bytes)
	if len(tpdu.TPSCTS) == 7 {
		buf = append(buf, tpdu.TPSCTS...)
	} else {
		return nil, fmt.Errorf("invalid SCTS length: %d", len(tpdu.TPSCTS))
	}

	// TP-UDL
	buf = append(buf, tpdu.TPUDL)

	// TP-UD
	buf = append(buf, tpdu.TPUD...)

	return buf, nil
}

// EncodeSMSSubmitTPDU encodes SMS-SUBMIT TPDU
func EncodeSMSSubmitTPDU(tpdu *SMSSubmitTPDU) ([]byte, error) {
	var buf []byte

	// First octet: TP-MTI | TP-RD | TP-VPF | TP-RP | TP-UDHI | TP-SRR
	firstOctet := tpdu.TPMTI
	if tpdu.TPRD {
		firstOctet |= 0x04
	}
	firstOctet |= byte(tpdu.TPVPF << 3)
	if tpdu.TPRP {
		firstOctet |= 0x20
	}
	if tpdu.TPUDHI {
		firstOctet |= 0x40
	}
	if tpdu.TPSRR {
		firstOctet |= 0x80
	}
	buf = append(buf, firstOctet)

	// TP-MR
	buf = append(buf, tpdu.TPMR)

	// TP-DA
	buf = append(buf, tpdu.TPDA.Encode()...)

	// TP-PID
	buf = append(buf, tpdu.TPPID)

	// TP-DCS
	buf = append(buf, tpdu.TPDCS)

	// TP-VP
	buf = append(buf, tpdu.TPSVP...)

	// TP-UDL
	buf = append(buf, tpdu.TPUDL)

	// TP-UD
	buf = append(buf, tpdu.TPUD...)

	return buf, nil
}

// DecodeSMSDeliverTPDU decodes SMS-DELIVER TPDU
func DecodeSMSDeliverTPDU(data []byte) (*SMSDeliverTPDU, error) {
	if len(data) < 1 {
		return nil, errors.New("TPDU too short")
	}

	offset := 0
	tpdu := &SMSDeliverTPDU{}

	// First octet
	first := data[offset]
	offset++
	tpdu.TPMTI = first & 0x03
	tpdu.TPMMS = (first & 0x04) != 0
	tpdu.TPRP = (first & 0x08) != 0
	tpdu.TPUDHI = (first & 0x10) != 0
	tpdu.TPSRI = (first & 0x20) != 0
	tpdu.TPLP = (first & 0x40) != 0
	tpdu.TPVPF = int((first >> 6) & 0x03)

	// TP-OA
	oa, err := DecodeAddress(data[offset:])
	if err != nil {
		return nil, err
	}
	tpdu.TPOA = *oa
	// Address length: 1 byte length + 1 byte TON/NPI + ceil(digits/2) semi-octets
	addrLen := 2 + (int(data[offset])+1)/2
	offset += addrLen

	// TP-PID
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at PID")
	}
	tpdu.TPPID = data[offset]
	offset++

	// TP-DCS
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at DCS")
	}
	tpdu.TPDCS = data[offset]
	offset++

	// TP-SCTS (7 bytes)
	if offset+7 > len(data) {
		return nil, errors.New("TPDU truncated at SCTS")
	}
	tpdu.TPSCTS = data[offset : offset+7]
	offset += 7

	// TP-UDL
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at UDL")
	}
	tpdu.TPUDL = data[offset]
	offset++

	// TP-UD
	udLen := int(tpdu.TPUDL)
	if tpdu.TPDCS&0x0F == 0x00 || tpdu.TPDCS&0x0F == 0x0F {
		// GSM 7-bit: UDL is septets count
		udLen = (udLen*7 + 7) / 8
	}
	if offset+udLen > len(data) {
		udLen = len(data) - offset
	}
	tpdu.TPUD = data[offset : offset+udLen]

	return tpdu, nil
}

// DecodeSMSSubmitTPDU decodes SMS-SUBMIT TPDU
func DecodeSMSSubmitTPDU(data []byte) (*SMSSubmitTPDU, error) {
	if len(data) < 1 {
		return nil, errors.New("TPDU too short")
	}

	offset := 0
	tpdu := &SMSSubmitTPDU{}

	// First octet
	first := data[offset]
	offset++
	tpdu.TPMTI = first & 0x03
	tpdu.TPRD = (first & 0x04) != 0
	tpdu.TPVPF = int((first >> 3) & 0x03)
	tpdu.TPRP = (first & 0x20) != 0
	tpdu.TPUDHI = (first & 0x40) != 0
	tpdu.TPSRR = (first & 0x80) != 0

	// TP-MR
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at MR")
	}
	tpdu.TPMR = data[offset]
	offset++

	// TP-DA
	da, err := DecodeAddress(data[offset:])
	if err != nil {
		return nil, err
	}
	tpdu.TPDA = *da
	addrLen := 2 + (int(data[offset])+1)/2
	offset += addrLen

	// TP-PID
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at PID")
	}
	tpdu.TPPID = data[offset]
	offset++

	// TP-DCS
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at DCS")
	}
	tpdu.TPDCS = data[offset]
	offset++

	// TP-VP (depends on TP-VPF)
	if tpdu.TPVPF == TPVPFRelative {
		if offset >= len(data) {
			return nil, errors.New("TPDU truncated at VP")
		}
		tpdu.TPSVP = []byte{data[offset]}
		offset++
	} else if tpdu.TPVPF == TPVPFEnhanced || tpdu.TPVPF == TPVPFAbsolute {
		// 7 bytes for absolute/enhanced
		if offset+7 > len(data) {
			return nil, errors.New("TPDU truncated at VP")
		}
		tpdu.TPSVP = data[offset : offset+7]
		offset += 7
	}

	// TP-UDL
	if offset >= len(data) {
		return nil, errors.New("TPDU truncated at UDL")
	}
	tpdu.TPUDL = data[offset]
	offset++

	// TP-UD
	udLen := int(tpdu.TPUDL)
	if tpdu.TPDCS&0x0F == 0x00 || tpdu.TPDCS&0x0F == 0x0F {
		udLen = (udLen*7 + 7) / 8
	}
	if offset+udLen > len(data) {
		udLen = len(data) - offset
	}
	tpdu.TPUD = data[offset : offset+udLen]

	return tpdu, nil
}
