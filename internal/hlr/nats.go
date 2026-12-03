package hlr

import (
	"context"
	"fmt"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/proto"
)

// RegisterNATS wires the HLR request/reply subjects on the internal bus.
func (s *Service) RegisterNATS(b *bus.Bus) error {
	if b == nil {
		return fmt.Errorf("hlr: nil bus")
	}
	handlers := []struct {
		subject string
		handle  func(context.Context, *proto.Envelope) (interface{}, error)
	}{
		{proto.SubjectHLRSRISM, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.SRISMRequest
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.SRIForSM(ctx, &req)
		}},
		{proto.SubjectHLRSendAuth, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.AuthInfoRequest
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.AuthInfo(ctx, &req)
		}},
		{proto.SubjectHLRUpdateLoc, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req proto.UpdateLocationRequest
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			return s.UpdateLocation(ctx, &req)
		}},
		{proto.SubjectHLRInsertData, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var sub proto.Subscriber
			if err := env.Decode(&sub); err != nil {
				return nil, err
			}
			if err := s.Create(ctx, &sub); err != nil {
				if err := s.Update(ctx, &sub); err != nil {
					return map[string]string{"error": err.Error()}, nil
				}
			}
			return map[string]interface{}{"imsi": sub.IMSI, "status": "provisioned"}, nil
		}},
		{proto.SubjectHLRCancelLoc, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
			var req struct {
				IMSI string `json:"imsi"`
			}
			if err := env.Decode(&req); err != nil {
				return nil, err
			}
			if req.IMSI == "" {
				return map[string]string{"error": "imsi is required"}, nil
			}
			sub, err := s.Get(ctx, req.IMSI)
			if err != nil {
				return map[string]string{"error": err.Error()}, nil
			}
			sub.CurrentVLRGT = ""
			sub.CurrentMSCGT = ""
			sub.LocationAreaID = ""
			sub.CellID = ""
			sub.LastLocationUpdate = nil
			if err := s.Update(ctx, sub); err != nil {
				return map[string]string{"error": err.Error()}, nil
			}
			return map[string]interface{}{"imsi": req.IMSI, "status": "cancelled"}, nil
		}},
	}
	for _, handler := range handlers {
		if _, err := b.SubscribeRequest(handler.subject, handler.handle); err != nil {
			return err
		}
	}
	return nil
}
