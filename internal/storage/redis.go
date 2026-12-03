package storage

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/org/sigma/internal/proto"
	"github.com/redis/go-redis/v9"
)

func unavailable(err error) error {
	return fmt.Errorf("%w: %v", ErrUnavailable, err)
}

// RedisSubscribers is a Redis-backed SubscriberStore. JSON documents are kept
// per IMSI with an MSISDN index and a set of all IMSIs.
type RedisSubscribers struct {
	client *redis.Client
	prefix string
}

// NewRedisSubscribers creates a Redis subscriber store. prefix should include
// a trailing colon, e.g. "sigma:hlr:".
func NewRedisSubscribers(client *redis.Client, prefix string) *RedisSubscribers {
	return &RedisSubscribers{client: client, prefix: prefix}
}

func (r *RedisSubscribers) imsiKey(imsi string) string     { return r.prefix + "sub:imsi:" + imsi }
func (r *RedisSubscribers) msisdnKey(msisdn string) string { return r.prefix + "sub:msisdn:" + msisdn }
func (r *RedisSubscribers) indexKey() string               { return r.prefix + "sub:index" }

// Create stores a new subscriber.
func (r *RedisSubscribers) Create(ctx context.Context, subscriber *proto.Subscriber) error {
	if err := normalizeSubscriber(subscriber); err != nil {
		return err
	}
	exists, err := r.client.Exists(ctx, r.imsiKey(subscriber.IMSI)).Result()
	if err != nil {
		return unavailable(err)
	}
	if exists > 0 {
		return ErrConflict
	}
	if owner, err := r.client.Get(ctx, r.msisdnKey(subscriber.MSISDN)).Result(); err == nil && owner != subscriber.IMSI {
		return ErrConflict
	} else if err != nil && !errors.Is(err, redis.Nil) {
		return unavailable(err)
	}
	data, err := jsonMarshal(subscriber)
	if err != nil {
		return err
	}
	pipe := r.client.TxPipeline()
	pipe.Set(ctx, r.imsiKey(subscriber.IMSI), data, 0)
	pipe.Set(ctx, r.msisdnKey(subscriber.MSISDN), subscriber.IMSI, 0)
	pipe.SAdd(ctx, r.indexKey(), subscriber.IMSI)
	if _, err := pipe.Exec(ctx); err != nil {
		return unavailable(err)
	}
	return nil
}

// Get loads a subscriber by IMSI.
func (r *RedisSubscribers) Get(ctx context.Context, imsi string) (*proto.Subscriber, error) {
	data, err := r.client.Get(ctx, r.imsiKey(imsi)).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, unavailable(err)
	}
	var sub proto.Subscriber
	if err := jsonUnmarshal(data, &sub); err != nil {
		return nil, err
	}
	return &sub, nil
}

// GetByMSISDN loads a subscriber by MSISDN.
func (r *RedisSubscribers) GetByMSISDN(ctx context.Context, msisdn string) (*proto.Subscriber, error) {
	imsi, err := r.client.Get(ctx, r.msisdnKey(NormalizeMSISDN(msisdn))).Result()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, unavailable(err)
	}
	return r.Get(ctx, imsi)
}

// Update replaces an existing subscriber.
func (r *RedisSubscribers) Update(ctx context.Context, subscriber *proto.Subscriber) error {
	if err := normalizeSubscriber(subscriber); err != nil {
		return err
	}
	old, err := r.Get(ctx, subscriber.IMSI)
	if err != nil {
		return err
	}
	if owner, err := r.client.Get(ctx, r.msisdnKey(subscriber.MSISDN)).Result(); err == nil && owner != subscriber.IMSI {
		return ErrConflict
	} else if err != nil && !errors.Is(err, redis.Nil) {
		return unavailable(err)
	}
	data, err := jsonMarshal(subscriber)
	if err != nil {
		return err
	}
	pipe := r.client.TxPipeline()
	pipe.Set(ctx, r.imsiKey(subscriber.IMSI), data, 0)
	pipe.Set(ctx, r.msisdnKey(subscriber.MSISDN), subscriber.IMSI, 0)
	if old.MSISDN != subscriber.MSISDN {
		pipe.Del(ctx, r.msisdnKey(old.MSISDN))
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return unavailable(err)
	}
	return nil
}

// Delete removes a subscriber and its indexes.
func (r *RedisSubscribers) Delete(ctx context.Context, imsi string) error {
	old, err := r.Get(ctx, imsi)
	if err != nil {
		return err
	}
	pipe := r.client.TxPipeline()
	pipe.Del(ctx, r.imsiKey(imsi))
	pipe.Del(ctx, r.msisdnKey(old.MSISDN))
	pipe.SRem(ctx, r.indexKey(), imsi)
	if _, err := pipe.Exec(ctx); err != nil {
		return unavailable(err)
	}
	return nil
}

