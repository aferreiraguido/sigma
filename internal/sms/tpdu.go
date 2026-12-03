package sms

import (
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
)

// Data coding scheme values used by SIGMA.
const (
	DCSGSM7Bit byte = 0x00
	DCS8Bit    byte = 0x04
	DCSUCS2    byte = 0x08
	DCSSpanish byte = 0x0F
)

// Type-of-number / numbering-plan values.
const (
	TONUnknown       byte = 0x00
	TONInternational byte = 0x01
	TONNational      byte = 0x02
	TONAlphanumeric  byte = 0x05
	NPIIsidn         byte = 0x01
)

// Address is a TP address (TP-OA / TP-DA).
type Address struct {
	TON    byte
	NPI    byte
	Digits string
}

// Encode returns the TP address field, including its length octet.
func (a Address) Encode() ([]byte, error) {
	digits := strings.TrimPrefix(strings.TrimPrefix(a.Digits, "+"), "00")
	ton := a.TON
	npi := a.NPI
	if npi == 0 {
		npi = NPIIsidn
	}
	if ton == 0 {
		if digits != "" && !allDigits(digits) {
			ton = TONAlphanumeric
		} else if strings.HasPrefix(a.Digits, "+") {
			ton = TONInternational
		} else {
			ton = TONNational
		}
	}
	if ton == TONAlphanumeric {
		if digits == "" {
			return nil, errors.New("sms: empty alphanumeric address")
		}
		septets := EncodeGSM7(a.Digits)
		packed := Pack7Bit(septets, nil)
		out := make([]byte, 0, len(packed)+2)
		out = append(out, byte(len(packed)))
		out = append(out, ton<<4|npi&0x0F)
		out = append(out, packed...)
		return out, nil
	}
	if digits == "" {
		return []byte{0x00, ton<<4 | npi&0x0F}, nil
	}
	if !allDigits(digits) {
		return nil, fmt.Errorf("sms: invalid address digits %q", a.Digits)
	}
	semi := len(digits)
	octets := (semi + 1) / 2
	out := make([]byte, 0, octets+2)
	out = append(out, byte(semi))
	out = append(out, ton<<4|npi&0x0F)
	for i := 0; i < octets; i++ {
		high := digits[i*2] - '0'
		var low byte = 0x0F
		if i*2+1 < len(digits) {
			low = digits[i*2+1] - '0'
		}
		out = append(out, low<<4|high)
	}
	return out, nil
}

