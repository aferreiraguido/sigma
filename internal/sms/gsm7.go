// Package sms implements the parts of GSM 03.40 / 03.38 that SIGMA needs:
// SMS TPDU encoding and decoding plus GSM 7-bit packing.
package sms

import "fmt"

// GSM7Alphabet is the default GSM 03.38 alphabet. Index 0x1B is the escape
// to the extension table; for simplicity we map it to a space and support the
// common extension characters directly through EncodeGSM7.
var GSM7Alphabet = [128]rune{
	'@', '£', '$', '¥', 'è', 'é', 'ù', 'ì', 'ò', 'Ç', '\n', 'Ø', 'ø', '\r', 'Å', 'å',
	'Δ', '_', 'Φ', 'Γ', 'Λ', 'Ω', 'Π', 'Ψ', 'Σ', 'Θ', 'Ξ', '\uFFFD', 'Æ', 'æ', 'ß', 'É',
	' ', '!', '"', '#', '¤', '%', '&', '\'', '(', ')', '*', '+', ',', '-', '.', '/',
	'0', '1', '2', '3', '4', '5', '6', '7', '8', '9', ':', ';', '<', '=', '>', '?',
	'¡', 'A', 'B', 'C', 'D', 'E', 'F', 'G', 'H', 'I', 'J', 'K', 'L', 'M', 'N', 'O',
	'P', 'Q', 'R', 'S', 'T', 'U', 'V', 'W', 'X', 'Y', 'Z', 'Ä', 'Ö', 'Ñ', 'Ü', '§',
	'¿', 'a', 'b', 'c', 'd', 'e', 'f', 'g', 'h', 'i', 'j', 'k', 'l', 'm', 'n', 'o',
	'p', 'q', 'r', 's', 't', 'u', 'v', 'w', 'x', 'y', 'z', 'ä', 'ö', 'ñ', 'ü', 'à',
}

// GSM7Extension maps extension-table runes to their 7-bit code.
var GSM7Extension = map[rune]byte{
	'\f': 0x0A, '^': 0x14, '{': 0x28, '}': 0x29, '\\': 0x2F,
	'[': 0x3C, '~': 0x3D, ']': 0x3E, '|': 0x40, '€': 0x65,
}

// EncodeGSM7 converts a UTF-8 string into GSM 7-bit septets. Characters that
// are not representable are replaced by '?'.
func EncodeGSM7(text string) []byte {
	out := make([]byte, 0, len(text)+4)
	for _, r := range text {
		if code, ok := GSM7Extension[r]; ok {
			out = append(out, 0x1B, code)
			continue
		}
		index := -1
		for i, candidate := range GSM7Alphabet {
			if candidate == r {
				index = i
				break
			}
		}
		if index < 0 {
			index = int('?')
		}
		out = append(out, byte(index))
	}
	return out
}

// DecodeGSM7 converts GSM 7-bit septets back into a UTF-8 string.
func DecodeGSM7(septets []byte) string {
	var out []rune
	for i := 0; i < len(septets); i++ {
		code := septets[i]
		if code == 0x1B && i+1 < len(septets) {
			i++
			if r, ok := extensionRune(septets[i]); ok {
				out = append(out, r)
				continue
			}
			out = append(out, ' ')
			continue
		}
		if int(code) < len(GSM7Alphabet) {
			out = append(out, GSM7Alphabet[code])
		} else {
			out = append(out, '?')
		}
	}
	return string(out)
}

func extensionRune(code byte) (rune, bool) {
	for r, c := range GSM7Extension {
		if c == code {
			return r, true
		}
	}
	return 0, false
}

// Pack7Bit packs septets into octets. When udh is non-nil the header is
// prepended and the septet stream is aligned to the next septet boundary as
// required by GSM 03.40 for concatenated messages.
func Pack7Bit(septets []byte, udh []byte) []byte {
	header := udh
	headerBits := 0
	if len(header) > 0 {
		header = append([]byte{byte(len(udh))}, udh...)
		headerBits = len(header) * 8
	}
	fillBits := 0
	if headerBits > 0 {
		fillBits = (7 - headerBits%7) % 7
	}
	totalBits := headerBits + fillBits + 7*len(septets)
	out := make([]byte, (totalBits+7)/8)
	copy(out, header)
	bitPos := headerBits + fillBits
	for _, septet := range septets {
		byteIndex := bitPos / 8
		shift := bitPos % 8
		out[byteIndex] |= (septet << shift) & 0xFF
		if shift > 1 {
			out[byteIndex+1] |= septet >> (8 - shift)
		}
		bitPos += 7
	}
	return out
}

// Unpack7Bit reverses Pack7Bit. When the payload starts with a user data
// header the caller must pass its length so the alignment filler is skipped.
func Unpack7Bit(data []byte, septetCount int) ([]byte, error) {
	return unpackSeptets(data, 0, septetCount)
}

// Unpack7BitWithUDH unpacks a septet stream that follows a user data header.
func Unpack7BitWithUDH(data []byte, udhLen int, septetCount int) ([]byte, error) {
	if udhLen <= 0 {
		return Unpack7Bit(data, septetCount)
	}
	headerOctets := udhLen + 1
	bitPos := headerOctets * 8
	fill := (7 - bitPos%7) % 7
	return unpackSeptets(data, bitPos+fill, septetCount)
}

func unpackSeptets(data []byte, startBit int, septetCount int) ([]byte, error) {
	if septetCount < 0 || startBit < 0 {
		return nil, fmt.Errorf("sms: invalid unpack parameters")
	}
	out := make([]byte, 0, septetCount)
	bitPos := startBit
	for i := 0; i < septetCount; i++ {
		byteIndex := bitPos / 8
		shift := bitPos % 8
		if byteIndex >= len(data) {
			return nil, fmt.Errorf("sms: truncated packed data")
		}
		value := data[byteIndex] >> shift
		if shift > 1 && byteIndex+1 < len(data) {
			value |= data[byteIndex+1] << (8 - shift)
		}
		out = append(out, value&0x7F)
		bitPos += 7
	}
	return out, nil
}
