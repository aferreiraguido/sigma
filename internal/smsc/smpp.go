package smsc

import (
	"context"
	"encoding/binary"
	"strings"
	"unicode/utf16"

	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/smpp"
	"github.com/org/sigma/internal/sms"
	"github.com/org/sigma/internal/storage"
)

// SMPPHandler adapts an SMPP server to the SMSC service.
type SMPPHandler struct {
	service *Service
}

// NewSMPPHandler creates an SMPP handler backed by the service.
func NewSMPPHandler(service *Service) *SMPPHandler {
	return &SMPPHandler{service: service}
}

// HandleBind implements smpp.Handler.
func (h *SMPPHandler) HandleBind(_ context.Context, _ *smpp.Session, _ *smpp.Bind) error {
	return nil
}

// HandleSubmit implements smpp.Handler.
func (h *SMPPHandler) HandleSubmit(ctx context.Context, _ *smpp.Session, submit *smpp.SubmitSM) (*smpp.Resp, error) {
	if submit == nil {
		return nil, storage.ErrInvalid
	}
	request := &proto.SMSSubmit{
		Source:             submit.Source.Addr,
		Destination:        submit.Destination.Addr,
		Text:               DecodeShortMessage(submit.DataCoding, submit.ShortMessage),
		DataCoding:         int(submit.DataCoding),
		RegisteredDelivery: int(submit.RegisteredDelivery),
	}
	if request.Destination == "" {
		return nil, storage.ErrInvalid
	}
	response, err := h.service.Submit(ctx, request)
	if err != nil {
		return nil, err
	}
	return &smpp.Resp{MessageID: response.MessageID}, nil
}

// HandleDeliverResp implements smpp.Handler.
func (h *SMPPHandler) HandleDeliverResp(ctx context.Context, _ *smpp.Session, resp *smpp.Resp) {
	if resp == nil || resp.MessageID == "" {
		return
	}
	_ = h.service.DeliveryReport(ctx, &proto.SMSDeliveryReport{
		MessageID: resp.MessageID,
		Status:    storage.SMSStatusDelivered,
	})
}

// DecodeShortMessage decodes an SMPP short_message field using its data_coding.
func DecodeShortMessage(dataCoding byte, message []byte) string {
	switch dataCoding {
	case 0x00: // GSM 7-bit default alphabet, packed
		if len(message) == 0 {
			return ""
		}
		septets := len(message) * 8 / 7
		unpacked, err := sms.Unpack7Bit(message, septets)
		if err != nil {
			return strings.TrimSpace(string(message))
		}
		return strings.TrimRight(sms.DecodeGSM7(unpacked), "\x00")
	case 0x08: // UCS-2 / UTF-16BE
		if len(message)%2 != 0 {
			message = message[:len(message)-1]
		}
		units := make([]uint16, 0, len(message)/2)
		for i := 0; i+1 < len(message); i += 2 {
			units = append(units, binary.BigEndian.Uint16(message[i:i+2]))
		}
		return string(utf16.Decode(units))
	default:
		return strings.TrimSpace(string(message))
	}
}

// EncodeShortMessage encodes text for a long message using the given data
// coding. It returns the packed payload and the effective data coding.
func EncodeShortMessage(dataCoding byte, text string) ([]byte, byte) {
	if dataCoding == 0x08 {
		units := utf16.Encode([]rune(text))
		out := make([]byte, 0, len(units)*2)
		for _, unit := range units {
			out = binary.BigEndian.AppendUint16(out, unit)
		}
		return out, 0x08
	}
	return sms.Pack7Bit(sms.EncodeGSM7(text), nil), 0x00
}
