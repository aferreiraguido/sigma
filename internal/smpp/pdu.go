// Package smpp implements the subset of SMPP 3.4 used by SIGMA to talk to the
// OMEGA omnichannel gateway: bind, submit_sm, deliver_sm, enquire_link and
// unbind, including optional TLVs.
package smpp

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
)

// SMPP command identifiers.
const (
	CmdGenericNack         = 0x80000000
	CmdBindReceiver        = 0x00000001
	CmdBindReceiverResp    = 0x80000001
	CmdBindTransmitter     = 0x00000002
	CmdBindTransmitterResp = 0x80000002
	CmdQuerySM             = 0x00000003
	CmdQuerySMResp         = 0x80000003
	CmdSubmitSM            = 0x00000004
	CmdSubmitSMResp        = 0x80000004
	CmdDeliverSM           = 0x00000005
	CmdDeliverSMResp       = 0x80000005
	CmdUnbind              = 0x00000006
	CmdUnbindResp          = 0x80000006
	CmdReplaceSM           = 0x00000007
	CmdReplaceSMResp       = 0x80000007
	CmdCancelSM            = 0x00000008
	CmdCancelSMResp        = 0x80000008
	CmdBindTransceiver     = 0x00000009
	CmdBindTransceiverResp = 0x80000009
	CmdOutbind             = 0x0000000B
	CmdEnquireLink         = 0x00000015
	CmdEnquireLinkResp     = 0x80000015
)

// SMPP command status values.
const (
	StatusOK                  = 0x00000000
	StatusInvMsgLen           = 0x00000001
	StatusInvCmdLen           = 0x00000002
	StatusInvCmdID            = 0x00000003
	StatusInvBindStatus       = 0x00000004
	StatusAlreadyBound        = 0x00000005
	StatusInvPriorityFlag     = 0x00000008
	StatusInvRegDeliveryFlag  = 0x00000009
	StatusInvSrcAddrTON       = 0x0000000A
	StatusInvSrcAddrNPI       = 0x0000000B
	StatusInvDestAddrTON      = 0x0000000C
	StatusInvDestAddrNPI      = 0x0000000D
	StatusInvMsgID            = 0x0000000E
	StatusInvNumberOfDests    = 0x0000000F
	StatusInvDataCoding       = 0x00000011
	StatusInvSmLength         = 0x00000012
	StatusInvSystemType       = 0x00000013
	StatusInvPassword         = 0x00000014
	StatusInvSystemID         = 0x00000015
	StatusInvServiceType      = 0x00000016
	StatusInvInterfaceVersion = 0x00000019
	StatusInvTLV              = 0x0000001A
	StatusSysErr              = 0x00000040
	StatusInvBind             = 0x00000045
	StatusThrottled           = 0x00000058
)

// TLV tags used by SIGMA.
const (
	TagReceiptedMessageID = 0x001E
	TagSARMsgRefNum       = 0x020C
	TagSARTotalSegments   = 0x020E
	TagSARSegmentSeqnum   = 0x020F
	TagMessagePayload     = 0x0424
	TagSCInterfaceVersion = 0x0210
)

// Interface versions.
const (
	InterfaceVersion34 byte = 0x34
)

// TLV is an optional SMPP parameter.
type TLV struct {
	Tag   uint16
	Value []byte
}

// TLVs is an ordered TLV list.
type TLVs []TLV

// Get returns the value of the first TLV with the tag.
func (t TLVs) Get(tag uint16) ([]byte, bool) {
	for _, tlv := range t {
		if tlv.Tag == tag {
			return tlv.Value, true
		}
	}
	return nil, false
}

// GetString returns a C-octet-string TLV.
func (t TLVs) GetString(tag uint16) string {
	v, ok := t.Get(tag)
	if !ok {
		return ""
	}
	return strings.TrimRight(string(v), "\x00")
}

