// Package bus is a thin, typed wrapper around the NATS core client used by
// SIGMA nodes.
package bus

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/org/sigma/internal/proto"
	"github.com/rs/zerolog/log"
)

// Bus wraps a NATS connection.
type Bus struct {
	conn   *nats.Conn
	name   string
	mu     sync.RWMutex
	subs   []*nats.Subscription
	closed bool
}

// Connect opens a NATS connection with sensible reconnection defaults.
func Connect(urls []string, name string) (*Bus, error) {
	if len(urls) == 0 {
		urls = []string{nats.DefaultURL}
	}
	opts := []nats.Option{
		nats.Name(name),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(2 * time.Second),
		nats.Timeout(5 * time.Second),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			log.Warn().Err(err).Str("bus", name).Msg("NATS disconnected")
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			log.Info().Str("url", nc.ConnectedUrl()).Str("bus", name).Msg("NATS reconnected")
		}),
		nats.ErrorHandler(func(_ *nats.Conn, sub *nats.Subscription, err error) {
			subject := ""
			if sub != nil {
				subject = sub.Subject
			}
			log.Error().Err(err).Str("subject", subject).Msg("NATS async error")
		}),
	}
	conn, err := nats.Connect(joinURLs(urls), opts...)
	if err != nil {
		return nil, fmt.Errorf("nats connect: %w", err)
	}
	return &Bus{conn: conn, name: name}, nil
}

func joinURLs(urls []string) string {
	out := ""
	for i, u := range urls {
		if i > 0 {
			out += ","
		}
		out += u
	}
	return out
}

// Conn exposes the underlying connection.
func (b *Bus) Conn() *nats.Conn { return b.conn }

// Healthy reports whether the connection is currently established.
func (b *Bus) Healthy() error {
	if b.conn == nil {
		return fmt.Errorf("nats: no connection")
	}
	if !b.conn.IsConnected() {
		return fmt.Errorf("nats: not connected")
	}
	return nil
}

// Publish marshals v as JSON and publishes it.
func (b *Bus) Publish(subject string, v interface{}) error {
	data, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("nats: marshal %s: %w", subject, err)
	}
	return b.PublishRaw(subject, data)
}

// PublishRaw publishes pre-encoded bytes.
func (b *Bus) PublishRaw(subject string, data []byte) error {
	if err := b.conn.Publish(subject, data); err != nil {
		return fmt.Errorf("nats: publish %s: %w", subject, err)
	}
	return nil
}

// PublishEnvelope wraps a payload in the SIGMA event envelope.
func (b *Bus) PublishEnvelope(subject, eventType, source string, payload interface{}) error {
	env, err := proto.NewEnvelope(eventType, source, payload)
	if err != nil {
		return err
	}
	return b.Publish(subject, env)
}

// Handler receives a decoded envelope.
type Handler func(context.Context, *proto.Envelope)

// Subscribe registers a core NATS subscription.
func (b *Bus) Subscribe(subject string, handler Handler) (*nats.Subscription, error) {
	sub, err := b.conn.Subscribe(subject, func(msg *nats.Msg) {
		env := decodeEnvelope(msg.Data)
		handler(context.Background(), env)
	})
	if err != nil {
		return nil, fmt.Errorf("nats: subscribe %s: %w", subject, err)
	}
	b.track(sub)
	return sub, nil
}

// QueueSubscribe registers a queue-group subscription.
func (b *Bus) QueueSubscribe(subject, queue string, handler Handler) (*nats.Subscription, error) {
	sub, err := b.conn.QueueSubscribe(subject, queue, func(msg *nats.Msg) {
		env := decodeEnvelope(msg.Data)
		handler(context.Background(), env)
	})
	if err != nil {
		return nil, fmt.Errorf("nats: queue subscribe %s: %w", subject, err)
	}
	b.track(sub)
	return sub, nil
}

// SubscribeRequest handles requests and returns a JSON response.
func (b *Bus) SubscribeRequest(subject string, handler func(context.Context, *proto.Envelope) (interface{}, error)) (*nats.Subscription, error) {
	sub, err := b.conn.Subscribe(subject, func(msg *nats.Msg) {
		env := decodeEnvelope(msg.Data)
		response, err := handler(context.Background(), env)
		if err != nil {
			response = map[string]string{"error": err.Error()}
		}
		data, err := json.Marshal(response)
		if err != nil {
			data = []byte(`{"error":"failed to encode response"}`)
		}
		if msg.Reply != "" {
			if err := msg.Respond(data); err != nil {
				log.Error().Err(err).Str("subject", subject).Msg("NATS respond failed")
			}
		}
	})
	if err != nil {
		return nil, fmt.Errorf("nats: subscribe request %s: %w", subject, err)
	}
	b.track(sub)
	return sub, nil
}

// Request sends a request and returns the raw response.
func (b *Bus) Request(ctx context.Context, subject string, v interface{}, timeout time.Duration) ([]byte, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return nil, fmt.Errorf("nats: marshal request: %w", err)
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	msg, err := b.conn.RequestWithContext(ctx, subject, data)
	if err != nil {
		return nil, fmt.Errorf("nats: request %s: %w", subject, err)
	}
	return msg.Data, nil
}

// RequestJSON sends a request and decodes the response into out.
func (b *Bus) RequestJSON(ctx context.Context, subject string, v, out interface{}, timeout time.Duration) error {
	data, err := b.Request(ctx, subject, v, timeout)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("nats: decode response from %s: %w", subject, err)
	}
	return nil
}

func (b *Bus) track(sub *nats.Subscription) {
	b.mu.Lock()
	b.subs = append(b.subs, sub)
	b.mu.Unlock()
}

// Close drains subscriptions and closes the connection.
func (b *Bus) Close() {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.closed = true
	subs := b.subs
	b.subs = nil
	b.mu.Unlock()

	for _, sub := range subs {
		_ = sub.Drain()
	}
	if b.conn != nil {
		b.conn.Close()
	}
}

func decodeEnvelope(data []byte) *proto.Envelope {
	var env proto.Envelope
	if err := json.Unmarshal(data, &env); err == nil && (env.Type != "" || env.Payload != nil) {
		return &env
	}
	return &proto.Envelope{
		Type:      "raw",
		Timestamp: time.Now().UTC(),
		Payload:   append(json.RawMessage(nil), data...),
	}
}
