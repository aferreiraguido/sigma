// Package diameterapp runs a Diameter listener and dispatches requests to the
// Cx, Sh, Swm, Gx and Gy application handlers.
package diameterapp

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/rs/zerolog/log"
)

// Application is implemented by the Diameter application handlers.
type Application interface {
	HandleRequest(ctx context.Context, msg *base.Message) (*base.Message, error)
	HandleAnswer(ctx context.Context, msg *base.Message) error
}

// Factory builds an application handler bound to a peer. Each peer receives
// its own handler instances so that session state is not shared accidentally.
type Factory struct {
	AppID uint32
	New   func(peer *base.Peer) Application
}

// Firewall inspects Diameter requests before they reach an application.
// Returning an error drops the request.
type Firewall interface {
	EvaluateDiameter(ctx context.Context, msg *base.Message) error
}

// Server is a Diameter server that routes requests by application id.
type Server struct {
	cfg       *base.Config
	factories map[uint32]Factory
	firewall  Firewall

	mu       sync.Mutex
	listener *base.Listener
	peers    []*base.Peer
}

// New creates a Diameter application server.
func New(cfg *base.Config, factories ...Factory) (*Server, error) {
	if cfg == nil {
		return nil, errors.New("diameterapp: nil config")
	}
	server := &Server{cfg: cfg, factories: make(map[uint32]Factory)}
	for _, factory := range factories {
		server.Add(factory)
	}
	// The peer sends its CER as soon as it starts, so the advertised
	// application list has to be present in the config before Serve.
	cfg.SupportedApps = server.supportedApps()
	return server, nil
}

// Add registers an additional application factory.
func (s *Server) Add(factory Factory) {
	if factory.New == nil {
		return
	}
	s.factories[factory.AppID] = factory
	for _, appID := range s.cfg.SupportedApps {
		if appID == factory.AppID {
			return
		}
	}
	s.cfg.SupportedApps = append(s.cfg.SupportedApps, factory.AppID)
}

func (s *Server) supportedApps() []uint32 {
	apps := make([]uint32, 0, len(s.factories))
	for appID := range s.factories {
		apps = append(apps, appID)
	}
	return apps
}

// SetFirewall installs an inspection hook applied to every request.
func (s *Server) SetFirewall(firewall Firewall) {
	s.mu.Lock()
	s.firewall = firewall
	s.mu.Unlock()
}

func (s *Server) currentFirewall() Firewall {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.firewall
}

// Serve listens until the context is cancelled.
func (s *Server) Serve(ctx context.Context) error {
	ln, err := base.Listen(s.cfg)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.listener = ln
	s.mu.Unlock()

	go func() {
		<-ctx.Done()
		_ = ln.Close()
		s.closePeers()
	}()

	log.Info().Str("addr", ln.Addr().String()).Msg("Diameter application listener started")
	for {
		peer, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				return nil
			}
			return fmt.Errorf("diameterapp: accept: %w", err)
		}
		s.install(ctx, peer)
		s.mu.Lock()
		s.peers = append(s.peers, peer)
		s.mu.Unlock()
		go s.handlePeer(ctx, peer)
	}
}

func (s *Server) install(ctx context.Context, peer *base.Peer) {
	apps := make(map[uint32]Application, len(s.factories))
	for appID, factory := range s.factories {
		apps[appID] = factory.New(peer)
	}
	peer.SetRequestHandler(func(msg *base.Message) bool {
		app, ok := apps[msg.ApplicationID]
		if !ok {
			return false
		}
		go s.dispatch(ctx, app, peer, msg)
		return true
	})
}

func (s *Server) dispatch(ctx context.Context, app Application, peer *base.Peer, msg *base.Message) {
	defer func() {
		if recovered := recover(); recovered != nil {
			log.Debug().Str("peer", peer.RemoteHost()).Msg("Diameter peer closed during dispatch")
		}
	}()
	if firewall := s.currentFirewall(); firewall != nil {
		if err := firewall.EvaluateDiameter(ctx, msg); err != nil {
			log.Warn().Err(err).
				Str("peer", peer.RemoteHost()).
				Uint32("app_id", msg.ApplicationID).
				Uint32("command", msg.CommandCode).
				Msg("Diameter request dropped by firewall")
			return
		}
	}
	answer, err := app.HandleRequest(ctx, msg)
	if err != nil {
		log.Error().Err(err).
			Uint32("app_id", msg.ApplicationID).
			Uint32("command", msg.CommandCode).
			Msg("Diameter application request failed")
		return
	}
	if answer == nil {
		return
	}
	answer.ApplicationID = msg.ApplicationID
	answer.HopByHopID = msg.HopByHopID
	answer.EndToEndID = msg.EndToEndID
	answer.CommandCode = msg.CommandCode
	answer.Flags &^= base.CmdFlagRequest
	select {
	case peer.SendCh() <- answer:
	case <-peer.Done():
	case <-time.After(5 * time.Second):
		log.Warn().Str("peer", peer.RemoteHost()).Msg("Diameter answer send timed out")
	}
}

func (s *Server) handlePeer(ctx context.Context, peer *base.Peer) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-peer.Done():
			return
		case event, ok := <-peer.EventCh():
			if !ok {
				return
			}
			if event.Type == base.PeerEventDisconnected {
				return
			}
			if event.Type == base.PeerEventError && event.Error != nil {
				log.Debug().Err(event.Error).Str("peer", peer.RemoteHost()).Msg("Diameter peer error")
			}
		}
	}
}

func (s *Server) closePeers() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, peer := range s.peers {
		peer.Stop()
	}
	s.peers = nil
}
