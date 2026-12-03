package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/org/sigma/internal/bus"
	"github.com/org/sigma/internal/observability"
	"github.com/org/sigma/internal/proto"
	"github.com/org/sigma/pkg/sigma-core/map3gpp"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"gopkg.in/yaml.v3"
)

// Config holds the sigma-ussd configuration
type Config struct {
	USSD struct {
		SSN         uint8  `yaml:"ssn"`
		DialogTTL   string `yaml:"dialog_ttl"`
		MaxSessions int    `yaml:"max_sessions"`

		Redis struct {
			Addr      string `yaml:"addr"`
			DB        int    `yaml:"db"`
			KeyPrefix string `yaml:"key_prefix"`
		} `yaml:"redis"`

		Webhook struct {
			URL          string `yaml:"url"`
			Timeout      string `yaml:"timeout"`
			Retries      int    `yaml:"retries"`
			RetryBackoff string `yaml:"retry_backoff"`
		} `yaml:"webhook"`

		DiameterSH struct {
			Enabled   bool   `yaml:"enabled"`
			PeerHost  string `yaml:"peer_host"`
			PeerRealm string `yaml:"peer_realm"`
		} `yaml:"diameter_sh"`
	} `yaml:"ussd"`

	NATS struct {
		URLs          []string `yaml:"urls"`
		ClusterID     string   `yaml:"cluster_id"`
		SubjectPrefix string   `yaml:"subject_prefix"`
		ConsumerGroup string   `yaml:"consumer_group"`
	} `yaml:"nats"`

	Metrics struct {
		Enabled bool `yaml:"enabled"`
		Port    int  `yaml:"port"`
	} `yaml:"metrics"`
}

// USSD represents the USSD gateway
type USSD struct {
	config *Config
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	bus     *bus.Bus
	client  *http.Client
	metrics *observability.Registry

	mapLayer *map3gpp.MAPLayer

	// Session management
	sessions map[string]*USSDSession
	mu       sync.RWMutex
}

type USSDSession struct {
	SessionID   string
	InvokeID    int
	DialogID    string
	MSISDN      string
	IMSI        string
	IMEI        string
	USSDString  string
	DCS         byte
	State       SessionState
	CurrentMenu string
	Step        int
	CreatedAt   time.Time
	ExpiresAt   time.Time
	Metadata    map[string]string
}

type SessionState int

const (
	SessionStateNew SessionState = iota
	SessionStateActive
	SessionStateWaiting
	SessionStateEnding
	SessionStateEnded
)

func main() {
	configFile := flag.String("config", "config.yaml", "Configuration file path")
	logLevel := flag.String("log-level", "info", "Log level (debug, info, warn, error)")
	flag.Parse()

	setupLogging(*logLevel)
	log.Info().Msg("Starting SIGMA USSD Gateway")

	config, err := loadConfig(*configFile)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to load configuration")
	}

	ussd, err := NewUSSD(config)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to create USSD gateway")
	}

	if err := ussd.Start(); err != nil {
		log.Fatal().Err(err).Msg("Failed to start USSD gateway")
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Info().Msg("Shutdown signal received, stopping...")
	ussd.Stop()
	log.Info().Msg("SIGMA USSD stopped")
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
	c.USSD.SSN = 147
	c.USSD.DialogTTL = "180s"
	c.USSD.MaxSessions = 100000

	c.USSD.Redis.Addr = "redis:6379"
	c.USSD.Redis.DB = 0
	c.USSD.Redis.KeyPrefix = "sigma:ussd:"

	c.USSD.Webhook.URL = "http://backend:8080/ussd"
	c.USSD.Webhook.Timeout = "5s"
	c.USSD.Webhook.Retries = 3
	c.USSD.Webhook.RetryBackoff = "500ms"

	c.USSD.DiameterSH.Enabled = false

	c.NATS.URLs = []string{"nats://nats:4222"}
	c.NATS.ClusterID = "sigma-cluster"
	c.NATS.SubjectPrefix = "sigma.ussd"
	c.NATS.ConsumerGroup = "ussd-workers"

	c.Metrics.Enabled = true
	c.Metrics.Port = 9095

	return c
}

