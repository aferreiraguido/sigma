// Package config provides the shared configuration blocks used by SIGMA
// nodes and a small YAML loader.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// NATS is the internal event bus configuration.
type NATS struct {
	URLs          []string `yaml:"urls"`
	SubjectPrefix string   `yaml:"subject_prefix"`
	ConsumerGroup string   `yaml:"consumer_group"`
	ClusterID     string   `yaml:"cluster_id"`
}

// Redis is a Redis connection block.
type Redis struct {
	Addr      string `yaml:"addr"`
	Password  string `yaml:"password"`
	DB        int    `yaml:"db"`
	KeyPrefix string `yaml:"key_prefix"`
}

// Metrics is the observability block.
type Metrics struct {
	Enabled bool   `yaml:"enabled"`
	Port    int    `yaml:"port"`
	Addr    string `yaml:"addr"`
	Path    string `yaml:"path"`
}

// API is a REST listener block.
type API struct {
	Enabled bool   `yaml:"enabled"`
	Addr    string `yaml:"addr"`
}

// DiameterPeer is a Diameter application connection block.
type DiameterPeer struct {
	Enabled    bool   `yaml:"enabled"`
	PeerHost   string `yaml:"peer_host"`
	PeerRealm  string `yaml:"peer_realm"`
	AppID      uint32 `yaml:"app_id"`
	LocalHost  string `yaml:"local_host"`
	LocalRealm string `yaml:"local_realm"`
	ListenAddr string `yaml:"listen_addr"`
}

// SMPP is an SMPP connection block.
type SMPP struct {
	Enabled    bool   `yaml:"enabled"`
	Host       string `yaml:"host"`
	Port       int    `yaml:"port"`
	SystemID   string `yaml:"system_id"`
	Password   string `yaml:"password"`
	SystemType string `yaml:"system_type"`
	Throughput int    `yaml:"throughput"`
}

// Load reads a YAML file into out. A missing file is not an error; defaults
// already set on out are preserved.
func Load(path string, out interface{}) error {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if err := yaml.Unmarshal(data, out); err != nil {
		return fmt.Errorf("config: parse %s: %w", path, err)
	}
	return nil
}

// URLs returns the NATS URLs or the lab default.
func (n NATS) URLsOrDefault() []string {
	if len(n.URLs) == 0 {
		return []string{"nats://127.0.0.1:4222"}
	}
	return n.URLs
}

// JoinURLs renders the URL list for the NATS client.
func (n NATS) JoinURLs() string {
	return strings.Join(n.URLsOrDefault(), ",")
}

// MetricsAddr returns the listen address for metrics.
func (m Metrics) AddrOrDefault() string {
	if m.Addr != "" {
		return m.Addr
	}
	if m.Port == 0 {
		m.Port = 9090
	}
	return fmt.Sprintf("0.0.0.0:%d", m.Port)
}

// APIAddr returns the REST listen address.
func (a API) AddrOrDefault(def string) string {
	if a.Addr != "" {
		return a.Addr
	}
	return def
}

// Duration parses a duration string with a fallback.
func Duration(value string, def time.Duration) time.Duration {
	if value == "" {
		return def
	}
	parsed, err := time.ParseDuration(value)
	if err != nil {
		return def
	}
	return parsed
}
