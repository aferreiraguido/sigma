package http2

import (
	"context"
	"crypto/tls"
	"net"
	"net/http"
	"time"

	"github.com/org/sigma/pkg/sigma-core/sba/oauth2"
	"golang.org/x/net/http2"
)

// ClientConfig holds HTTP/2 client configuration
type ClientConfig struct {
	// TLS Configuration
	TLSConfig *tls.Config

	// Timeouts
	ConnectTimeout        time.Duration
	RequestTimeout        time.Duration
	IdleConnTimeout       time.Duration
	ResponseHeaderTimeout time.Duration

	// Connection pooling
	MaxConnsPerHost     int
	MaxIdleConns        int
	MaxIdleConnsPerHost int

	// OAuth2 Configuration
	OAuth2Config *oauth2.ClientCredentialsConfig
}

// DefaultClientConfig returns default HTTP/2 client configuration
func DefaultClientConfig() *ClientConfig {
	return &ClientConfig{
		ConnectTimeout:        10 * time.Second,
		RequestTimeout:        30 * time.Second,
		IdleConnTimeout:       90 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxConnsPerHost:       100,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   10,
	}
}

// NewClient creates a new HTTP/2 client with the given configuration
func NewClient(config *ClientConfig) *http.Client {
	if config == nil {
		config = DefaultClientConfig()
	}

	var transport http.RoundTripper

	if config.TLSConfig != nil {
		// HTTPS with HTTP/2
		transport = &http.Transport{
			TLSClientConfig:     config.TLSConfig,
			DialContext:         dialContext(config.ConnectTimeout),
			MaxConnsPerHost:     config.MaxConnsPerHost,
			MaxIdleConns:        config.MaxIdleConns,
			MaxIdleConnsPerHost: config.MaxIdleConnsPerHost,
			IdleConnTimeout:     config.IdleConnTimeout,
			ForceAttemptHTTP2:   true,
		}
	} else {
		// Cleartext HTTP/2 (h2c)
		transport = &http.Transport{
			DialContext:         dialContext(config.ConnectTimeout),
			MaxConnsPerHost:     config.MaxConnsPerHost,
			MaxIdleConns:        config.MaxIdleConns,
			MaxIdleConnsPerHost: config.MaxIdleConnsPerHost,
			IdleConnTimeout:     config.IdleConnTimeout,
			ForceAttemptHTTP2:   true,
		}
	}

	// Configure HTTP/2 settings
	http2.ConfigureTransport(transport.(*http.Transport))

	client := &http.Client{
		Transport: transport,
		Timeout:   config.RequestTimeout,
	}

	return client
}

// dialContext returns a dialer with timeout
func dialContext(timeout time.Duration) func(context.Context, string, string) (net.Conn, error) {
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		dialer := &net.Dialer{
			Timeout: timeout,
		}
		return dialer.DialContext(ctx, network, addr)
	}
}