// Set replaces or appends a TLV.
func (t *TLVs) Set(tag uint16, value []byte) {
	for i := range *t {
		if (*t)[i].Tag == tag {
			(*t)[i].Value = value
			return
		}
	}
	*t = append(*t, TLV{Tag: tag, Value: value})
}

// Address is an SMPP address triplet.
type Address struct {
	TON  byte
	NPI  byte
	Addr string
}

// Bind is a bind_receiver/transmitter/transceiver body.
type Bind struct {
	SystemID         string
	Password         string
	SystemType       string
	InterfaceVersion byte
	Address          Address
	AddressRange     string
	TLVs             TLVs
}

// BindResp is a bind response body.
type BindResp struct {
	SystemID string
	TLVs     TLVs
}

// SubmitSM is a submit_sm body.
type SubmitSM struct {
	ServiceType          string
	Source               Address
	Destination          Address
	ESMClass             byte
	ProtocolID           byte
	PriorityFlag         byte
	ScheduleDeliveryTime string
	ValidityPeriod       string
	RegisteredDelivery   byte
	ReplaceIfPresentFlag byte
	DataCoding           byte
	SMDefaultMsgID       byte
	ShortMessage         []byte
	TLVs                 TLVs
}

// DeliverSM is a deliver_sm body.
type DeliverSM struct {
	ServiceType          string
	Source               Address
	Destination          Address
	ESMClass             byte
	ProtocolID           byte
	PriorityFlag         byte
	ScheduleDeliveryTime string
	ValidityPeriod       string
	RegisteredDelivery   byte
	ReplaceIfPresentFlag byte
	DataCoding           byte
	SMDefaultMsgID       byte
	ShortMessage         []byte
	TLVs                 TLVs
}

// Resp is a submit_sm_resp or deliver_sm_resp body.
type Resp struct {
	MessageID string
	TLVs      TLVs
}

// Empty is used by enquire_link and unbind.
type Empty struct{}

// PDU is a decoded SMPP protocol data unit.
type PDU struct {
	ID       uint32
	Status   uint32
	Sequence uint32
	Body     interface{}
}

// Error builds an error for an SMPP status code.
func StatusError(status uint32) error {
	if status == StatusOK {
		return nil
	}
	return fmt.Errorf("smpp: command failed with status 0x%08x", status)
}

// Encode serialises a PDU.
func Encode(pdu *PDU) ([]byte, error) {
	body, err := encodeBody(pdu.ID, pdu.Body)
	if err != nil {
		return nil, err
	}
	header := make([]byte, 16, 16+len(body))
	binary.BigEndian.PutUint32(header[0:4], uint32(16+len(body)))
	binary.BigEndian.PutUint32(header[4:8], pdu.ID)
	binary.BigEndian.PutUint32(header[8:12], pdu.Status)
	binary.BigEndian.PutUint32(header[12:16], pdu.Sequence)
	return append(header, body...), nil
}

// Decode parses raw PDU bytes.
func Decode(data []byte) (*PDU, error) {
	if len(data) < 16 {
		return nil, errors.New("smpp: PDU shorter than header")
	}
	length := binary.BigEndian.Uint32(data[0:4])
	if int(length) != len(data) {
		return nil, fmt.Errorf("smpp: length field %d does not match buffer %d", length, len(data))
	}
	pdu := &PDU{
		ID:       binary.BigEndian.Uint32(data[4:8]),
		Status:   binary.BigEndian.Uint32(data[8:12]),
		Sequence: binary.BigEndian.Uint32(data[12:16]),
	}
	body, err := decodeBody(pdu.ID, data[16:])
	if err != nil {
		return nil, err
	}
	pdu.Body = body
	return pdu, nil
}

// Read reads one PDU from r.
func Read(r io.Reader) (*PDU, error) {
	header := make([]byte, 16)
	if _, err := io.ReadFull(r, header); err != nil {
		return nil, err
	}
	length := binary.BigEndian.Uint32(header[0:4])
	switch {
	case length < 16:
		return nil, fmt.Errorf("smpp: invalid PDU length %d", length)
	case length > 1<<20:
		return nil, fmt.Errorf("smpp: PDU too large (%d bytes)", length)
	}
	data := make([]byte, length)
	copy(data, header)
	if _, err := io.ReadFull(r, data[16:]); err != nil {
		return nil, err
	}
	return Decode(data)
}

