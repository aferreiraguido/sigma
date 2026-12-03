package main

import (
	"context"
	"flag"
	"net"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/org/sigma/internal/app"
	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/cdr"
	"github.com/org/sigma/internal/config"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/sigma5g"
	"github.com/org/sigma/internal/storage"
	"github.com/org/sigma/pkg/sigma-core/sba/nrf"
	"github.com/rs/zerolog/log"
)

type nodeConfig struct {
	FiveG struct {
		NRFURL            string     `yaml:"nrf_url"`
		NFInstanceID      string     `yaml:"nf_instance_id"`
		NFType            string     `yaml:"nf_type"`
		NFStatus          string     `yaml:"nf_status"`
		FQDN              string     `yaml:"fqdn"`
		ServiceNames      []string   `yaml:"service_names"`
		Scheme            string     `yaml:"scheme"`
		HeartbeatInterval string     `yaml:"heartbeat_interval"`
		DiscoveryTTL      string     `yaml:"discovery_ttl"`
		API               config.API `yaml:"api"`
	} `yaml:"5g"`
	NATS    config.NATS    `yaml:"nats"`
	Metrics config.Metrics `yaml:"metrics"`
}

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	app.SetupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA 5G SBA Gateway")

	cfg := defaults()
	if err := config.Load(*configFile, &cfg); err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	eventBus, err := bus.Connect(cfg.NATS.URLsOrDefault(), "sigma-5g")
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to connect to NATS")
	}
	defer eventBus.Close()

	if cfg.FiveG.NFInstanceID == "" {
		cfg.FiveG.NFInstanceID = uuid.NewString()
	}
	profile := &nrf.NFProfile{
		NFInstanceID:  cfg.FiveG.NFInstanceID,
		NFType:        cfg.FiveG.NFType,
		NFStatus:      cfg.FiveG.NFStatus,
		FQDN:          cfg.FiveG.FQDN,
		NFServiceList: buildServices(cfg.FiveG.ServiceNames, cfg.FiveG.Scheme, cfg.FiveG.API.Addr),
	}

	metrics := observability.NewRegistry()
	recorder := cdr.NewRecorder(storage.NewMemoryCDRs(100000), cdr.NewNATSPublisher(eventBus, cdr.Subject, "sigma-5g"))
	service, err := sigma5g.NewService(&sigma5g.Config{
		NRFURL:            cfg.FiveG.NRFURL,
		Profile:           profile,
		HeartbeatInterval: config.Duration(cfg.FiveG.HeartbeatInterval, 30*time.Second),
		DiscoveryTTL:      config.Duration(cfg.FiveG.DiscoveryTTL, 5*time.Minute),
	}, eventBus, recorder, metrics)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create 5G gateway")
	}

	if cfg.FiveG.NRFURL != "" {
		if err := service.Start(ctx); err != nil {
			log.Error().Err(err).Msg("NRF registration failed; continuing without registration")
		}
	} else {
		log.Warn().Msg("No NRF URL configured; 5G client calls are disabled")
	}

	errCh := make(chan error, 3)
	if cfg.FiveG.API.Enabled {
		go func() {
			errCh <- app.ServeHTTP(ctx, "5g-api", cfg.FiveG.API.AddrOrDefault(":8090"), service.Handler())
		}()
	}
	go func() {
		errCh <- observability.NewServer(cfg.Metrics.AddrOrDefault(), metrics, eventBus.Healthy).Run(ctx)
	}()

	log.Info().Str("nf_type", profile.NFType).Msg("SIGMA 5G gateway started")
	select {
	case <-ctx.Done():
		log.Info().Msg("Shutdown signal received")
	case err := <-errCh:
		if err != nil {
			log.Error().Err(err).Msg("5G server stopped with an error")
		}
	}
	if cfg.FiveG.NRFURL != "" {
		deregisterCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = service.Deregister(deregisterCtx)
		cancel()
	}
	stop()
	time.Sleep(100 * time.Millisecond)
	log.Info().Msg("SIGMA 5G gateway stopped")
}

func defaults() nodeConfig {
	var cfg nodeConfig
	cfg.FiveG.NFType = "SMF"
	cfg.FiveG.NFStatus = "REGISTERED"
	cfg.FiveG.Scheme = "http"
	cfg.FiveG.ServiceNames = []string{"nsmf-pdusession"}
	cfg.FiveG.HeartbeatInterval = "30s"
	cfg.FiveG.DiscoveryTTL = "5m"
	cfg.FiveG.API.Enabled = true
	cfg.FiveG.API.Addr = ":8090"
	cfg.NATS.URLs = []string{"nats://127.0.0.1:4222"}
	cfg.Metrics.Enabled = true
	cfg.Metrics.Port = 9094
	return cfg
}

func buildServices(names []string, scheme, apiAddr string) []nrf.NFService {
	host, port := splitHostPort(apiAddr)
	services := make([]nrf.NFService, 0, len(names))
	for _, name := range names {
		services = append(services, nrf.NFService{
			ServiceInstanceID: uuid.NewString(),
			ServiceName:       name,
			Scheme:            scheme,
			NFServiceStatus:   "REGISTERED",
			APIPrefix:         "/",
			Versions: []nrf.NFServiceVersion{{
				APIVersionInURI: "v1",
				APIFullVersion:  "1.0.0",
			}},
			IPEndPoints: []nrf.IPEndPoint{{IPv4Address: host, Port: port}},
		})
	}
	return services
}

func splitHostPort(addr string) (string, int) {
	host, portText, err := net.SplitHostPort(addr)
	if err != nil {
		return "127.0.0.1", 8090
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		port = 8090
	}
	return host, port
}