// NewUSSD creates a new USSD gateway
func NewUSSD(config *Config) (*USSD, error) {
	ctx, cancel := context.WithCancel(context.Background())

	ussd := &USSD{
		config:   config,
		ctx:      ctx,
		cancel:   cancel,
		sessions: make(map[string]*USSDSession),
		mapLayer: map3gpp.NewMAPLayer(),
		client:   &http.Client{},
		metrics:  observability.NewRegistry(),
	}

	eventBus, err := bus.Connect(config.NATS.URLs, "sigma-ussd")
	if err != nil {
		return nil, fmt.Errorf("connect to NATS: %w", err)
	}
	ussd.bus = eventBus

	log.Info().Msg("Connected to NATS")
	return ussd, nil
}

// Start starts the USSD gateway
func (u *USSD) Start() error {
	log.Info().Msg("Starting USSD gateway components...")

	if _, err := u.bus.Subscribe(proto.SubjectUSSDsBegin, u.handleUSSDBegin); err != nil {
		return fmt.Errorf("subscribe to begin: %w", err)
	}
	if _, err := u.bus.Subscribe(proto.SubjectUSSDContinue, u.handleUSSDContinue); err != nil {
		return fmt.Errorf("subscribe to continue: %w", err)
	}
	if _, err := u.bus.Subscribe(proto.SubjectUSSDEnd, u.handleUSSDEnd); err != nil {
		return fmt.Errorf("subscribe to end: %w", err)
	}

	if u.config.Metrics.Enabled {
		u.wg.Add(1)
		go func() {
			defer u.wg.Done()
			addr := fmt.Sprintf(":%d", u.config.Metrics.Port)
			if err := observability.NewServer(addr, u.metrics, u.bus.Healthy).Run(u.ctx); err != nil {
				log.Error().Err(err).Msg("Metrics server stopped")
			}
		}()
	}

	u.wg.Add(1)
	go u.sessionCleanupLoop()

	log.Info().Msg("USSD gateway started successfully")
	return nil
}

// Stop stops the USSD gateway
func (u *USSD) Stop() error {
	log.Info().Msg("Stopping USSD gateway...")

	u.cancel()
	u.wg.Wait()
	if u.bus != nil {
		u.bus.Close()
	}

	log.Info().Msg("USSD gateway stopped")
	return nil
}

func (u *USSD) sessionCleanupLoop() {
	defer u.wg.Done()

	ttl, err := time.ParseDuration(u.config.USSD.DialogTTL)
	if err != nil || ttl <= 0 {
		ttl = 180 * time.Second
	}
	ticker := time.NewTicker(ttl / 2)
	defer ticker.Stop()

	for {
		select {
		case <-u.ctx.Done():
			return
		case <-ticker.C:
			u.cleanupExpiredSessions()
		}
	}
}

func (u *USSD) cleanupExpiredSessions() {
	now := time.Now()
	var expired []string

	u.mu.RLock()
	for id, session := range u.sessions {
		if now.After(session.ExpiresAt) {
			expired = append(expired, id)
		}
	}
	u.mu.RUnlock()

	for _, id := range expired {
		u.mu.Lock()
		delete(u.sessions, id)
		u.mu.Unlock()
		log.Debug().Str("session_id", id).Msg("Expired USSD session cleaned up")
	}
}

// NATS Message Handlers

