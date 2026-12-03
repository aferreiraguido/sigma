# Chaos and Resilience Testing

## 1. Goals

Prove that SIGMA degrades predictably when dependencies fail:

- NATS restarts.
- Redis restarts or becomes slow.
- NRF is unreachable.
- Diameter peer disconnects.
- SMPP client drops.
- A webhook times out.
- The firewall quarantine fills.

## 2. Experiment Template

| Field | Value |
|-------|-------|
| Hypothesis | Restarting NATS does not lose in-flight REST requests |
| Blast radius | One node |
| Method | Restart the NATS container |
| Duration | 2 minutes |
| Success | Reconnect within 10s, no panic, errors < 1% |

## 3. Scenarios

### 3.1 NATS restart

```bash
docker restart sigma-nats
```

Expected: clients reconnect with backoff, request/reply fails fast while down,
no goroutine leak.

### 3.2 Redis restart

```bash
docker restart sigma-redis
```

Expected: HLR/EIR fall back only at startup. At runtime, store errors are
returned as `503`; no data corruption.

### 3.3 NRF unavailable

Stop the NRF container and call `POST /n11/pdu-sessions`.

Expected: `503 Service Unavailable` with a clear error; the node stays healthy.

### 3.4 Diameter peer disconnect

Kill the freeDiameter container.

Expected: the peer is removed, a reconnection attempt starts, other peers keep
working, the firewall keeps evaluating.

### 3.5 SMPP abrupt close

Kill the SMPP client mid-submit.

Expected: the session is removed, no goroutine leak, the journal records the
failure.

### 3.6 Webhook timeout

Point `ussd.webhook.url` at a black-hole address.

Expected: retries exhaust, the user receives the error menu, the session is
closed.

### 3.7 Firewall quarantine

Send traffic that matches a quarantine rule.

Expected: subsequent messages from the same key are dropped, honeypot events
are logged, entries expire after the TTL.

## 4. Instrumentation

- `go test -race` on stress tests.
- Goroutine count via `runtime.NumGoroutine()` in a debug endpoint or profile.
- `pprof` for CPU and heap.
- Metrics: error rate, reconnect count, queue depth.

## 5. Pass Criteria

- No panic or deadlock.
- Reconnection within the documented interval.
- Error responses are explicit, not silent drops.
- Resources return to baseline after recovery.
- CDRs record the failure result.

## 6. Post-Mortem Template

```text
Experiment:
Start/End:
Impact:
Observed behaviour:
Expected behaviour:
Root cause:
Follow-up actions:
```
