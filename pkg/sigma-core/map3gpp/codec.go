package map3gpp

import (
	"errors"
	"fmt"

	"github.com/org/sigma/pkg/sigma-core/asn1"
)

// MAP Codec for encoding/decoding MAP operations

// Operation represents a MAP operation
type Operation struct {
	OpCode   int
	InvokeID int
	Argument interface{}
	Result   interface{}
	Error    *MAPError
}

// MAPError represents a MAP error
type MAPError struct {
	Code  int
	Param *asn1.Element
}

// Codec handles MAP encoding/decoding
type Codec struct {
	// Request decoders (for incoming requests)
	requestDecoders map[int]func(*asn1.Element) (interface{}, error)
	// Response decoders (for incoming responses)
	responseDecoders map[int]func(*asn1.Element) (interface{}, error)
	// Encoders (multiple per opCode so request and response shapes coexist)
	encoders map[int][]func(interface{}) (*asn1.Element, error)
}

// NewCodec creates a new MAP codec
func NewCodec() *Codec {
	c := &Codec{
		requestDecoders:  make(map[int]func(*asn1.Element) (interface{}, error)),
		responseDecoders: make(map[int]func(*asn1.Element) (interface{}, error)),
		encoders:         make(map[int][]func(interface{}) (*asn1.Element, error)),
	}
	c.registerOperations()
	return c
}

// registerOperations registers all MAP operation decoders/encoders
func (c *Codec) registerOperations() {
	// USSD
	c.registerRequest(OpCodeProcessUnstructuredSSRequest, decodeUSSDArg)
	c.registerResponse(OpCodeProcessUnstructuredSSResponse, decodeUSSDRes)
	c.registerRequest(OpCodeUnstructuredSSRequest, decodeUSSDArg)
	c.registerResponse(OpCodeUnstructuredSSNotify, decodeUSSDRes)

	// SMS
	c.registerRequest(OpCodeSendRoutingInfoForSM, decodeSRIForSMArg)
	c.registerResponse(OpCodeSendRoutingInfoForSM, decodeSRIForSMRes)
	c.registerRequest(OpCodeMTForwardSM, decodeMTForwardSMArg)
	c.registerResponse(OpCodeMTForwardSM, decodeMTForwardSMRes)
	c.registerRequest(OpCodeMOForwardSM, decodeMOForwardSMArg)
	c.registerResponse(OpCodeMOForwardSM, decodeMOForwardSMRes)
	c.registerRequest(OpCodeReportSMDeliveryStatus, decodeReportSMDeliveryStatusArg)
	c.registerResponse(OpCodeReportSMDeliveryStatus, decodeReportSMDeliveryStatusRes)

	// HLR
	c.registerRequest(OpCodeInsertSubscriberData, decodeInsertSubscriberDataArg)
	c.registerRequest(OpCodeDeleteSubscriberData, decodeDeleteSubscriberDataArg)
	c.registerRequest(OpCodeProvideRoamingNumber, decodeProvideRoamingNumberArg)
	c.registerResponse(OpCodeProvideRoamingNumber, decodeProvideRoamingNumberRes)
	c.registerRequest(OpCodeSendAuthenticationInfo, decodeSendAuthenticationInfoArg)
	c.registerResponse(OpCodeSendAuthenticationInfo, decodeSendAuthenticationInfoRes)
	c.registerRequest(OpCodeUpdateLocation, decodeUpdateLocationArg)
	c.registerResponse(OpCodeUpdateLocation, decodeUpdateLocationRes)
	c.registerRequest(OpCodeCancelLocation, decodeCancelLocationArg)
	c.registerRequest(OpCodePurgeMS, decodePurgeMSArg)
	c.registerRequest(OpCodeAnyTimeInterrogation, decodeAnyTimeInterrogationArg)
	c.registerResponse(OpCodeAnyTimeInterrogation, decodeAnyTimeInterrogationRes)

	// EIR
	c.registerRequest(OpCodeCheckIMEI, decodeCheckIMEIArg)
	c.registerResponse(OpCodeCheckIMEI, decodeCheckIMEIRes)

	// Register encoders (used for both request and response)
	c.registerEncoder(OpCodeProcessUnstructuredSSRequest, encodeUSSDArg)
	c.registerEncoder(OpCodeProcessUnstructuredSSResponse, encodeUSSDRes)
	c.registerEncoder(OpCodeUnstructuredSSRequest, encodeUSSDArg)
	c.registerEncoder(OpCodeUnstructuredSSNotify, encodeUSSDRes)

	c.registerEncoder(OpCodeSendRoutingInfoForSM, encodeSRIForSMArg)
	c.registerEncoder(OpCodeSendRoutingInfoForSM, encodeSRIForSMRes)
	c.registerEncoder(OpCodeMTForwardSM, encodeMTForwardSMArg)
	c.registerEncoder(OpCodeMTForwardSM, encodeMTForwardSMRes)
	c.registerEncoder(OpCodeMOForwardSM, encodeMOForwardSMArg)
	c.registerEncoder(OpCodeMOForwardSM, encodeMOForwardSMRes)
	c.registerEncoder(OpCodeReportSMDeliveryStatus, encodeReportSMDeliveryStatusArg)
	c.registerEncoder(OpCodeReportSMDeliveryStatus, encodeReportSMDeliveryStatusRes)

	c.registerEncoder(OpCodeInsertSubscriberData, encodeInsertSubscriberDataArg)
	c.registerEncoder(OpCodeDeleteSubscriberData, encodeDeleteSubscriberDataArg)
	c.registerEncoder(OpCodeProvideRoamingNumber, encodeProvideRoamingNumberArg)
	c.registerEncoder(OpCodeProvideRoamingNumber, encodeProvideRoamingNumberRes)
	c.registerEncoder(OpCodeSendAuthenticationInfo, encodeSendAuthenticationInfoArg)
	c.registerEncoder(OpCodeSendAuthenticationInfo, encodeSendAuthenticationInfoRes)
	c.registerEncoder(OpCodeUpdateLocation, encodeUpdateLocationArg)
	c.registerEncoder(OpCodeUpdateLocation, encodeUpdateLocationRes)
	c.registerEncoder(OpCodeCancelLocation, encodeCancelLocationArg)
	c.registerEncoder(OpCodePurgeMS, encodePurgeMSArg)
	c.registerEncoder(OpCodeAnyTimeInterrogation, encodeAnyTimeInterrogationArg)
	c.registerEncoder(OpCodeAnyTimeInterrogation, encodeAnyTimeInterrogationRes)
	c.registerEncoder(OpCodeCheckIMEI, encodeCheckIMEIArg)
	c.registerEncoder(OpCodeCheckIMEI, encodeCheckIMEIRes)
}

