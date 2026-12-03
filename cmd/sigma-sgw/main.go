package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/diameterapp"
	"github.com/org/sigma/internal/firewall"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/org/sigma/pkg/sigma-core/diameter/gx"
	"github.com/org/sigma/pkg/sigma-core/diameter/gy"
	"github.com/org/sigma/pkg/sigma-core/m3ua"
	"github.com/org/sigma/pkg/sigma-core/sccp"
	"github.com/org/sigma/pkg/sigma-core/sctp"
	"github.com/org/sigma/pkg/sigma-core/tcap"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"
)

// Config holds the complete sigma-sgw configuration
type Config struct {
	SCTP struct {
		LocalIP     string   `yaml:"local_ip"`
		LocalPort   int      `yaml:"local_port"`
		RemoteIP    string   `yaml:"remote_ip"`
		RemotePort  int      `yaml:"remote_port"`
		OPC         uint32   `yaml:"opc"`
		DPC         uint32   `yaml:"dpc"`
		MultiHoming []string `yaml:"multi_homing"`
	} `yaml:"sctp"`

	M3UA struct {
		ASPID             string `yaml:"asp_id"`
		RoutingContext    uint32 `yaml:"routing_context"`
		HeartbeatInterval string `yaml:"heartbeat_interval"`
	} `yaml:"m3ua"`

	Diameter struct {
		Enabled    bool         `yaml:"enabled"`
		LocalHost  string       `yaml:"local_host"`
		LocalRealm string       `yaml:"local_realm"`
		ListenAddr string       `yaml:"listen_addr"`
		TLSEnabled bool         `yaml:"tls_enabled"`
		TLSCert    string       `yaml:"tls_cert"`
		TLSKey     string       `yaml:"tls_key"`
		Peers      []PeerConfig `yaml:"peers"`
	} `yaml:"diameter"`

	Firewall struct {
		RulesFile     string `yaml:"rules_file"`
		DefaultAction string `yaml:"default_action"`
		RateLimit     struct {
			Enabled      bool `yaml:"enabled"`
			MaxPerSecond int  `yaml:"max_per_second"`
		} `yaml:"rate_limit"`
	} `yaml:"firewall"`

	NATS struct {
		URLs          []string `yaml:"urls"`
		ClusterID     string   `yaml:"cluster_id"`
		SubjectPrefix string   `yaml:"subject_prefix"`
	} `yaml:"nats"`

	Metrics struct {
		Enabled bool `yaml:"enabled"`
		Port    int  `yaml:"port"`
	} `yaml:"metrics"`
}

// PeerConfig represents a Diameter peer configuration
type PeerConfig struct {
	Host  string   `yaml:"host"`
	Realm string   `yaml:"realm"`
	Port  int      `yaml:"port"`
	Apps  []string `yaml:"apps"`
}

// SGW represents the Signaling Gateway
type SGW struct {
	config *Config
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// SS7 Stack
	sctpAssoc *sctp.Association
	m3ua      *m3ua.M3UA
	sccp      *sccp.SCCP
	tcap      *tcap.TCAP

	// Diameter Stack
	diameter *diameterapp.Server
	firewall *firewall.Engine

	// Core integration
	bus     *bus.Bus
	metrics *observability.Registry

	// Channels
	stopCh chan struct{}
	errCh  chan error
}

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	setupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA Signaling Interworking Gateway")

	config, err := loadConfig(*configFile)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	sgw, err := NewSGW(config)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create SGW")
	}

	if err := sgw.Start(); err != nil {
		log.Fatal().Err(err).Msg("Failed to start SGW")
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	select {
	case <-sigCh:
		log.Info().Msg("Shutdown signal received, stopping...")
	case err := <-sgw.errCh:
		if err != nil {
			log.Error().Err(err).Msg("SGW component stopped with an error")
		}
	}

	sgw.Stop()
	log.Info().Msg("SIGMA SGW stopped")
}

func setupLogging(level string) {
	zerolog.TimeFieldFormat = zerolog.TimeFormatUnix
	l, err := zerolog.ParseLevel(level)
	if err != nil {
		l = zerolog.InfoLevel
	}
	zerolog.SetGlobalLevel(l)
	log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr, TimeFormat: time.RFC3339})
}

func loadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return defaultConfig(), nil
		}
		return nil, err
	}

	config := defaultConfig()
	if err := yaml.Unmarshal(data, config); err != nil {
		return nil, err
	}
	return config, nil
}

func defaultConfig() *Config {
	c := &Config{}
	c.SCTP.LocalIP = "0.0.0.0"
	c.SCTP.LocalPort = 2905
	c.SCTP.RemoteIP = "osmo-stp"
	c.SCTP.RemotePort = 2905
	c.SCTP.OPC = 2
	c.SCTP.DPC = 1

	c.M3UA.ASPID = "sgw-asp-1"
	c.M3UA.RoutingContext = 100
	c.M3UA.HeartbeatInterval = "30s"

	c.Diameter.Enabled = true
	c.Diameter.LocalHost = "sigma-sgw.example.com"
	c.Diameter.LocalRealm = "example.com"
	c.Diameter.ListenAddr = "0.0.0.0:3868"
	c.Diameter.TLSEnabled = false

	c.Firewall.DefaultAction = "allow"
	c.Firewall.RateLimit.Enabled = true
	c.Firewall.RateLimit.MaxPerSecond = 10000

	c.NATS.URLs = []string{"nats://nats:4222"}
	c.NATS.ClusterID = "sigma-cluster"
	c.NATS.SubjectPrefix = "sigma"

	c.Metrics.Enabled = true
	c.Metrics.Port = 9090

	return c
}

// NewSGW creates a new Signaling Gateway
func NewSGW(config *Config) (*SGW, error) {
	ctx, cancel := context.WithCancel(context.Background())

	sgw := &SGW{
		config:  config,
		ctx:     ctx,
		cancel:  cancel,
		stopCh:  make(chan struct{}),
		errCh:   make(chan error, 8),
		metrics: observability.NewRegistry(),
	}

	sgw.initFirewall()

	if err := sgw.initSS7Stack(); err != nil {
		cancel()
		return nil, fmt.Errorf("init SS7 stack: %w", err)
	}

	if config.Diameter.Enabled {
		if err := sgw.initDiameterStack(); err != nil {
			cancel()
			return nil, fmt.Errorf("init Diameter stack: %w", err)
		}
	}

	sgw.initBus()

	return sgw, nil
}

func (s *SGW) initFirewall() {
	cfg := firewall.EngineConfig{
		DefaultAction: firewall.Action(s.config.Firewall.DefaultAction),
		RateLimit:     s.config.Firewall.RateLimit.Enabled,
		RulesFile:     s.config.Firewall.RulesFile,
	}
	s.firewall = firewall.NewEngine(cfg)
	s.firewall.SetRules(firewall.DefaultRules())
	if s.config.Firewall.RulesFile != "" {
		if err := s.firewall.ReloadRules(); err != nil {
			log.Warn().Err(err).Str("file", s.config.Firewall.RulesFile).Msg("Failed to reload firewall rules, keeping defaults")
		}
	}
	log.Info().Int("rules", len(s.firewall.GetRules())).Msg("Firewall rule engine initialized")
}

func (s *SGW) initBus() {
	if len(s.config.NATS.URLs) == 0 {
		return
	}
	eventBus, err := bus.Connect(s.config.NATS.URLs, "sigma-sgw")
	if err != nil {
		log.Warn().Err(err).Msg("NATS unavailable; SGW continues without event bus")
		return
	}
	s.bus = eventBus
}