// DecodeAddress parses a TP address and returns the number of bytes consumed.
func DecodeAddress(data []byte) (Address, int, error) {
	if len(data) < 2 {
		return Address{}, 0, errors.New("sms: truncated address")
	}
	length := int(data[0])
	ton := data[1] >> 4
	npi := data[1] & 0x0F
	octets := (length + 1) / 2
	if ton == TONAlphanumeric {
		// For alphanumeric addresses the length field counts the packed
		// address octets rather than semi-octets.
		octets = length
	}
	if len(data) < 2+octets {
		return Address{}, 0, errors.New("sms: truncated address digits")
	}
	addr := Address{TON: ton, NPI: npi}
	body := data[2 : 2+octets]
	if ton == TONAlphanumeric {
		septetCount := octets * 8 / 7
		septets, err := Unpack7Bit(body, septetCount)
		if err != nil {
			return Address{}, 0, err
		}
		addr.Digits = DecodeGSM7(septets)
		return addr, 2 + octets, nil
	}
	var b strings.Builder
	for i := 0; i < octets; i++ {
		high := body[i] & 0x0F
		low := body[i] >> 4
		if high != 0x0F {
			b.WriteByte('0' + high)
		}
		if low != 0x0F {
			b.WriteByte('0' + low)
		}
	}
	addr.Digits = b.String()
	return addr, 2 + octets, nil
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// encodeSCTS encodes a timestamp as a TP-SCTS semi-octet field.
func encodeSCTS(t time.Time) []byte {
	if t.IsZero() {
		t = time.Now()
	}
	_, offset := t.Zone()
	quarters := offset / (15 * 60)
	negative := quarters < 0
	if negative {
		quarters = -quarters
	}
	out := []byte{
		swappedBCD(t.Year() % 100),
		swappedBCD(int(t.Month())),
		swappedBCD(t.Day()),
		swappedBCD(t.Hour()),
		swappedBCD(t.Minute()),
		swappedBCD(t.Second()),
		byte((quarters/10)%10) | byte(quarters%10)<<4,
	}
	if negative {
		out[6] |= 0x08
	}
	return out
}

// decodeSCTS decodes a TP-SCTS field.
func decodeSCTS(data []byte) (time.Time, error) {
	if len(data) < 7 {
		return time.Time{}, errors.New("sms: truncated SCTS")
	}
	year := int(unswapBCD(data[0]))
	month := int(unswapBCD(data[1]))
	day := int(unswapBCD(data[2]))
	hour := int(unswapBCD(data[3]))
	minute := int(unswapBCD(data[4]))
	second := int(unswapBCD(data[5]))
	quarters := int(data[6]&0x07)*10 + int(data[6]>>4)
	if data[6]&0x08 != 0 {
		quarters = -quarters
	}
	loc := time.FixedZone("", quarters*15*60)
	if year < 70 {
		year += 2000
	} else {
		year += 1900
	}
	return time.Date(year, time.Month(month), day, hour, minute, second, 0, loc), nil
}

func swappedBCD(v int) byte {
	return byte(v%10)<<4 | byte((v/10)%10)
}

func unswapBCD(b byte) byte {
	return (b&0x0F)*10 + (b >> 4)
}

// Deliver is a SMS-DELIVER TPDU.
type Deliver struct {
	OA         Address
	PID        byte
	DCS        byte
	SCTS       time.Time
	UD         []byte
	UDH        []byte
	UDL        byte
	FirstOctet byte
}

// NewDeliver builds a SMS-DELIVER carrying text.
func NewDeliver(oa Address, text string, dcs byte, udh []byte, scts time.Time) (*Deliver, error) {
	d := &Deliver{OA: oa, DCS: dcs, SCTS: scts, UDH: udh}
	payload, length, err := encodeUserData(text, dcs, udh)
	if err != nil {
		return nil, err
	}
	d.UD = payload
	d.UDL = length
	d.FirstOctet = 0x00 // MTI = DELIVER
	if len(udh) > 0 {
		d.FirstOctet |= 0x40 // TP-UDHI
	}
	return d, nil
}

// MarshalBinary serialises the TPDU.
func (d *Deliver) MarshalBinary() ([]byte, error) {
	oa, err := d.OA.Encode()
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(oa)+len(d.UD)+12)
	first := d.FirstOctet
	if first == 0 {
		first = 0x00
	}
	if len(d.UDH) > 0 {
		first |= 0x40
	}
	out = append(out, first)
	out = append(out, oa...)
	out = append(out, d.PID)
	out = append(out, d.DCS)
	out = append(out, encodeSCTS(d.SCTS)...)
	out = append(out, d.UDL)
	out = append(out, d.UD...)
	return out, nil
}

// ParseDeliver parses a SMS-DELIVER TPDU.
func ParseDeliver(data []byte) (*Deliver, error) {
	if len(data) < 3 {
		return nil, errors.New("sms: truncated deliver TPDU")
	}
	if data[0]&0x03 != 0x00 {
		return nil, fmt.Errorf("sms: not a SMS-DELIVER (first octet 0x%02x)", data[0])
	}
	oa, n, err := DecodeAddress(data[1:])
	if err != nil {
		return nil, err
	}
	pos := 1 + n
	if len(data) < pos+2+7+1 {
		return nil, errors.New("sms: truncated deliver header")
	}
	pid := data[pos]
	dcs := data[pos+1]
	scts, err := decodeSCTS(data[pos+2 : pos+9])
	if err != nil {
		return nil, err
	}
	pos += 9
	udl := int(data[pos])
	pos++
	if pos > len(data) {
		return nil, errors.New("sms: truncated user data")
	}
	d := &Deliver{
		OA:         oa,
		PID:        pid,
		DCS:        dcs,
		SCTS:       scts,
		UDL:        byte(udl),
		FirstOctet: data[0],
		UD:         append([]byte(nil), data[pos:]...),
	}
	if data[0]&0x40 != 0 && len(d.UD) > 0 {
		udhl := int(d.UD[0])
		if udhl+1 <= len(d.UD) {
			d.UDH = append([]byte(nil), d.UD[1:udhl+1]...)
		}
	}
	return d, nil
}

