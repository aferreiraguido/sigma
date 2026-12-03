package sms

import (
	"bytes"
	"testing"
	"time"
)

func TestGSM7RoundTrip(t *testing.T) {
	text := "Hello @ world: 123 €"
	septets := EncodeGSM7(text)
	packed := Pack7Bit(septets, nil)
	unpacked, err := Unpack7Bit(packed, len(septets))
	if err != nil {
		t.Fatalf("unpack: %v", err)
	}
	if got := DecodeGSM7(unpacked); got != text {
		t.Fatalf("round trip = %q, want %q", got, text)
	}
}

func TestGSM7WithUDH(t *testing.T) {
	text := "Part two of the message"
	udh := ConcatenationUDH(7, 2, 2)
	septets := EncodeGSM7(text)
	packed := Pack7Bit(septets, udh)
	headerSeptets := (len(udh)+1)*8/7 + 1
	unpacked, err := Unpack7BitWithUDH(packed, len(udh), len(septets))
	if err != nil {
		t.Fatalf("unpack: %v", err)
	}
	if got := DecodeGSM7(unpacked); got != text {
		t.Fatalf("round trip = %q, want %q (header septets %d)", got, text, headerSeptets)
	}
}

func TestAddressRoundTrip(t *testing.T) {
	cases := []Address{
		{TON: TONInternational, NPI: NPIIsidn, Digits: "+15551234567"},
		{TON: TONNational, NPI: NPIIsidn, Digits: "5551234567"},
		{TON: TONAlphanumeric, Digits: "SIGMA"},
	}
	for _, in := range cases {
		encoded, err := in.Encode()
		if err != nil {
			t.Fatalf("encode %+v: %v", in, err)
		}
		out, consumed, err := DecodeAddress(encoded)
		if err != nil {
			t.Fatalf("decode %+v: %v", in, err)
		}
		if consumed != len(encoded) {
			t.Fatalf("consumed %d of %d", consumed, len(encoded))
		}
		want := in.Digits
		if in.TON == TONInternational {
			want = "15551234567"
		}
		if out.Digits != want {
			t.Fatalf("digits = %q, want %q", out.Digits, want)
		}
	}
}

func TestDeliverRoundTrip(t *testing.T) {
	scts := time.Date(2026, 11, 30, 12, 34, 56, 0, time.FixedZone("", 2*3600))
	d, err := NewDeliver(Address{TON: TONInternational, Digits: "+15551234567"}, "Your code is 1234", DCSGSM7Bit, nil, scts)
	if err != nil {
		t.Fatalf("new deliver: %v", err)
	}
	raw, err := d.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	parsed, err := ParseDeliver(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if parsed.OA.Digits != "15551234567" {
		t.Fatalf("oa = %q", parsed.OA.Digits)
	}
	got, err := parsed.Text()
	if err != nil {
		t.Fatalf("text: %v", err)
	}
	if got != "Your code is 1234" {
		t.Fatalf("text = %q", got)
	}
	if !parsed.SCTS.Equal(scts) {
		t.Fatalf("scts = %v, want %v", parsed.SCTS, scts)
	}
}

func TestDeliverUCS2AndConcatenation(t *testing.T) {
	d, err := NewDeliver(Address{TON: TONInternational, Digits: "+15551234567"}, "Hola ñandú", DCSUCS2, nil, time.Now())
	if err != nil {
		t.Fatalf("new deliver: %v", err)
	}
	raw, _ := d.MarshalBinary()
	parsed, err := ParseDeliver(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got, err := parsed.Text()
	if err != nil {
		t.Fatalf("text: %v", err)
	}
	if got != "Hola ñandú" {
		t.Fatalf("text = %q", got)
	}

	udh := ConcatenationUDH(1, 2, 1)
	c, err := NewDeliver(Address{TON: TONInternational, Digits: "+15551234567"}, "first part", DCSGSM7Bit, udh, time.Now())
	if err != nil {
		t.Fatalf("concat deliver: %v", err)
	}
	raw, _ = c.MarshalBinary()
	parsed, err = ParseDeliver(raw)
	if err != nil {
		t.Fatalf("parse concat: %v", err)
	}
	if !bytes.Equal(parsed.UDH, udh) {
		t.Fatalf("udh = %x, want %x", parsed.UDH, udh)
	}
	got, err = parsed.Text()
	if err != nil {
		t.Fatalf("concat text: %v", err)
	}
	if got != "first part" {
		t.Fatalf("text = %q", got)
	}
}

func TestSubmitRoundTrip(t *testing.T) {
	s, err := NewSubmit(Address{TON: TONInternational, Digits: "+15551234567"}, "hello", DCSGSM7Bit, nil, 0)
	if err != nil {
		t.Fatalf("new submit: %v", err)
	}
	raw, err := s.MarshalBinary()
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	parsed, err := ParseSubmit(raw)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	got, err := parsed.Text()
	if err != nil {
		t.Fatalf("text: %v", err)
	}
	if got != "hello" {
		t.Fatalf("text = %q", got)
	}
	if parsed.DA.Digits != "15551234567" {
		t.Fatalf("da = %q", parsed.DA.Digits)
	}
}