// registerRequest registers a request decoder for an opCode
func (c *Codec) registerRequest(opCode int, decoder func(*asn1.Element) (interface{}, error)) {
	c.requestDecoders[opCode] = decoder
}

// registerResponse registers a response decoder for an opCode
func (c *Codec) registerResponse(opCode int, decoder func(*asn1.Element) (interface{}, error)) {
	c.responseDecoders[opCode] = decoder
}

// registerEncoder registers an encoder for an opCode. Multiple encoders may be
// registered for the same opCode (request and response); EncodeOperation picks
// the first one that accepts the argument type.
func (c *Codec) registerEncoder(opCode int, encoder func(interface{}) (*asn1.Element, error)) {
	c.encoders[opCode] = append(c.encoders[opCode], encoder)
}

// encodeWith picks the first registered encoder for opCode that accepts arg.
func (c *Codec) encodeWith(opCode int, arg interface{}) (*asn1.Element, error) {
	encoders, ok := c.encoders[opCode]
	if !ok || len(encoders) == 0 {
		return nil, fmt.Errorf("no encoder for opCode %d", opCode)
	}
	var lastErr error
	for _, encoder := range encoders {
		elem, err := encoder(arg)
		if err == nil {
			return elem, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

// EncodeOperation encodes a MAP operation to BER
func (c *Codec) EncodeOperation(op *Operation) ([]byte, error) {
	elem, err := c.encodeWith(op.OpCode, op.Argument)
	if err != nil {
		return nil, err
	}

	// Wrap in MAP operation structure
	// MAP operation = SEQUENCE { invokeID, opCode, argument }
	invokeID := asn1.MakeContextPrimitive(0, asn1.EncodeInteger(int64(op.InvokeID)))
	opCode := asn1.MakeContextPrimitive(1, asn1.EncodeInteger(int64(op.OpCode)))
	argument := asn1.MakeContextTag(2, elem)

	seq := asn1.MakeSequence([]*asn1.Element{invokeID, opCode, argument})
	return asn1.MarshalElement(seq), nil
}

// argumentElement unwraps the EXPLICIT [n] tag around a MAP argument so that
// decoders see the inner SEQUENCE's fields directly.
func argumentElement(e *asn1.Element) *asn1.Element {
	if len(e.Children) == 1 {
		inner := e.Children[0]
		if inner.Tag.Class == asn1.TagClassUniversal && inner.Tag.Number == asn1.TagSequence {
			return inner
		}
	}
	return e
}

// DecodeOperation decodes a MAP operation from BER
func (c *Codec) DecodeOperation(data []byte) (*Operation, error) {
	elements, _, err := asn1.ParseElements(data)
	if err != nil {
		return nil, err
	}

	if len(elements) != 1 || elements[0].Tag.Number != asn1.TagSequence {
		return nil, errors.New("expected SEQUENCE for MAP operation")
	}

	seq := elements[0]
	op := &Operation{}

	// Parse children: invokeID, opCode, argument
	for _, child := range seq.Children {
		switch child.Tag.Number {
		case 0: // invokeID
			val, err := asn1.DecodeInteger(child.Value)
			if err != nil {
				return nil, err
			}
			op.InvokeID = int(val)
		case 1: // opCode
			val, err := asn1.DecodeInteger(child.Value)
			if err != nil {
				return nil, err
			}
			op.OpCode = int(val)
		case 2: // argument/result
			// We need to know if this is a request or response
			// For now, try request decoder first, then response
			decoder, ok := c.requestDecoders[op.OpCode]
			if !ok {
				decoder, ok = c.responseDecoders[op.OpCode]
			}
			if !ok {
				return nil, fmt.Errorf("no decoder for opCode %d", op.OpCode)
			}
			val, err := decoder(argumentElement(child))
			if err != nil {
				return nil, err
			}
			op.Argument = val
		}
	}

	return op, nil
}

// DecodeRequest decodes a MAP request
func (c *Codec) DecodeRequest(data []byte) (*Operation, error) {
	elements, _, err := asn1.ParseElements(data)
	if err != nil {
		return nil, err
	}

	if len(elements) != 1 || elements[0].Tag.Number != asn1.TagSequence {
		return nil, errors.New("expected SEQUENCE for MAP operation")
	}

	seq := elements[0]
	op := &Operation{}

	for _, child := range seq.Children {
		switch child.Tag.Number {
		case 0: // invokeID
			val, err := asn1.DecodeInteger(child.Value)
			if err != nil {
				return nil, err
			}
			op.InvokeID = int(val)
		case 1: // opCode
			val, err := asn1.DecodeInteger(child.Value)
			if err != nil {
				return nil, err
			}
			op.OpCode = int(val)
		case 2: // argument
			decoder, ok := c.requestDecoders[op.OpCode]
			if !ok {
				return nil, fmt.Errorf("no request decoder for opCode %d", op.OpCode)
			}
			val, err := decoder(argumentElement(child))
			if err != nil {
				return nil, err
			}
			op.Argument = val
		}
	}

	return op, nil
}

// DecodeResponse decodes a MAP response
func (c *Codec) DecodeResponse(data []byte) (*Operation, error) {
	elements, _, err := asn1.ParseElements(data)
	if err != nil {
		return nil, err
	}

	if len(elements) != 1 || elements[0].Tag.Number != asn1.TagSequence {
		return nil, errors.New("expected SEQUENCE for MAP operation")
	}

	seq := elements[0]
	op := &Operation{}

	for _, child := range seq.Children {
		switch child.Tag.Number {
		case 0: // invokeID
			val, err := asn1.DecodeInteger(child.Value)
			if err != nil {
				return nil, err
			}
			op.InvokeID = int(val)
		case 1: // opCode
			val, err := asn1.DecodeInteger(child.Value)
			if err != nil {
				return nil, err
			}
			op.OpCode = int(val)
		case 2: // result
			decoder, ok := c.responseDecoders[op.OpCode]
			if !ok {
				return nil, fmt.Errorf("no response decoder for opCode %d", op.OpCode)
			}
			val, err := decoder(argumentElement(child))
			if err != nil {
				return nil, err
			}
			op.Result = val
		}
	}

	return op, nil
}

// EncodeArgument encodes a MAP argument
func (c *Codec) EncodeArgument(opCode int, arg interface{}) (*asn1.Element, error) {
	return c.encodeWith(opCode, arg)
}

// DecodeArgument decodes a MAP argument
func (c *Codec) DecodeArgument(opCode int, elem *asn1.Element) (interface{}, error) {
	decoder, ok := c.requestDecoders[opCode]
	if !ok {
		return nil, fmt.Errorf("no decoder for opCode %d", opCode)
	}
	return decoder(elem)
}

// DecodeResult decodes a MAP result
func (c *Codec) DecodeResult(opCode int, elem *asn1.Element) (interface{}, error) {
	decoder, ok := c.responseDecoders[opCode]
	if !ok {
		return nil, fmt.Errorf("no response decoder for opCode %d", opCode)
	}
	return decoder(elem)
}