// List returns all subscribers sorted by IMSI.
func (r *RedisSubscribers) List(ctx context.Context) ([]*proto.Subscriber, error) {
	imsis, err := r.client.SMembers(ctx, r.indexKey()).Result()
	if err != nil {
		return nil, unavailable(err)
	}
	sort.Strings(imsis)
	out := make([]*proto.Subscriber, 0, len(imsis))
	for _, imsi := range imsis {
		sub, err := r.Get(ctx, imsi)
		if errors.Is(err, ErrNotFound) {
			// Reconcile a stale index entry.
			_ = r.client.SRem(ctx, r.indexKey(), imsi).Err()
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, nil
}

// Count returns the number of subscribers.
func (r *RedisSubscribers) Count(ctx context.Context) (int, error) {
	n, err := r.client.SCard(ctx, r.indexKey()).Result()
	if err != nil {
		return 0, unavailable(err)
	}
	return int(n), nil
}

// RedisEquipment is a Redis-backed EquipmentStore.
type RedisEquipment struct {
	client *redis.Client
	prefix string
}

// NewRedisEquipment creates a Redis equipment store.
func NewRedisEquipment(client *redis.Client, prefix string) *RedisEquipment {
	return &RedisEquipment{client: client, prefix: prefix}
}

func (r *RedisEquipment) itemKey(imei string) string { return r.prefix + "eq:imei:" + imei }
func (r *RedisEquipment) indexKey() string           { return r.prefix + "eq:index" }

// Create stores new equipment.
func (r *RedisEquipment) Create(ctx context.Context, equipment *Equipment) error {
	if err := normalizeEquipment(equipment); err != nil {
		return err
	}
	exists, err := r.client.Exists(ctx, r.itemKey(equipment.IMEI)).Result()
	if err != nil {
		return unavailable(err)
	}
	if exists > 0 {
		return ErrConflict
	}
	data, err := jsonMarshal(equipment)
	if err != nil {
		return err
	}
	pipe := r.client.TxPipeline()
	pipe.Set(ctx, r.itemKey(equipment.IMEI), data, 0)
	pipe.SAdd(ctx, r.indexKey(), equipment.IMEI)
	if _, err := pipe.Exec(ctx); err != nil {
		return unavailable(err)
	}
	return nil
}

// Get loads equipment by IMEI.
func (r *RedisEquipment) Get(ctx context.Context, imei string) (*Equipment, error) {
	data, err := r.client.Get(ctx, r.itemKey(NormalizeIMEI(imei))).Bytes()
	if errors.Is(err, redis.Nil) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, unavailable(err)
	}
	var e Equipment
	if err := jsonUnmarshal(data, &e); err != nil {
		return nil, err
	}
	return &e, nil
}

// Update replaces equipment.
func (r *RedisEquipment) Update(ctx context.Context, equipment *Equipment) error {
	if err := normalizeEquipment(equipment); err != nil {
		return err
	}
	old, err := r.Get(ctx, equipment.IMEI)
	if err != nil {
		return err
	}
	equipment.CreatedAt = old.CreatedAt
	data, err := jsonMarshal(equipment)
	if err != nil {
		return err
	}
	if err := r.client.Set(ctx, r.itemKey(equipment.IMEI), data, 0).Err(); err != nil {
		return unavailable(err)
	}
	return nil
}

// Delete removes equipment.
func (r *RedisEquipment) Delete(ctx context.Context, imei string) error {
	imei = NormalizeIMEI(imei)
	exists, err := r.client.Exists(ctx, r.itemKey(imei)).Result()
	if err != nil {
		return unavailable(err)
	}
	if exists == 0 {
		return ErrNotFound
	}
	pipe := r.client.TxPipeline()
	pipe.Del(ctx, r.itemKey(imei))
	pipe.SRem(ctx, r.indexKey(), imei)
	if _, err := pipe.Exec(ctx); err != nil {
		return unavailable(err)
	}
	return nil
}

// List returns all equipment sorted by IMEI.
func (r *RedisEquipment) List(ctx context.Context) ([]*Equipment, error) {
	imeis, err := r.client.SMembers(ctx, r.indexKey()).Result()
	if err != nil {
		return nil, unavailable(err)
	}
	sort.Strings(imeis)
	out := make([]*Equipment, 0, len(imeis))
	for _, imei := range imeis {
		e, err := r.Get(ctx, imei)
		if errors.Is(err, ErrNotFound) {
			_ = r.client.SRem(ctx, r.indexKey(), imei).Err()
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// Count returns the number of equipment records.
func (r *RedisEquipment) Count(ctx context.Context) (int, error) {
	n, err := r.client.SCard(ctx, r.indexKey()).Result()
	if err != nil {
		return 0, unavailable(err)
	}
	return int(n), nil
}

// BulkUpsert writes equipment records in a single pipeline.
func (r *RedisEquipment) BulkUpsert(ctx context.Context, equipment []*Equipment) (int, int, error) {
	inserted, updated := 0, 0
	pipe := r.client.TxPipeline()
	for _, e := range equipment {
		if e == nil {
			continue
		}
		if err := normalizeEquipment(e); err != nil {
			return inserted, updated, err
		}
		exists, err := r.client.Exists(ctx, r.itemKey(e.IMEI)).Result()
		if err != nil {
			return inserted, updated, unavailable(err)
		}
		if exists > 0 {
			old, err := r.Get(ctx, e.IMEI)
			if err == nil {
				e.CreatedAt = old.CreatedAt
			}
			updated++
		} else {
			inserted++
		}
		data, err := jsonMarshal(e)
		if err != nil {
			return inserted, updated, err
		}
		pipe.Set(ctx, r.itemKey(e.IMEI), data, 0)
		pipe.SAdd(ctx, r.indexKey(), e.IMEI)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return inserted, updated, unavailable(err)
	}
	return inserted, updated, nil
}
