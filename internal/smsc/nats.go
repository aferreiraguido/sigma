package smsc

import (
	"context"
	"fmt"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/proto"
)

// RegisterNATS wires the SMSC request/reply subjects.
func (s *Service) RegisterNATS(b *bus.Bus) error {
	if b == nil {
		return fmt.Errorf("smsc: nil bus")
	}
	s.bus = b
	handlers := []struct {
		subject string
		handle  func(context.Context, *proto.Envelope) (interface{}, error)
	}{
		{proto.SubjectSMSCSubmit, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.SMSSubmit
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.Submit(ctx, &req)
		}},
		{proto.SubjectSMSCDeliver, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.SMSSubmit
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.HandleMO(ctx, &req)
		}},
		{proto.SubjectSMSCReport, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var report proto.SMSDeliveryReport
			if err := env.Decode(&report); err != nil {
				return nil, err
			}
			if err := s.DeliveryReport(ctx, &report); err != nil {
				return map[string]string{"error": err.Error()}, nil
			}
			return map[string]string{"message_id": report.MessageID, "status": report.Status}, nil
		}},
	}
	for _, handler := range handlers {
		if _, err := b.SubscribeRequest(handler.subject, handler.handle); err != nil {
			return err
		}
	}
	return nil
}
