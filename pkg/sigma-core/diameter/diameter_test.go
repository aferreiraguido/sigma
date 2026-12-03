package diameter

import (
	"context"
	"testing"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/avp"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
)

type fakeApp struct {
	appID    uint32
	requests int
	answers  int
}

func (f *fakeApp) HandleRequest(_ context.Context, msg *base.Message) (*base.Message, error) {
	f.requests++
	answer := &base.Message{CommandCode: msg.CommandCode, ApplicationID: msg.ApplicationID}
	answer.AVPs = []*avp.AVP{avp.NewUnsigned32AVP(avp.AVPCodeResultCode, base.ResultCodeSuccess, true)}
	return answer, nil
}

func (f *fakeApp) HandleAnswer(_ context.Context, _ *base.Message) error {
	f.answers++
	return nil
}

func (f *fakeApp) GetAppID() uint32               { return f.appID }
func (f *fakeApp) GetSupportedCommands() []uint32 { return []uint32{272} }

func TestDispatcherRouting(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	dispatcher := NewDispatcher(peer)
	app := &fakeApp{appID: base.AppIDGy}
	dispatcher.Register(app)

	answer, err := dispatcher.Dispatch(context.Background(), &base.Message{
		ApplicationID: base.AppIDGy,
		CommandCode:   272,
		Flags:         base.CmdFlagRequest,
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if answer == nil || app.requests != 1 {
		t.Fatalf("request not routed: %+v", app)
	}

	if _, err := dispatcher.Dispatch(context.Background(), &base.Message{
		ApplicationID: base.AppIDGy,
		CommandCode:   272,
		Flags:         0,
	}); err != nil {
		t.Fatalf("dispatch answer: %v", err)
	}
	if app.answers != 1 {
		t.Fatalf("answer not routed: %+v", app)
	}

	stats := dispatcher.Stats()
	if stats.Requests != 1 || stats.Answers != 1 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestDispatcherUnknownApplication(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	dispatcher := NewDispatcher(peer)

	answer, err := dispatcher.Dispatch(context.Background(), &base.Message{
		ApplicationID: 999999,
		CommandCode:   1,
		Flags:         base.CmdFlagRequest,
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if answer == nil {
		t.Fatal("expected an unsupported-application answer")
	}
	found := false
	for _, a := range answer.AVPs {
		if a.Code == avp.AVPCodeResultCode {
			code, _ := a.GetUnsigned32()
			found = code == base.ResultCodeApplicationUnsupported
		}
	}
	if !found {
		t.Fatal("expected APPLICATION_UNSUPPORTED")
	}
	if dispatcher.Stats().Unknown != 1 {
		t.Fatalf("expected one unknown app: %+v", dispatcher.Stats())
	}
}

type rejectingFirewall struct{}

func (rejectingFirewall) EvaluateDiameter(context.Context, *base.Message) error {
	return context.DeadlineExceeded
}

func TestDispatcherFirewall(t *testing.T) {
	peer := base.NewPeer(nil, base.DefaultConfig())
	dispatcher := NewDispatcher(peer)
	dispatcher.Register(&fakeApp{appID: base.AppIDGx})
	dispatcher.SetFirewall(rejectingFirewall{})

	answer, err := dispatcher.Dispatch(context.Background(), &base.Message{
		ApplicationID: base.AppIDGx,
		CommandCode:   272,
		Flags:         base.CmdFlagRequest,
	})
	if err != nil {
		t.Fatalf("dispatch: %v", err)
	}
	if answer == nil || dispatcher.Stats().Rejected != 1 {
		t.Fatalf("expected rejection: %+v", dispatcher.Stats())
	}
}

func TestMemoryStore(t *testing.T) {
	store := NewMemoryStore()
	session := &Session{
		SessionID: "s1",
		AppID:     base.AppIDGy,
		State:     SessionActive,
		PeerHost:  "ocs.example.com",
		ExpiresAt: time.Now().Add(time.Minute),
		Metadata:  map[string]string{"imsi": "001010000000001"},
	}
	if err := store.Put(context.Background(), session); err != nil {
		t.Fatalf("put: %v", err)
	}
	got, ok, err := store.Get(context.Background(), "s1")
	if err != nil || !ok {
		t.Fatalf("get: ok=%v err=%v", ok, err)
	}
	if got.Metadata["imsi"] != "001010000000001" {
		t.Fatalf("metadata mismatch: %+v", got.Metadata)
	}

	list, err := store.ListByPeer(context.Background(), "ocs.example.com")
	if err != nil || len(list) != 1 {
		t.Fatalf("list: len=%d err=%v", len(list), err)
	}

	if err := store.Delete(context.Background(), "s1"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, ok, _ := store.Get(context.Background(), "s1"); ok {
		t.Fatal("expected session to be deleted")
	}
}

func TestTTLForApp(t *testing.T) {
	if TTLForApp(base.AppIDGy) != GySessionTTL {
		t.Fatal("unexpected Gy TTL")
	}
	if TTLForApp(base.AppIDSwm) != SwmSessionTTL {
		t.Fatal("unexpected Swm TTL")
	}
	if TTLForApp(12345) != SessionTTL {
		t.Fatal("unexpected default TTL")
	}
}
