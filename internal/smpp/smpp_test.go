package smpp

import (
	"bytes"
	"context"
	"net"
	"testing"
	"time"
)

func TestPDURoundTrip(t *testing.T) {
	cases := []*PDU{
		{ID: CmdBindTransceiver, Sequence: 1, Body: &Bind{SystemID: "sigma", Password: "secret", SystemType: "SMSC", InterfaceVersion: InterfaceVersion34}},
		{ID: CmdSubmitSM, Sequence: 2, Body: &SubmitSM{
			Source:      Address{TON: 1, NPI: 1, Addr: "15551234567"},
			Destination: Address{TON: 1, NPI: 1, Addr: "15557654321"},
			DataCoding:  0, ShortMessage: []byte("hello"),
			TLVs: TLVs{{Tag: TagMessagePayload, Value: []byte{1, 2, 3}}},
		}},
		{ID: CmdDeliverSM, Sequence: 3, Body: &DeliverSM{
			Source:      Address{TON: 1, NPI: 1, Addr: "15551234567"},
			Destination: Address{TON: 1, NPI: 1, Addr: "15557654321"},
			ESMClass:    0x04, ShortMessage: []byte("id:1 stat:DELIVRD"),
		}},
		{ID: CmdSubmitSMResp, Sequence: 4, Body: &Resp{MessageID: "abc"}},
		{ID: CmdEnquireLink, Sequence: 5, Body: &Empty{}},
	}
	for _, pdu := range cases {
		raw, err := Encode(pdu)
		if err != nil {
			t.Fatalf("%s encode: %v", CommandName(pdu.ID), err)
		}
		decoded, err := Decode(raw)
		if err != nil {
			t.Fatalf("%s decode: %v", CommandName(pdu.ID), err)
		}
		if decoded.ID != pdu.ID || decoded.Sequence != pdu.Sequence {
			t.Fatalf("%s header mismatch", CommandName(pdu.ID))
		}
		if pdu.ID == CmdSubmitSM {
			sm := decoded.Body.(*SubmitSM)
			if string(sm.ShortMessage) != "hello" {
				t.Fatalf("short message = %q", sm.ShortMessage)
			}
			if v, ok := sm.TLVs.Get(TagMessagePayload); !ok || !bytes.Equal(v, []byte{1, 2, 3}) {
				t.Fatalf("tlv payload missing")
			}
		}
		if pdu.ID == CmdDeliverSM {
			dm := decoded.Body.(*DeliverSM)
			if dm.ESMClass != 0x04 {
				t.Fatalf("esm class = %d", dm.ESMClass)
			}
		}
	}
}

func TestReadWrite(t *testing.T) {
	var buf bytes.Buffer
	want := &PDU{ID: CmdDeliverSM, Sequence: 9, Body: &DeliverSM{ShortMessage: []byte("receipt")}}
	if err := Write(&buf, want); err != nil {
		t.Fatalf("write: %v", err)
	}
	got, err := Read(&buf)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if got.Sequence != 9 {
		t.Fatalf("sequence = %d", got.Sequence)
	}
}

func TestServerClient(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	submits := make(chan *SubmitSM, 1)
	server := NewServer(&ServerConfig{
		SystemID: "omega", Password: "secret", InterfaceVersion: InterfaceVersion34,
		EnquireLink: 0, ReadTimeout: 10 * time.Second, MaxSessions: 10,
	}, &HandlerFuncs{
		Submit: func(_ context.Context, _ *Session, sm *SubmitSM) (*Resp, error) {
			submits <- sm
			return &Resp{MessageID: "msg-1"}, nil
		},
	})
	go func() { _ = server.Serve(ctx, ln) }()

	client, err := Dial(ctx, ClientConfig{
		Addr: ln.Addr().String(), SystemID: "omega", Password: "secret", InterfaceVersion: InterfaceVersion34,
		RequestTimeout: 5 * time.Second,
	})
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer client.Close()

	resp, err := client.Submit(ctx, &SubmitSM{
		Source: Address{TON: 1, NPI: 1, Addr: "15551234567"}, Destination: Address{TON: 1, NPI: 1, Addr: "15557654321"},
		ShortMessage: []byte("hello"),
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if resp.MessageID != "msg-1" {
		t.Fatalf("message id = %q", resp.MessageID)
	}
	select {
	case sm := <-submits:
		if string(sm.ShortMessage) != "hello" {
			t.Fatalf("submit payload = %q", sm.ShortMessage)
		}
	case <-time.After(time.Second):
		t.Fatal("server did not receive submit")
	}

	delivered := make(chan *DeliverSM, 1)
	client.OnDeliver(func(d *DeliverSM) { delivered <- d })
	if err := server.Deliver(ctx, "omega", &DeliverSM{ShortMessage: []byte("receipt")}); err != nil {
		t.Fatalf("deliver: %v", err)
	}
	select {
	case d := <-delivered:
		if string(d.ShortMessage) != "receipt" {
			t.Fatalf("deliver payload = %q", d.ShortMessage)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("client did not receive deliver_sm")
	}
}

func TestBindRejected(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := NewServer(&ServerConfig{SystemID: "omega", Password: "secret", ReadTimeout: time.Second}, nil)
	go func() { _ = server.Serve(ctx, ln) }()

	_, err = Dial(ctx, ClientConfig{
		Addr: ln.Addr().String(), SystemID: "omega", Password: "wrong", RequestTimeout: time.Second,
	})
	if err == nil {
		t.Fatal("expected bind rejection")
	}
}
