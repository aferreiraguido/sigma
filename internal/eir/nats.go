package eir

import (
	"context"
	"fmt"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/proto"
)

// RegisterNATS wires the EIR check request/reply subject.
func (s *Service) RegisterNATS(b *bus.Bus) error {
	if b == nil {
		return fmt.Errorf("eir: nil bus")
	}
	_, err := b.SubscribeRequest(proto.SubjectEIRCheckIMEI, func(ctx context.Context, env *proto.Envelope) (interface{}, error) {
		var req proto.EquipmentCheckRequest
		if err := env.Decode(&req); err != nil {
			return nil, err
		}
		return s.Check(ctx, req.IMEI)
	})
	return err
}
