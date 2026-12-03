package mmsc

import (
	"context"
	"fmt"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/proto"
)

// RegisterNATS wires the MMSC request/reply subjects.
func (s *Service) RegisterNATS(b *bus.Bus) error {
	if b == nil {
		return fmt.Errorf("mmsc: nil bus")
	}
	handlers := []struct {
		subject string
		handle  func(context.Context, *proto.Envelope) (interface{}, error)
	}{
		{proto.SubjectMMSCSubmit, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.MMSSubmit
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.Submit(ctx, &req)
		}},
		{proto.SubjectMMSCDeliver, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.MMSSubmit
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.Submit(ctx, &req)
		}},
		{proto.SubjectMMSCFallback, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.MMSSubmit
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.Submit(ctx, &req)
		}},
	}
	for _, handler := range handlers {
		if _, err := b.SubscribeRequest(handler.subject, handler.handle); err != nil {
			return err
		}
	}
	return nil
}