// Write serialises and writes a PDU.
func Write(w io.Writer, pdu *PDU) error {
	data, err := Encode(pdu)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func encodeBody(id uint32, body interface{}) ([]byte, error) {
	switch id {
	case CmdBindReceiver, CmdBindTransmitter, CmdBindTransceiver:
		b, ok := body.(*Bind)
		if !ok {
			return nil, fmt.Errorf("smpp: expected *Bind for 0x%08x", id)
		}
		return encodeBind(b)
	case CmdBindReceiverResp, CmdBindTransmitterResp, CmdBindTransceiverResp:
		b, ok := body.(*BindResp)
		if !ok {
			return nil, fmt.Errorf("smpp: expected *BindResp for 0x%08x", id)
		}
		out := appendCString(nil, b.SystemID)
		return appendTLVs(out, b.TLVs), nil
	case CmdSubmitSM:
		b, ok := body.(*SubmitSM)
		if !ok {
			return nil, errors.New("smpp: expected *SubmitSM")
		}
		out := encodeShortMessage(b.ServiceType, b.Source, b.Destination, b.ESMClass, b.ProtocolID,
			b.PriorityFlag, b.ScheduleDeliveryTime, b.ValidityPeriod, b.RegisteredDelivery,
			b.ReplaceIfPresentFlag, b.DataCoding, b.SMDefaultMsgID, b.ShortMessage)
		return appendTLVs(out, b.TLVs), nil
	case CmdDeliverSM:
		b, ok := body.(*DeliverSM)
		if !ok {
			return nil, errors.New("smpp: expected *DeliverSM")
		}
		out := encodeShortMessage(b.ServiceType, b.Source, b.Destination, b.ESMClass, b.ProtocolID,
			b.PriorityFlag, b.ScheduleDeliveryTime, b.ValidityPeriod, b.RegisteredDelivery,
			b.ReplaceIfPresentFlag, b.DataCoding, b.SMDefaultMsgID, b.ShortMessage)
		return appendTLVs(out, b.TLVs), nil
	case CmdSubmitSMResp, CmdDeliverSMResp, CmdQuerySMResp, CmdReplaceSMResp, CmdCancelSMResp:
		if r, ok := body.(*Resp); ok {
			out := appendCString(nil, r.MessageID)
			return appendTLVs(out, r.TLVs), nil
		}
		return nil, fmt.Errorf("smpp: expected *Resp for 0x%08x", id)
	case CmdEnquireLink, CmdEnquireLinkResp, CmdUnbind, CmdUnbindResp, CmdGenericNack:
		return nil, nil
	default:
		return nil, fmt.Errorf("smpp: unsupported command 0x%08x", id)
	}
}

func decodeBody(id uint32, data []byte) (interface{}, error) {
	switch id {
	case CmdBindReceiver, CmdBindTransmitter, CmdBindTransceiver:
		return decodeBind(data)
	case CmdBindReceiverResp, CmdBindTransmitterResp, CmdBindTransceiverResp:
		systemID, rest, err := readCString(data)
		if err != nil {
			return nil, err
		}
		tlvs, err := decodeTLVs(rest)
		if err != nil {
			return nil, err
		}
		return &BindResp{SystemID: systemID, TLVs: tlvs}, nil
	case CmdSubmitSM:
		return decodeShortMessage(data, false)
	case CmdDeliverSM:
		return decodeShortMessage(data, true)
	case CmdSubmitSMResp, CmdDeliverSMResp, CmdQuerySMResp:
		messageID, rest, err := readCString(data)
		if err != nil {
			return nil, err
		}
		tlvs, err := decodeTLVs(rest)
		if err != nil {
			return nil, err
		}
		return &Resp{MessageID: messageID, TLVs: tlvs}, nil
	case CmdEnquireLink, CmdEnquireLinkResp, CmdUnbind, CmdUnbindResp, CmdGenericNack:
		return &Empty{}, nil
	default:
		return &Empty{}, nil
	}
}

func encodeBind(b *Bind) ([]byte, error) {
	version := b.InterfaceVersion
	if version == 0 {
		version = InterfaceVersion34
	}
	out := make([]byte, 0, 64)
	out = appendCString(out, b.SystemID)
	out = appendCString(out, b.Password)
	out = appendCString(out, b.SystemType)
	out = append(out, version, b.Address.TON, b.Address.NPI)
	out = appendCString(out, b.AddressRange)
	return appendTLVs(out, b.TLVs), nil
}

func decodeBind(data []byte) (*Bind, error) {
	systemID, rest, err := readCString(data)
	if err != nil {
		return nil, err
	}
	password, rest, err := readCString(rest)
	if err != nil {
		return nil, err
	}
	systemType, rest, err := readCString(rest)
	if err != nil {
		return nil, err
	}
	if len(rest) < 3 {
		return nil, errors.New("smpp: truncated bind body")
	}
	version := rest[0]
	ton := rest[1]
	npi := rest[2]
	rest = rest[3:]
	addressRange, rest, err := readCString(rest)
	if err != nil {
		return nil, err
	}
	tlvs, err := decodeTLVs(rest)
	if err != nil {
		return nil, err
	}
	return &Bind{
		SystemID: systemID, Password: password, SystemType: systemType,
		InterfaceVersion: version, Address: Address{TON: ton, NPI: npi}, AddressRange: addressRange,
		TLVs: tlvs,
	}, nil
}

func encodeShortMessage(serviceType string, src, dst Address, esmClass, protocolID, priority byte,
	schedule, validity string, registeredDelivery, replaceFlag, dataCoding, defaultMsgID byte, shortMessage []byte) []byte {
	out := make([]byte, 0, 64+len(shortMessage))
	out = appendCString(out, serviceType)
	out = append(out, src.TON, src.NPI)
	out = appendCString(out, src.Addr)
	out = append(out, dst.TON, dst.NPI)
	out = appendCString(out, dst.Addr)
	out = append(out, esmClass, protocolID, priority)
	out = appendCString(out, schedule)
	out = appendCString(out, validity)
	out = append(out, registeredDelivery, replaceFlag, dataCoding, defaultMsgID)
	if len(shortMessage) > 255 {
		shortMessage = shortMessage[:255]
	}
	out = append(out, byte(len(shortMessage)))
	out = append(out, shortMessage...)
	return out
}

func decodeShortMessage(data []byte, deliver bool) (interface{}, error) {
	serviceType, rest, err := readCString(data)
	if err != nil {
		return nil, err
	}
	if len(rest) < 2 {
		return nil, errors.New("smpp: truncated source address")
	}
	src := Address{TON: rest[0], NPI: rest[1]}
	src.Addr, rest, err = readCString(rest[2:])
	if err != nil {
		return nil, err
	}
	if len(rest) < 2 {
		return nil, errors.New("smpp: truncated destination address")
	}
	dst := Address{TON: rest[0], NPI: rest[1]}
	dst.Addr, rest, err = readCString(rest[2:])
	if err != nil {
		return nil, err
	}
	if len(rest) < 3 {
		return nil, errors.New("smpp: truncated message flags")
	}
	esmClass, protocolID, priority := rest[0], rest[1], rest[2]
	rest = rest[3:]
	schedule, rest, err := readCString(rest)
	if err != nil {
		return nil, err
	}
	validity, rest, err := readCString(rest)
	if err != nil {
		return nil, err
	}
	if len(rest) < 5 {
		return nil, errors.New("smpp: truncated message attributes")
	}
	registeredDelivery := rest[0]
	replaceFlag := rest[1]
	dataCoding := rest[2]
	defaultMsgID := rest[3]
	smLength := int(rest[4])
	rest = rest[5:]
	if len(rest) < smLength {
		return nil, errors.New("smpp: truncated short message")
	}
	shortMessage := append([]byte(nil), rest[:smLength]...)
	tlvs, err := decodeTLVs(rest[smLength:])
	if err != nil {
		return nil, err
	}
	if deliver {
		return &DeliverSM{
			ServiceType: serviceType, Source: src, Destination: dst,
			ESMClass: esmClass, ProtocolID: protocolID, PriorityFlag: priority,
			ScheduleDeliveryTime: schedule, ValidityPeriod: validity,
			RegisteredDelivery: registeredDelivery, ReplaceIfPresentFlag: replaceFlag,
			DataCoding: dataCoding, SMDefaultMsgID: defaultMsgID, ShortMessage: shortMessage, TLVs: tlvs,
		}, nil
	}
	return &SubmitSM{
		ServiceType: serviceType, Source: src, Destination: dst,
		ESMClass: esmClass, ProtocolID: protocolID, PriorityFlag: priority,
		ScheduleDeliveryTime: schedule, ValidityPeriod: validity,
		RegisteredDelivery: registeredDelivery, ReplaceIfPresentFlag: replaceFlag,
		DataCoding: dataCoding, SMDefaultMsgID: defaultMsgID, ShortMessage: shortMessage, TLVs: tlvs,
	}, nil
}

func appendCString(dst []byte, s string) []byte {
	dst = append(dst, s...)
	return append(dst, 0)
}

func readCString(data []byte) (string, []byte, error) {
	for i, b := range data {
		if b == 0 {
			return string(data[:i]), data[i+1:], nil
		}
	}
	return "", nil, errors.New("smpp: unterminated C-string")
}

func appendTLVs(dst []byte, tlvs TLVs) []byte {
	for _, tlv := range tlvs {
		dst = binary.BigEndian.AppendUint16(dst, tlv.Tag)
		dst = binary.BigEndian.AppendUint16(dst, uint16(len(tlv.Value)))
		dst = append(dst, tlv.Value...)
	}
	return dst
}

func decodeTLVs(data []byte) (TLVs, error) {
	var out TLVs
	for len(data) > 0 {
		if len(data) < 4 {
			return nil, errors.New("smpp: truncated TLV header")
		}
		tag := binary.BigEndian.Uint16(data[0:2])
		length := int(binary.BigEndian.Uint16(data[2:4]))
		data = data[4:]
		if len(data) < length {
			return nil, errors.New("smpp: truncated TLV value")
		}
		out = append(out, TLV{Tag: tag, Value: append([]byte(nil), data[:length]...)})
		data = data[length:]
	}
	return out, nil
}

// CommandName returns a human readable command name.
func CommandName(id uint32) string {
	switch id {
	case CmdGenericNack:
		return "generic_nack"
	case CmdBindReceiver:
		return "bind_receiver"
	case CmdBindReceiverResp:
		return "bind_receiver_resp"
	case CmdBindTransmitter:
		return "bind_transmitter"
	case CmdBindTransmitterResp:
		return "bind_transmitter_resp"
	case CmdSubmitSM:
		return "submit_sm"
	case CmdSubmitSMResp:
		return "submit_sm_resp"
	case CmdDeliverSM:
		return "deliver_sm"
	case CmdDeliverSMResp:
		return "deliver_sm_resp"
	case CmdUnbind:
		return "unbind"
	case CmdUnbindResp:
		return "unbind_resp"
	case CmdBindTransceiver:
		return "bind_transceiver"
	case CmdBindTransceiverResp:
		return "bind_transceiver_resp"
	case CmdEnquireLink:
		return "enquire_link"
	case CmdEnquireLinkResp:
		return "enquire_link_resp"
	case CmdQuerySM:
		return "query_sm"
	case CmdQuerySMResp:
		return "query_sm_resp"
	default:
		return fmt.Sprintf("0x%08x", id)
	}
}
