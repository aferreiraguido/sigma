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
	"github.com/org/sigma/internal/diameterapp"
	"github.com/org/sigma/internal/hlr"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/org/sigma/pkg/sigma-core/diameter/cx"
	"github.com/org/sigma/pkg/sigma-core/diameter/sh"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

type nodeConfig struct {
	HLR struct {
		SSN        uint8        `yaml:"ssn"`
		AuthSecret string       `yaml:"auth_secret"`
		Redis      config.Redis `yaml:"redis"`
		API        config.API   `yaml:"api"`
		Diameter   struct {
			Enabled    bool   `yaml:"enabled"`
			ListenAddr string `yaml:"listen_addr"`
			LocalHost  string `yaml:"local_host"`
			LocalRealm string `yaml:"local_realm"`
			IMSMode    bool   `yaml:"ims_mode"` // emit SIP-Auth-Data-Item instead of Authentication-Info
		} `yaml:"diameter"`
	} `yaml:"hlr"`
	NATS    config.NATS    `yaml:"nats"`
	Metrics config.Metrics `yaml:"metrics"`
}

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	app.SetupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA HLR")

	cfg := defaults()
	if err := config.Load(*configFile, &cfg); err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	subscriptions := openSubscribers(cfg.HLR.Redis)

	eventBus, err := bus.Connect(cfg.NATS.URLsOrDefault(), "sigma-hlr")
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to NATS")
	}
	defer eventBus.Close()

	metrics := observability.NewRegistry()
	recorder := cdr.NewRecorder(storage.NewMemoryCDRs(100000), cdr.NewNATSPublisher(eventBus, cdr.Subject, "sigma-hlr"))
	service := hlr.NewService(subscriptions, []byte(cfg.HLR.AuthSecret), recorder, metrics)
	if err := service.RegisterNATS(eventBus); err != nil {
		log.Fatal().Err(err).Msg("Failed to register NATS handlers")
	}

	errCh := make(chan error, 4)
	if cfg.HLR.API.Enabled {
		go func() {
			errCh <- app.ServeHTTP(ctx, "hlr-api", cfg.HLR.API.AddrOrDefault(":8080"), service.Handler())
		}()
	}
	go func() {
		errCh <- observability.NewServer(cfg.Metrics.AddrOrDefault(), metrics, eventBus.Healthy).Run(ctx)
	}()

	if cfg.HLR.Diameter.Enabled {
		diameterCfg := &base.Config{
			LocalHost:  firstNonEmpty(cfg.HLR.Diameter.LocalHost, "sigma-hlr.example.com"),
			LocalRealm: firstNonEmpty(cfg.HLR.Diameter.LocalRealm, "example.com"),
			ListenAddr: firstNonEmpty(cfg.HLR.Diameter.ListenAddr, "0.0.0.0:3868"),
		}
		server, err := diameterapp.New(diameterCfg,
			diameterapp.Factory{AppID: cx.AppID, New: func(peer *base.Peer) diameterapp.Application {
				return cx.NewHandler(peer, hlr.NewCxAdapter(service, diameterCfg.LocalHost, diameterCfg.LocalRealm, cfg.HLR.Diameter.IMSMode))
			}},
			diameterapp.Factory{AppID: sh.AppID, New: func(peer *base.Peer) diameterapp.Application {
				return sh.NewHandler(peer, hlr.NewShAdapter(service, diameterCfg.LocalHost, diameterCfg.LocalRealm))
			}},
		)
		if err != nil {
			log.Fatal().Err(err).Msg("Failed to create Diameter server")
		}
		go func() { errCh <- server.Serve(ctx) }()
	}

	log.Info().Msg("SIGMA HLR started")
	select {
	case <-ctx.Done():
		log.Info().Msg("Shutdown signal received")
	case err := <-errCh:
		if err != nil {
			log.Error().Err(err).Msg("HLR server stopped with an error")
		}
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	log.Info().Msg("SIGMA HLR stopped")
}

func defaults() nodeConfig {
	var cfg nodeConfig
	cfg.HLR.SSN = 6
	cfg.HLR.API.Enabled = true
	cfg.HLR.API.Addr = ":8080"
	cfg.HLR.Diameter.ListenAddr = "0.0.0.0:3868"
	cfg.NATS.URLs = []string{"nats://127.0.0.1:4222"}
	cfg.Metrics.Enabled = true
	cfg.Metrics.Port = 9090
	return cfg
}

func openSubscribers(redisCfg config.Redis) storage.SubscriberStore {
	if redisCfg.Addr == "" {
		return storage.NewMemorySubscribers()
	}
	client := redis.NewClient(&redis.Options{Addr: redisCfg.Addr, Password: redisCfg.Password, DB: redisCfg.DB})
	pingCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		log.Warn().Err(err).Str("addr", redisCfg.Addr).Msg("Redis unavailable, using in-memory subscriber store")
		return storage.NewMemorySubscribers()
	}
	prefix := redisCfg.KeyPrefix
	if prefix == "" {
		prefix = "sigma:hlr:"
	}
	log.Info().Str("addr", redisCfg.Addr).Msg("Using Redis subscriber store")
	return storage.NewRedisSubscribers(client, prefix)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