// Text decodes the user data of a SMS-DELIVER.
func (d *Deliver) Text() (string, error) {
	return decodeUserData(d.UD, d.DCS, d.UDL, len(d.UDH))
}

// Submit is a SMS-SUBMIT TPDU.
type Submit struct {
	MR         byte
	DA         Address
	PID        byte
	DCS        byte
	Validity   time.Duration
	UD         []byte
	UDH        []byte
	UDL        byte
	FirstOctet byte
}

// NewSubmit builds a SMS-SUBMIT carrying text.
func NewSubmit(da Address, text string, dcs byte, udh []byte, validity time.Duration) (*Submit, error) {
	s := &Submit{DA: da, DCS: dcs, Validity: validity, UDH: udh}
	payload, length, err := encodeUserData(text, dcs, udh)
	if err != nil {
		return nil, err
	}
	s.UD = payload
	s.UDL = length
	s.FirstOctet = 0x01 // MTI = SUBMIT
	if len(udh) > 0 {
		s.FirstOctet |= 0x40
	}
	return s, nil
}

// MarshalBinary serialises the TPDU.
func (s *Submit) MarshalBinary() ([]byte, error) {
	da, err := s.DA.Encode()
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, len(da)+len(s.UD)+12)
	first := s.FirstOctet
	if first == 0 {
		first = 0x01
	}
	if len(s.UDH) > 0 {
		first |= 0x40
	}
	out = append(out, first)
	out = append(out, s.MR)
	out = append(out, da...)
	out = append(out, s.PID)
	out = append(out, s.DCS)
	// TP-VP relative one-octet format (value in minutes rounded up).
	if s.Validity > 0 {
		minutes := int(s.Validity.Minutes())
		if minutes > 255 {
			minutes = 255
		}
		out = append(out, byte(minutes))
	}
	out = append(out, s.UDL)
	out = append(out, s.UD...)
	return out, nil
}

// ParseSubmit parses a SMS-SUBMIT TPDU.
func ParseSubmit(data []byte) (*Submit, error) {
	if len(data) < 3 {
		return nil, errors.New("sms: truncated submit TPDU")
	}
	if data[0]&0x03 != 0x01 {
		return nil, fmt.Errorf("sms: not a SMS-SUBMIT (first octet 0x%02x)", data[0])
	}
	s := &Submit{FirstOctet: data[0], MR: data[1]}
	da, n, err := DecodeAddress(data[2:])
	if err != nil {
		return nil, err
	}
	s.DA = da
	pos := 2 + n
	if len(data) < pos+2 {
		return nil, errors.New("sms: truncated submit header")
	}
	s.PID = data[pos]
	s.DCS = data[pos+1]
	pos += 2
	vpf := (data[0] >> 3) & 0x03
	switch vpf {
	case 2:
		s.Validity = 24 * time.Hour
	case 1:
		if pos < len(data) {
			s.Validity = time.Duration(data[pos]) * time.Minute
			pos++
		}
	case 0:
		// No validity period present.
	}
	if pos >= len(data) {
		return nil, errors.New("sms: missing user data length")
	}
	udl := int(data[pos])
	pos++
	s.UDL = byte(udl)
	if pos > len(data) {
		return nil, errors.New("sms: truncated user data")
	}
	s.UD = append([]byte(nil), data[pos:]...)
	if data[0]&0x40 != 0 && len(s.UD) > 0 {
		udhl := int(s.UD[0])
		if udhl+1 <= len(s.UD) {
			s.UDH = append([]byte(nil), s.UD[1:udhl+1]...)
		}
	}
	return s, nil
}