func (s *SGW) initSS7Stack() error {
	sctpConfig := &sctp.Config{
		LocalIP:          s.config.SCTP.LocalIP,
		LocalPort:        s.config.SCTP.LocalPort,
		RemoteIP:         s.config.SCTP.RemoteIP,
		RemotePort:       s.config.SCTP.RemotePort,
		MultiHomingAddrs: s.config.SCTP.MultiHoming,
	}

	assoc, err := sctp.NewAssociation(sctpConfig)
	if err != nil {
		return fmt.Errorf("create SCTP association: %w", err)
	}
	s.sctpAssoc = assoc

	hbInterval, _ := time.ParseDuration(s.config.M3UA.HeartbeatInterval)
	m3uaConfig := &m3ua.Config{
		ASPID:             s.config.M3UA.ASPID,
		OPC:               s.config.SCTP.OPC,
		DPC:               s.config.SCTP.DPC,
		RoutingContext:    s.config.M3UA.RoutingContext,
		HeartbeatInterval: hbInterval,
	}
	s.m3ua = m3ua.NewM3UA(m3uaConfig, s.sctpAssoc)

	sccpConfig := &sccp.Config{
		LocalPC:  s.config.SCTP.OPC,
		LocalSSN: sccp.SSN_MGMT,
		RemotePC: s.config.SCTP.DPC,
		M3UA:     s.m3ua,
	}
	s.sccp, err = sccp.NewSCCP(sccpConfig, s.m3ua)
	if err != nil {
		return fmt.Errorf("create SCCP: %w", err)
	}

	tcapConfig := &tcap.Config{
		LocalPC:  s.config.SCTP.OPC,
		LocalSSN: sccp.SSN_MGMT,
		SCCP:     s.sccp,
	}
	s.tcap, err = tcap.NewTCAP(tcapConfig, s.sccp)
	if err != nil {
		return fmt.Errorf("create TCAP: %w", err)
	}

	return nil
}

func (s *SGW) initDiameterStack() error {
	diameterConfig := &base.Config{
		LocalHost:        s.config.Diameter.LocalHost,
		LocalRealm:       s.config.Diameter.LocalRealm,
		ListenAddr:       s.config.Diameter.ListenAddr,
		WatchdogInterval: 30 * time.Second,
	}

	server, err := diameterapp.New(diameterConfig,
		diameterapp.Factory{AppID: gx.AppID, New: func(peer *base.Peer) diameterapp.Application {
			return gx.NewGxHandler(peer, &gxAppHandler{sgw: s})
		}},
		diameterapp.Factory{AppID: gy.AppID, New: func(peer *base.Peer) diameterapp.Application {
			return gy.NewHandler(peer, &gyAppHandler{sgw: s})
		}},
	)
	if err != nil {
		return err
	}
	server.SetFirewall(s.firewall)
	s.diameter = server
	return nil
}

// Start starts the SGW
func (s *SGW) Start() error {
	log.Info().Msg("Starting SGW components...")

	if err := s.m3ua.Start(); err != nil {
		return fmt.Errorf("start M3UA: %w", err)
	}
	if err := s.sccp.Start(); err != nil {
		return fmt.Errorf("start SCCP: %w", err)
	}
	if err := s.tcap.Start(); err != nil {
		return fmt.Errorf("start TCAP: %w", err)
	}

	if s.diameter != nil {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			s.errCh <- s.diameter.Serve(s.ctx)
		}()
	}

	if s.config.Metrics.Enabled {
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			addr := fmt.Sprintf(":%d", s.config.Metrics.Port)
			s.errCh <- observability.NewServer(addr, s.metrics, nil).Run(s.ctx)
		}()
	}

	s.wg.Add(1)
	go s.routeSS7ToNATS()

	log.Info().Msg("SGW started successfully")
	return nil
}

// Stop stops the SGW
func (s *SGW) Stop() error {
	log.Info().Msg("Stopping SGW...")

	s.cancel()
	close(s.stopCh)
	s.wg.Wait()

	s.tcap.Stop()
	s.sccp.Stop()
	s.m3ua.Stop()
	s.sctpAssoc.Close()

	if s.bus != nil {
		s.bus.Close()
	}

	log.Info().Msg("SGW stopped")
	return nil
}

// routeSS7ToNATS forwards MAP operations received over TCAP to the internal
// event bus so that the HLR/EIR nodes can answer them.
func (s *SGW) routeSS7ToNATS() {
	defer s.wg.Done()
	if s.bus == nil {
		<-s.ctx.Done()
		return
	}
	for {
		select {
		case <-s.ctx.Done():
			return
		case msg, ok := <-s.tcap.RecvCh():
			if !ok {
				return
			}
			s.metrics.Inc("sigma_sgw_ss7_messages_total", map[string]string{"direction": "inbound"})
			if err := s.bus.Publish("sigma.ss7.inbound", msg); err != nil {
				log.Warn().Err(err).Msg("Failed to publish SS7 message")
			}
		}
	}
}

