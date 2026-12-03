package diameter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// RedisStore is a SessionStore backed by Redis. Sessions are stored as JSON
// with a TTL and indexed by peer host for administrative queries.
type RedisStore struct {
	client *redis.Client
	prefix string
	ttl    time.Duration
}

// NewRedisStore creates a Redis-backed session store.
func NewRedisStore(addr, password string, db int, prefix string, ttl time.Duration) *RedisStore {
	if prefix == "" {
		prefix = "sigma:diameter:session:"
	}
	if ttl <= 0 {
		ttl = SessionTTL
	}
	return &RedisStore{
		client: redis.NewClient(&redis.Options{Addr: addr, Password: password, DB: db}),
		prefix: prefix,
		ttl:    ttl,
	}
}

func (r *RedisStore) key(sessionID string) string { return r.prefix + sessionID }

func (r *RedisStore) peerKey(peerHost string) string {
	return r.prefix + "peer:" + peerHost
}

// Ping verifies the Redis connection.
func (r *RedisStore) Ping(ctx context.Context) error { return r.client.Ping(ctx).Err() }

// Put stores a session and its peer index entry.
func (r *RedisStore) Put(ctx context.Context, session *Session) error {
	if session == nil || session.SessionID == "" {
		return errors.New("diameter: invalid session")
	}
	data, err := json.Marshal(session)
	if err != nil {
		return fmt.Errorf("diameter: marshal session: %w", err)
	}
	ttl := r.ttl
	if !session.ExpiresAt.IsZero() {
		if d := time.Until(session.ExpiresAt); d > 0 {
			ttl = d
		}
	}
	pipe := r.client.TxPipeline()
	pipe.Set(ctx, r.key(session.SessionID), data, ttl)
	if session.PeerHost != "" {
		pipe.SAdd(ctx, r.peerKey(session.PeerHost), session.SessionID)
		pipe.Expire(ctx, r.peerKey(session.PeerHost), ttl)
	}
	_, err = pipe.Exec(ctx)
	return err
}

// Get retrieves a session.
func (r *RedisStore) Get(ctx context.Context, sessionID string) (*Session, bool, error) {
	data, err := r.client.Get(ctx, r.key(sessionID)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var session Session
	if err := json.Unmarshal(data, &session); err != nil {
		return nil, false, err
	}
	return &session, true, nil
}

// Delete removes a session and its peer index entry.
func (r *RedisStore) Delete(ctx context.Context, sessionID string) error {
	session, ok, err := r.Get(ctx, sessionID)
	if err != nil {
		return err
	}
	pipe := r.client.TxPipeline()
	pipe.Del(ctx, r.key(sessionID))
	if ok && session.PeerHost != "" {
		pipe.SRem(ctx, r.peerKey(session.PeerHost), sessionID)
	}
	_, err = pipe.Exec(ctx)
	return err
}

// ListByPeer returns all sessions for a peer.
func (r *RedisStore) ListByPeer(ctx context.Context, peerHost string) ([]*Session, error) {
	ids, err := r.client.SMembers(ctx, r.peerKey(peerHost)).Result()
	if err != nil {
		return nil, err
	}
	var out []*Session
	for _, id := range ids {
		session, ok, err := r.Get(ctx, id)
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, session)
		}
	}
	return out, nil
}

// Close closes the Redis client.
func (r *RedisStore) Close() error { return r.client.Close() }
