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
	"github.com/org/sigma/internal/mmsc"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/storage"
	"github.com/rs/zerolog/log"
)

type nodeConfig struct {
	MMSC struct {
		MM1 struct {
			Enabled bool   `yaml:"enabled"`
			Addr    string `yaml:"addr"`
		} `yaml:"mm1"`
		MM7 struct {
			Enabled      bool   `yaml:"enabled"`
			Addr         string `yaml:"addr"`
			VASPID       string `yaml:"vasp_id"`
			VASPPassword string `yaml:"vasp_password"`
		} `yaml:"mm7"`
		MaxMessageSize int    `yaml:"max_message_size"`
		MediaDir       string `yaml:"media_dir"`
		PreviewBaseURL string `yaml:"preview_base_url"`
		Fallback       struct {
			Enabled    bool   `yaml:"enabled"`
			SMSSubject string `yaml:"sms_subject"`
		} `yaml:"fallback"`
	} `yaml:"mmsc"`
	NATS    config.NATS    `yaml:"nats"`
	Metrics config.Metrics `yaml:"metrics"`
}

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	app.SetupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA MMSC")

	cfg := defaults()
	if err := config.Load(*configFile, &cfg); err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	eventBus, err := bus.Connect(cfg.NATS.URLsOrDefault(), "sigma-mmsc")
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to NATS")
	}
	defer eventBus.Close()

	var media mmsc.MediaStore
	if cfg.MMSC.MediaDir != "" {
		local, err := mmsc.NewLocalMediaStore(cfg.MMSC.MediaDir)
		if err != nil {
			log.Fatal().Err(err).Str("dir", cfg.MMSC.MediaDir).Msg("Failed to open media store")
		}
		media = local
		log.Info().Str("dir", cfg.MMSC.MediaDir).Msg("Using local media store")
	} else {
		media = mmsc.NewMemoryMediaStore()
	}

	var sender mmsc.SMSSender
	if cfg.MMSC.Fallback.Enabled {
		sender = &mmsc.BusSMSSender{Bus: eventBus, Subject: cfg.MMSC.Fallback.SMSSubject}
	}

	metrics := observability.NewRegistry()
	recorder := cdr.NewRecorder(storage.NewMemoryCDRs(100000), cdr.NewNATSPublisher(eventBus, cdr.Subject, "sigma-mmsc"))
	service := mmsc.NewService(&mmsc.Config{
		MaxMessageSize:  cfg.MMSC.MaxMessageSize,
		PreviewBaseURL:  cfg.MMSC.PreviewBaseURL,
		FallbackEnabled: cfg.MMSC.Fallback.Enabled,
		VASPID:          cfg.MMSC.MM7.VASPID,
		VASPPassword:    cfg.MMSC.MM7.VASPPassword,
	}, media, sender, recorder, metrics)
	if err := service.RegisterNATS(eventBus); err != nil {
		log.Fatal().Err(err).Msg("Failed to register NATS handlers")
	}

	errCh := make(chan error, 4)
	if cfg.MMSC.MM1.Enabled {
		go func() {
			errCh <- app.ServeHTTP(ctx, "mmsc-mm1", cfg.MMSC.MM1.Addr, service.Handler())
		}()
	}
	if cfg.MMSC.MM7.Enabled {
		go func() {
			errCh <- app.ServeHTTP(ctx, "mmsc-mm7", cfg.MMSC.MM7.Addr, service.Handler())
		}()
	}
	go func() {
		errCh <- observability.NewServer(cfg.Metrics.AddrOrDefault(), metrics, eventBus.Healthy).Run(ctx)
	}()

	log.Info().Msg("SIGMA MMSC started")
	select {
	case <-ctx.Done():
		log.Info().Msg("Shutdown signal received")
	case err := <-errCh:
		if err != nil {
			log.Error().Err(err).Msg("MMSC server stopped with an error")
		}
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	log.Info().Msg("SIGMA MMSC stopped")
}

func defaults() nodeConfig {
	var cfg nodeConfig
	cfg.MMSC.MM1.Enabled = true
	cfg.MMSC.MM1.Addr = ":8081"
	cfg.MMSC.MM7.Enabled = true
	cfg.MMSC.MM7.Addr = ":8083"
	cfg.MMSC.MaxMessageSize = 300 * 1024
	cfg.MMSC.PreviewBaseURL = "http://localhost:8081/mm1/messages"
	cfg.MMSC.Fallback.Enabled = true
	cfg.NATS.URLs = []string{"nats://127.0.0.1:4222"}
	cfg.Metrics.Enabled = true
	cfg.Metrics.Port = 9093
	return cfg
}