func (u *USSD) handleUSSDBegin(_ context.Context, env *proto.Envelope) {
	var payload USSDMessage
	if err := env.Decode(&payload); err != nil {
		log.Error().Err(err).Msg("Failed to unmarshal USSD begin")
		return
	}
	u.metrics.Inc("sigma_ussd_events_total", map[string]string{"event": "begin"})

	log.Info().
		Str("session_id", payload.SessionID).
		Str("ussd", payload.USSDString).
		Msg("Received USSD Begin")

	dialogTTL, _ := time.ParseDuration(u.config.USSD.DialogTTL)
	if dialogTTL <= 0 {
		dialogTTL = 180 * time.Second
	}
	session := &USSDSession{
		SessionID:  payload.SessionID,
		InvokeID:   payload.InvokeID,
		DialogID:   payload.DialogID,
		MSISDN:     payload.MSISDN,
		IMSI:       payload.IMSI,
		IMEI:       payload.IMEI,
		USSDString: payload.USSDString,
		DCS:        payload.DCS,
		State:      SessionStateActive,
		CreatedAt:  time.Now(),
		ExpiresAt:  time.Now().Add(dialogTTL),
		Metadata:   make(map[string]string),
	}

	u.mu.Lock()
	u.sessions[payload.SessionID] = session
	u.mu.Unlock()

	response, err := u.callWebhook(session, "begin")
	if err != nil {
		log.Error().Err(err).Str("session_id", session.SessionID).Msg("Webhook error")
		u.sendErrorResponse(session, "Service temporarily unavailable")
		return
	}
	u.sendUSSDResponse(session, response)
}

func (u *USSD) handleUSSDContinue(_ context.Context, env *proto.Envelope) {
	var payload USSDMessage
	if err := env.Decode(&payload); err != nil {
		log.Error().Err(err).Msg("Failed to unmarshal USSD continue")
		return
	}
	u.metrics.Inc("sigma_ussd_events_total", map[string]string{"event": "continue"})

	u.mu.RLock()
	session, ok := u.sessions[payload.SessionID]
	u.mu.RUnlock()
	if !ok {
		log.Warn().Str("session_id", payload.SessionID).Msg("Session not found for continue")
		return
	}

	session.USSDString = payload.USSDString
	session.DCS = payload.DCS
	session.Step++
	if ttl, err := time.ParseDuration(u.config.USSD.DialogTTL); err == nil && ttl > 0 {
		session.ExpiresAt = time.Now().Add(ttl)
	}

	log.Info().
		Str("session_id", payload.SessionID).
		Str("ussd", payload.USSDString).
		Int("step", session.Step).
		Msg("Received USSD Continue")

	response, err := u.callWebhook(session, "continue")
	if err != nil {
		log.Error().Err(err).Str("session_id", session.SessionID).Msg("Webhook error")
		u.sendErrorResponse(session, "Service temporarily unavailable")
		return
	}
	u.sendUSSDResponse(session, response)
}

func (u *USSD) handleUSSDEnd(_ context.Context, env *proto.Envelope) {
	var payload USSDMessage
	if err := env.Decode(&payload); err != nil {
		log.Error().Err(err).Msg("Failed to unmarshal USSD end")
		return
	}
	u.metrics.Inc("sigma_ussd_events_total", map[string]string{"event": "end"})

	u.mu.Lock()
	delete(u.sessions, payload.SessionID)
	u.mu.Unlock()

	log.Info().Str("session_id", payload.SessionID).Msg("USSD session ended")
}

// Webhook integration

type USSDMessage struct {
	SessionID  string `json:"session_id"`
	InvokeID   int    `json:"invoke_id"`
	DialogID   string `json:"dialog_id"`
	USSDString string `json:"ussd_string"`
	DCS        byte   `json:"dcs"`
	MSISDN     string `json:"msisdn"`
	IMSI       string `json:"imsi"`
	IMEI       string `json:"imei"`
	Event      string `json:"event"` // begin, continue, end
	Timestamp  string `json:"timestamp"`
}