// gxAppHandler implements gx.GxApplicationHandler
type gxAppHandler struct {
	sgw *SGW
}

func (h *gxAppHandler) cca(ccr *gx.CCR) *gx.CCA {
	return &gx.CCA{
		SessionID:       ccr.SessionID,
		ResultCode:      gx.ResultCodeSuccess,
		OriginHost:      h.sgw.config.Diameter.LocalHost,
		OriginRealm:     h.sgw.config.Diameter.LocalRealm,
		CCRequestType:   ccr.CCRequestType,
		CCRequestNumber: ccr.CCRequestNumber,
	}
}

func (h *gxAppHandler) HandleCCRInitial(ctx context.Context, ccr *gx.CCR) (*gx.CCA, error) {
	log.Info().Str("session", ccr.SessionID).Msg("Gx CCR Initial")
	h.sgw.metrics.Inc("sigma_sgw_gx_requests_total", map[string]string{"type": "initial"})
	return h.cca(ccr), nil
}

func (h *gxAppHandler) HandleCCRUpdate(ctx context.Context, session *gx.GxSession, ccr *gx.CCR) (*gx.CCA, error) {
	log.Info().Str("session", ccr.SessionID).Msg("Gx CCR Update")
	h.sgw.metrics.Inc("sigma_sgw_gx_requests_total", map[string]string{"type": "update"})
	return h.cca(ccr), nil
}

func (h *gxAppHandler) HandleCCRTerminate(ctx context.Context, session *gx.GxSession, ccr *gx.CCR) (*gx.CCA, error) {
	log.Info().Str("session", ccr.SessionID).Msg("Gx CCR Terminate")
	h.sgw.metrics.Inc("sigma_sgw_gx_requests_total", map[string]string{"type": "terminate"})
	return h.cca(ccr), nil
}

// gyAppHandler implements gy.ApplicationHandler
type gyAppHandler struct {
	sgw *SGW
}

func (h *gyAppHandler) cca(ccr *gy.CCR) *gy.CCA {
	return &gy.CCA{
		SessionID:          ccr.SessionID,
		ResultCode:         gy.ResultCodeSuccess,
		OriginHost:         h.sgw.config.Diameter.LocalHost,
		OriginRealm:        h.sgw.config.Diameter.LocalRealm,
		CCRequestType:      ccr.CCRequestType,
		CCRequestNumber:    ccr.CCRequestNumber,
		GrantedServiceUnit: &gy.ServiceUnit{TimeQuota: 3600, VolumeQuota: 1 << 30},
		ValidityTime:       3600,
	}
}

func (h *gyAppHandler) HandleCCRInitial(ctx context.Context, ccr *gy.CCR) (*gy.CCA, error) {
	log.Info().Str("session", ccr.SessionID).Msg("Gy CCR Initial")
	h.sgw.metrics.Inc("sigma_sgw_gy_requests_total", map[string]string{"type": "initial"})
	return h.cca(ccr), nil
}

func (h *gyAppHandler) HandleCCRUpdate(ctx context.Context, session *gy.Session, ccr *gy.CCR) (*gy.CCA, error) {
	log.Info().Str("session", ccr.SessionID).Msg("Gy CCR Update")
	h.sgw.metrics.Inc("sigma_sgw_gy_requests_total", map[string]string{"type": "update"})
	return h.cca(ccr), nil
}

func (h *gyAppHandler) HandleCCRTerminate(ctx context.Context, session *gy.Session, ccr *gy.CCR) (*gy.CCA, error) {
	log.Info().Str("session", ccr.SessionID).Msg("Gy CCR Terminate")
	h.sgw.metrics.Inc("sigma_sgw_gy_requests_total", map[string]string{"type": "terminate"})
	return h.cca(ccr), nil
}
