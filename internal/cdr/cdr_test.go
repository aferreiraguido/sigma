package cdr

import (
	"context"
	"testing"

	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/internal/storage"
)

func TestRecorderStoreAndPublish(t *testing.T) {
	ctx := context.Background()
	store := storage.NewMemoryCDRs(10)
	pub := &MemoryPublisher{}
	rec := NewRecorder(store, pub)
	rec.AddEnricher(func(c *proto.CDR) {
		c.Network = "lab"
	})

	record := SMS("mt_forward_sm", "MT", "15551234567", "123456789012345", "delivered")
	if err := rec.Record(ctx, record); err != nil {
		t.Fatalf("record: %v", err)
	}
	if record.ID == "" {
		t.Fatal("expected generated id")
	}
	if record.Network != "lab" {
		t.Fatalf("enricher not applied: %q", record.Network)
	}
	stored, err := store.Query(ctx, storage.CDRFilter{Type: TypeSMS})
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored = %d, err = %v", len(stored), err)
	}
	if len(pub.Records()) != 1 {
		t.Fatalf("published = %d", len(pub.Records()))
	}
}

func TestProcessor(t *testing.T) {
	ctx := context.Background()
	store := storage.NewMemoryCDRs(10)
	proc := NewProcessor(store, nil)
	proc.enrichers = append(proc.enrichers, func(c *proto.CDR) { c.Operation = "enriched" })
	if err := proc.Handle(ctx, &proto.CDR{ID: "1", Type: TypeUSSD}); err != nil {
		t.Fatalf("handle: %v", err)
	}
	stored, _ := store.Query(ctx, storage.CDRFilter{})
	if len(stored) != 1 || stored[0].Operation != "enriched" {
		t.Fatalf("stored = %+v", stored)
	}
}

func TestDecodeCDR(t *testing.T) {
	cdr, err := DecodeCDR([]byte(`{"id":"1","type":"sms","timestamp":"2026-11-30T10:00:00Z"}`))
	if err != nil {
		t.Fatalf("decode: %v", err)
	}
	if cdr.Type != TypeSMS {
		t.Fatalf("type = %q", cdr.Type)
	}
}