func (u *USSD) callWebhook(session *USSDSession, event string) (*proto.USSDResponse, error) {
	if strings.TrimSpace(u.config.USSD.Webhook.URL) == "" {
		return nil, fmt.Errorf("ussd webhook url is not configured")
	}

	timeout, err := time.ParseDuration(u.config.USSD.Webhook.Timeout)
	if err != nil || timeout <= 0 {
		timeout = 5 * time.Second
	}
	backoff, err := time.ParseDuration(u.config.USSD.Webhook.RetryBackoff)
	if err != nil || backoff <= 0 {
		backoff = 500 * time.Millisecond
	}

	request := proto.USSDRequest{
		SessionID:  session.SessionID,
		Event:      event,
		USSDString: session.USSDString,
		DCS:        int(session.DCS),
		MSISDN:     session.MSISDN,
		IMSI:       session.IMSI,
		IMEI:       session.IMEI,
		Timestamp:  time.Now().UTC(),
		Metadata:   session.Metadata,
	}

	var lastErr error
	for attempt := 0; attempt <= u.config.USSD.Webhook.Retries; attempt++ {
		ctx, cancel := context.WithTimeout(u.ctx, timeout)
		var response *proto.USSDResponse
		response, lastErr = u.doWebhookRequest(ctx, request)
		cancel()
		if lastErr == nil {
			for k, v := range response.SessionMetadata {
				session.Metadata[k] = v
			}
			u.metrics.Inc("sigma_ussd_webhook_total", map[string]string{"result": "success"})
			return response, nil
		}

		log.Warn().
			Err(lastErr).
			Str("session_id", session.SessionID).
			Int("attempt", attempt+1).
			Msg("Webhook attempt failed")

		if attempt < u.config.USSD.Webhook.Retries {
			select {
			case <-u.ctx.Done():
				return nil, u.ctx.Err()
			case <-time.After(backoff):
			}
		}
	}

	u.metrics.Inc("sigma_ussd_webhook_total", map[string]string{"result": "failure"})
	return nil, lastErr
}

func (u *USSD) doWebhookRequest(ctx context.Context, request proto.USSDRequest) (*proto.USSDResponse, error) {
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, u.config.USSD.Webhook.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := u.client.Do(httpReq)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		return nil, fmt.Errorf("webhook returned %d: %s", resp.StatusCode, strings.TrimSpace(string(message)))
	}

	var response proto.USSDResponse
	if err := json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return nil, fmt.Errorf("decode webhook response: %w", err)
	}
	if response.Action == "" {
		response.Action = "continue"
	}
	if response.DCS == 0 {
		response.DCS = int(request.DCS)
	}
	return &response, nil
}

func (u *USSD) sendUSSDResponse(session *USSDSession, resp *proto.USSDResponse) {
	if _, err := u.mapLayer.EncodeUSSDResponse(session.InvokeID, resp.USSDString, byte(resp.DCS)); err != nil {
		log.Error().Err(err).Msg("Failed to encode USSD response")
		return
	}

	msg := USSDMessage{
		SessionID:  session.SessionID,
		InvokeID:   session.InvokeID,
		DialogID:   session.DialogID,
		USSDString: resp.USSDString,
		DCS:        byte(resp.DCS),
		Event:      "continue",
	}
	if err := u.bus.PublishEnvelope(proto.SubjectSGWContinue, "ussd.continue", "sigma-ussd", msg); err != nil {
		log.Error().Err(err).Msg("Failed to publish USSD response")
		return
	}
	u.metrics.Inc("sigma_ussd_responses_total", map[string]string{"action": resp.Action})

	if resp.Action == "end" {
		u.mu.Lock()
		delete(u.sessions, session.SessionID)
		u.mu.Unlock()
	}
}

func (u *USSD) sendErrorResponse(session *USSDSession, message string) {
	if _, err := u.mapLayer.EncodeUSSDResponse(session.InvokeID, message, 15); err != nil {
		log.Error().Err(err).Msg("Failed to encode error response")
		return
	}

	msg := USSDMessage{
		SessionID:  session.SessionID,
		InvokeID:   session.InvokeID,
		DialogID:   session.DialogID,
		USSDString: message,
		DCS:        15,
		Event:      "end",
	}
	if err := u.bus.PublishEnvelope(proto.SubjectSGWEnd, "ussd.end", "sigma-ussd", msg); err != nil {
		log.Error().Err(err).Msg("Failed to publish error response")
		return
	}
	u.metrics.Inc("sigma_ussd_responses_total", map[string]string{"action": "error"})

	u.mu.Lock()
	delete(u.sessions, session.SessionID)
	u.mu.Unlock()
}
