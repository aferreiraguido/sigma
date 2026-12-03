package storage

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/org/sigma/internal/proto"
)

func TestSubscribersCRUD(t *testing.T) {
	ctx := context.Background()
	store := NewMemorySubscribers()
	sub := &proto.Subscriber{IMSI: "123456789012345", MSISDN: "+1 555 123 4567", Status: "active"}
	if err := store.Create(ctx, sub); err != nil {
		t.Fatalf("create: %v", err)
	}
	if err := store.Create(ctx, sub); !errors.Is(err, ErrConflict) {
		t.Fatalf("duplicate create = %v, want conflict", err)
	}
	got, err := store.GetByMSISDN(ctx, "15551234567")
	if err != nil {
		t.Fatalf("get by msisdn: %v", err)
	}
	if got.IMSI != sub.IMSI {
		t.Fatalf("imsi = %q", got.IMSI)
	}
	got.ServiceProfile = "premium"
	if err := store.Update(ctx, got); err != nil {
		t.Fatalf("update: %v", err)
	}
	reloaded, _ := store.Get(ctx, sub.IMSI)
	if reloaded.ServiceProfile != "premium" {
		t.Fatalf("profile = %q", reloaded.ServiceProfile)
	}
	if n, _ := store.Count(ctx); n != 1 {
		t.Fatalf("count = %d", n)
	}
	if err := store.Delete(ctx, sub.IMSI); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := store.Get(ctx, sub.IMSI); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get after delete = %v", err)
	}
}

func TestSetLocation(t *testing.T) {
	ctx := context.Background()
	store := NewMemorySubscribers()
	_ = store.Create(ctx, &proto.Subscriber{IMSI: "123456789012345", MSISDN: "15551234567"})
	sub, err := SetLocation(ctx, store, &proto.UpdateLocationRequest{
		IMSI: "123456789012345", VLRGT: "15550001", MSCGT: "15550002", LocationAreaID: "1234", CellID: "5678",
	})
	if err != nil {
		t.Fatalf("set location: %v", err)
	}
	if sub.CurrentVLRGT != "15550001" || sub.LastLocationUpdate == nil {
		t.Fatalf("location not applied: %+v", sub)
	}
}

func TestEquipment(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryEquipment()
	e := &Equipment{IMEI: "351234567890123", Status: "black", Manufacturer: "ACME"}
	if err := store.Create(ctx, e); err != nil {
		t.Fatalf("create: %v", err)
	}
	if e.TAC != "35123456" {
		t.Fatalf("tac = %q", e.TAC)
	}
	got, err := store.Get(ctx, "351234567890123")
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status != StatusBlack {
		t.Fatalf("status = %q", got.Status)
	}
	result := CheckEquipment(ctx, store, "351234567890123")
	if result.StatusValue != 2 {
		t.Fatalf("status value = %d", result.StatusValue)
	}
	unknown := CheckEquipment(ctx, store, "999999999999999")
	if unknown.Status != StatusWhite {
		t.Fatalf("unknown status = %q", unknown.Status)
	}
	inserted, updated, err := store.BulkUpsert(ctx, []*Equipment{
		{IMEI: "351234567890123", Status: "white"},
		{IMEI: "351234567890124", Status: "grey"},
	})
	if err != nil {
		t.Fatalf("bulk: %v", err)
	}
	if inserted != 1 || updated != 1 {
		t.Fatalf("bulk inserted=%d updated=%d", inserted, updated)
	}
	if err := store.Delete(ctx, "351234567890124"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestMessages(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryMessages(2)
	_ = store.Save(ctx, &SMSRecord{MessageID: "a", Status: SMSStatusAccepted})
	_ = store.Save(ctx, &SMSRecord{MessageID: "b", Status: SMSStatusSubmitted})
	_ = store.Save(ctx, &SMSRecord{MessageID: "c", Status: SMSStatusDelivered})
	if _, err := store.Get(ctx, "a"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected eviction of a, got %v", err)
	}
	record, err := store.Get(ctx, "b")
	if err != nil {
		t.Fatalf("get b: %v", err)
	}
	record.Status = SMSStatusDelivered
	record.DeliveredAt = ptrTime(time.Now())
	if err := store.Update(ctx, record); err != nil {
		t.Fatalf("update: %v", err)
	}
	list, _ := store.List(ctx, 10)
	if len(list) != 2 || list[0].MessageID != "c" {
		t.Fatalf("list = %+v", list)
	}
}

func TestTTLStore(t *testing.T) {
	store := NewTTLStore(0)
	store.Set("k", "v", 10*time.Millisecond)
	if v, ok := store.Get("k"); !ok || v.(string) != "v" {
		t.Fatalf("get = %v %v", v, ok)
	}
	time.Sleep(20 * time.Millisecond)
	if _, ok := store.Get("k"); ok {
		t.Fatal("expected expiry")
	}
}

func TestCDRStore(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryCDRs(10)
	_ = store.Store(ctx, &proto.CDR{ID: "1", Type: "sms", IMSI: "123", Timestamp: time.Now()})
	_ = store.Store(ctx, &proto.CDR{ID: "2", Type: "ussd", IMSI: "456", Timestamp: time.Now()})
	list, err := store.Query(ctx, CDRFilter{Type: "sms"})
	if err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(list) != 1 || list[0].ID != "1" {
		t.Fatalf("query = %+v", list)
	}
	stats, _ := store.Stats(ctx)
	if stats.Total != 2 || stats.ByType["sms"] != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
