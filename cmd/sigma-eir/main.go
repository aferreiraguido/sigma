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
	"github.com/org/sigma/internal/eir"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/diameter/base"
	"github.com/org/sigma/pkg/sigma-core/diameter/swm"
	"github.com/redis/go-redis/v9"
	"github.com/rs/zerolog/log"
)

type nodeConfig struct {
	EIR struct {
		SSN      uint8        `yaml:"ssn"`
		Redis    config.Redis `yaml:"redis"`
		API      config.API   `yaml:"api"`
		Diameter struct {
			Enabled    bool   `yaml:"enabled"`
			ListenAddr string `yaml:"listen_addr"`
			LocalHost  string `yaml:"local_host"`
			LocalRealm string `yaml:"local_realm"`
			CacheTTL   string `yaml:"cache_ttl"`
		} `yaml:"diameter"`
	} `yaml:"eir"`
	NATS    config.NATS    `yaml:"nats"`
	Metrics config.Metrics `yaml:"metrics"`
}

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	app.SetupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA EIR")

	cfg := defaults()
	if err := config.Load(*configFile, &cfg); err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	equipment := openEquipment(cfg.EIR.Redis)

	eventBus, err := bus.Connect(cfg.NATS.URLsOrDefault(), "sigma-eir")
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to NATS")
	}
	defer eventBus.Close()

	metrics := observability.NewRegistry()
	recorder := cdr.NewRecorder(storage.NewMemoryCDRs(100000), cdr.NewNATSPublisher(eventBus, cdr.Subject, "sigma-eir"))
	service := eir.NewService(equipment, recorder, metrics)
	if err := service.RegisterNATS(eventBus); err != nil {
		log.Fatal().Err(err).Msg("Failed to register NATS handlers")
	}

	errCh := make(chan error, 4)
	if cfg.EIR.API.Enabled {
		go func() {
			errCh <- app.ServeHTTP(ctx, "eir-api", cfg.EIR.API.AddrOrDefault(":8081"), service.Handler())
		}()
	}
	go func() {
		errCh <- observability.NewServer(cfg.Metrics.AddrOrDefault(), metrics, eventBus.Healthy).Run(ctx)
	}()

	if cfg.EIR.Diameter.Enabled {
		diameterCfg := &base.Config{
			LocalHost:  firstNonEmpty(cfg.EIR.Diameter.LocalHost, "sigma-eir.example.com"),
			LocalRealm: firstNonEmpty(cfg.EIR.Diameter.LocalRealm, "example.com"),
			ListenAddr: firstNonEmpty(cfg.EIR.Diameter.ListenAddr, "0.0.0.0:3869"),
		}
		cacheTTL := config.Duration(cfg.EIR.Diameter.CacheTTL, 5*time.Minute)
		server, err := diameterapp.New(diameterCfg,
			diameterapp.Factory{AppID: swm.AppID, New: func(peer *base.Peer) diameterapp.Application {
				return swm.NewHandler(peer, eir.NewSwmAdapter(service, diameterCfg.LocalHost, diameterCfg.LocalRealm), cacheTTL)
			}},
		)
		if err != nil {
			log.Fatal().Err(err).Msg("Failed to create Diameter server")
		}
		go func() { errCh <- server.Serve(ctx) }()
	}

	log.Info().Msg("SIGMA EIR started")
	select {
	case <-ctx.Done():
		log.Info().Msg("Shutdown signal received")
	case err := <-errCh:
		if err != nil {
			log.Error().Err(err).Msg("EIR server stopped with an error")
		}
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	log.Info().Msg("SIGMA EIR stopped")
}

func defaults() nodeConfig {
	var cfg nodeConfig
	cfg.EIR.SSN = 9
	cfg.EIR.API.Enabled = true
	cfg.EIR.API.Addr = ":8081"
	cfg.EIR.Diameter.ListenAddr = "0.0.0.0:3869"
	cfg.NATS.URLs = []string{"nats://127.0.0.1:4222"}
	cfg.Metrics.Enabled = true
	cfg.Metrics.Port = 9091
	return cfg
}

func openEquipment(redisCfg config.Redis) storage.EquipmentStore {
	if redisCfg.Addr == "" {
		return storage.NewMemoryEquipment()
	}
	client := redis.NewClient(&redis.Options{Addr: redisCfg.Addr, Password: redisCfg.Password, DB: redisCfg.DB})
	pingCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		log.Warn().Err(err).Str("addr", redisCfg.Addr).Msg("Redis unavailable, using in-memory equipment store")
		return storage.NewMemoryEquipment()
	}
	prefix := redisCfg.KeyPrefix
	if prefix == "" {
		prefix = "sigma:eir:"
	}
	log.Info().Str("addr", redisCfg.Addr).Msg("Using Redis equipment store")
	return storage.NewRedisEquipment(client, prefix)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}