// Text decodes the user data of a SMS-SUBMIT.
func (s *Submit) Text() (string, error) {
	return decodeUserData(s.UD, s.DCS, s.UDL, len(s.UDH))
}

func encodeUserData(text string, dcs byte, udh []byte) ([]byte, byte, error) {
	switch dcs {
	case DCSGSM7Bit, DCSSpanish:
		septets := EncodeGSM7(text)
		packed := Pack7Bit(septets, udh)
		length := len(septets)
		if len(udh) > 0 {
			header := append([]byte{byte(len(udh))}, udh...)
			length += (len(header)*8 + 6) / 7
		}
		if length > 255 {
			return nil, 0, fmt.Errorf("sms: 7-bit payload too long (%d septets)", length)
		}
		return packed, byte(length), nil
	case DCSUCS2:
		units := utf16.Encode([]rune(text))
		payload := make([]byte, 0, len(units)*2+len(udh)+1)
		if len(udh) > 0 {
			payload = append(payload, byte(len(udh)))
			payload = append(payload, udh...)
		}
		for _, unit := range units {
			payload = binary.BigEndian.AppendUint16(payload, unit)
		}
		if len(payload) > 255 {
			return nil, 0, fmt.Errorf("sms: UCS2 payload too long (%d octets)", len(payload))
		}
		return payload, byte(len(payload)), nil
	default:
		payload := make([]byte, 0, len(text)+len(udh)+1)
		if len(udh) > 0 {
			payload = append(payload, byte(len(udh)))
			payload = append(payload, udh...)
		}
		payload = append(payload, []byte(text)...)
		if len(payload) > 255 {
			return nil, 0, fmt.Errorf("sms: 8-bit payload too long (%d octets)", len(payload))
		}
		return payload, byte(len(payload)), nil
	}
}

func decodeUserData(data []byte, dcs byte, udl byte, udhLen int) (string, error) {
	switch dcs {
	case DCSGSM7Bit, DCSSpanish:
		septetCount := int(udl)
		offset := 0
		if udhLen > 0 {
			offset = udhLen + 1
			if len(data) < offset {
				return "", errors.New("sms: truncated UDH")
			}
			headerSeptets := (offset*8 + 6) / 7
			septetCount -= headerSeptets
		}
		if septetCount < 0 {
			return "", errors.New("sms: negative septet count")
		}
		septets, err := Unpack7BitWithUDH(data, udhLen, septetCount)
		if err != nil {
			return "", err
		}
		return DecodeGSM7(septets), nil
	case DCSUCS2:
		body := data
		if udhLen > 0 {
			offset := udhLen + 1
			if len(body) < offset {
				return "", errors.New("sms: truncated UDH")
			}
			body = body[offset:]
		}
		if len(body) < 2 || int(udl) > len(data) {
			return "", errors.New("sms: truncated UCS2 payload")
		}
		limit := int(udl) - len(data) + len(body)
		if limit > 0 && limit < len(body) {
			body = body[:limit]
		}
		units := make([]uint16, 0, len(body)/2)
		for i := 0; i+1 < len(body); i += 2 {
			units = append(units, binary.BigEndian.Uint16(body[i:i+2]))
		}
		return string(utf16.Decode(units)), nil
	default:
		body := data
		if udhLen > 0 {
			offset := udhLen + 1
			if len(body) < offset {
				return "", errors.New("sms: truncated UDH")
			}
			body = body[offset:]
		}
		if int(udl) > len(data) {
			return "", errors.New("sms: truncated 8-bit payload")
		}
		return string(body), nil
	}
}

// ConcatenationUDH builds a 16-bit concatenation user data header.
func ConcatenationUDH(ref uint16, total, seq byte) []byte {
	return []byte{0x00, 0x04, byte(ref >> 8), byte(ref), total, seq}
}
