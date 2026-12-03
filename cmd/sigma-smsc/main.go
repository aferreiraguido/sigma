package main

import (
	"context"
	"flag"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/org/sigma/internal/app"
	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/config"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/smpp"
	"github.com/org/sigma/internal/smsc"
	"github.com/org/sigma/internal/storage"
	"github.com/rs/zerolog/log"
)

type nodeConfig struct {
	SMSC struct {
		SSN   uint8        `yaml:"ssn"`
		Redis config.Redis `yaml:"redis"`
		SMPP  struct {
			Enabled     bool   `yaml:"enabled"`
			Addr        string `yaml:"addr"`
			SystemID    string `yaml:"system_id"`
			Password    string `yaml:"password"`
			SystemType  string `yaml:"system_type"`
			MaxSessions int    `yaml:"max_sessions"`
		} `yaml:"smpp"`
		API config.API `yaml:"api"`
		HLR struct {
			Enabled bool   `yaml:"enabled"`
			Subject string `yaml:"subject"`
			Timeout string `yaml:"timeout"`
		} `yaml:"hlr_lookup"`
		JournalSize int `yaml:"journal_size"`
	} `yaml:"smsc"`
	NATS    config.NATS    `yaml:"nats"`
	Metrics config.Metrics `yaml:"metrics"`
}

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	app.SetupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA SMSC")

	cfg := defaults()
	if err := config.Load(*configFile, &cfg); err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	eventBus, err := bus.Connect(cfg.NATS.URLsOrDefault(), "sigma-smsc")
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to NATS")
	}
	defer eventBus.Close()

	metrics := observability.NewRegistry()
	recorder := cdr.NewRecorder(storage.NewMemoryCDRs(100000), cdr.NewNATSPublisher(eventBus, cdr.Subject, "sigma-smsc"))
	journal := storage.NewMemoryMessages(cfg.SMSC.JournalSize)

	var lookup smsc.RouteLookup
	if cfg.SMSC.HLR.Enabled {
		lookup = &smsc.BusRouteLookup{
			Bus:     eventBus,
			Subject: cfg.SMSC.HLR.Subject,
			Timeout: config.Duration(cfg.SMSC.HLR.Timeout, 2*time.Second),
		}
	}
	forward := &smsc.BusMTForwarder{Bus: eventBus}
	service := smsc.NewService(journal, lookup, forward, recorder, metrics)
	service.SetBus(eventBus)
	if err := service.RegisterNATS(eventBus); err != nil {
		log.Fatal().Err(err).Msg("Failed to register NATS handlers")
	}

	errCh := make(chan error, 4)

	if cfg.SMSC.SMPP.Enabled {
		serverCfg := smpp.DefaultServerConfig()
		serverCfg.Addr = cfg.SMSC.SMPP.Addr
		serverCfg.SystemID = cfg.SMSC.SMPP.SystemID
		serverCfg.Password = cfg.SMSC.SMPP.Password
		serverCfg.SystemType = cfg.SMSC.SMPP.SystemType
		if cfg.SMSC.SMPP.MaxSessions > 0 {
			serverCfg.MaxSessions = cfg.SMSC.SMPP.MaxSessions
		}
		server := smpp.NewServer(serverCfg, smsc.NewSMPPHandler(service))
		go func() { errCh <- server.ListenAndServe(ctx) }()
	}

	if cfg.SMSC.API.Enabled {
		go func() {
			errCh <- app.ServeHTTP(ctx, "smsc-api", cfg.SMSC.API.AddrOrDefault(":8082"), service.Handler())
		}()
	}
	go func() {
		errCh <- observability.NewServer(cfg.Metrics.AddrOrDefault(), metrics, eventBus.Healthy).Run(ctx)
	}()

	log.Info().Msg("SIGMA SMSC started")
	select {
	case <-ctx.Done():
		log.Info().Msg("Shutdown signal received")
	case err := <-errCh:
		if err != nil {
			log.Error().Err(err).Msg("SMSC server stopped with an error")
		}
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	log.Info().Msg("SIGMA SMSC stopped")
}

func defaults() nodeConfig {
	var cfg nodeConfig
	cfg.SMSC.SSN = 8
	cfg.SMSC.SMPP.Enabled = true
	cfg.SMSC.SMPP.Addr = ":2775"
	cfg.SMSC.SMPP.SystemID = "sigma-smsc"
	cfg.SMSC.SMPP.MaxSessions = 1000
	cfg.SMSC.API.Enabled = true
	cfg.SMSC.API.Addr = ":8082"
	cfg.SMSC.HLR.Enabled = true
	cfg.SMSC.HLR.Timeout = "2s"
	cfg.SMSC.JournalSize = 100000
	cfg.NATS.URLs = []string{"nats://127.0.0.1:4222"}
	cfg.Metrics.Enabled = true
	cfg.Metrics.Port = 9092
	return cfg
}
