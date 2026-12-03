# Load and Performance Testing

## 1. Objectives

- Verify sustained throughput per node.
- Measure p95/p99 latency for request/reply paths.
- Find the saturation point of NATS, Redis and the firewall.
- Confirm graceful degradation under overload.

## 2. Reference Budgets

| Path | Target | Notes |
|------|--------|-------|
| MAP USSD request | < 5 ms p99 | In-process codec |
| Diameter Gx CCR | < 10 ms p99 | Fake PCRF, loopback |
| SMPP submit_sm | 2,000 msg/s | Single SMSC instance |
| HLR REST read | 5,000 req/s | In-memory store |
| NATS request/reply | 10,000 msg/s | Local NATS |
| SBA N11 create | < 30 ms p99 | Fake SMF |

These are lab targets, not production SLAs.

## 3. Tools

- `hey` or `wrk` for HTTP.
- `ghz` for gRPC (not used yet).
- A small Go load generator for NATS and SMPP.
- `vegeta` for mixed scenarios.

Example HTTP load:

```bash
hey -n 100000 -c 100 -m POST \
  -T application/json \
  -d '{"imsi":"001010000000001","status":"active"}' \
  http://localhost:8080/subscribers
```

## 4. Methodology

1. Warm up for 30 seconds.
2. Run 3 iterations of 5 minutes each.
3. Record throughput, p50/p95/p99, error rate, CPU, RSS.
4. Increase concurrency until p99 exceeds the budget or errors exceed 1%.
5. Repeat with Redis enabled and with the firewall enabled.

## 5. What to Watch

| Signal | Meaning |
|--------|---------|
| CPU 100% | Codec or firewall CPU bound |
| Growing RSS | Leaked sessions or journal growth |
| NATS pending | Slow consumer |
| Redis latency | Store saturation |
| Firewall drops | Rate limit too low or attack |

## 6. Results Template

```text
Node:        sigma-smsc
Commit:      <sha>
Config:      lab.yaml
Duration:    5m
Concurrency: 200
Throughput:  1,850 msg/s
p50:         3 ms
p95:         9 ms
p99:         21 ms
Errors:      0.02%
CPU:         62%
RSS:         180 MiB
```

## 7. Tuning Levers

- Increase `journal_size` for SMS bursts.
- Raise firewall `max_per_second` only after reviewing rules.
- Increase NATS `max_payload` for large MMS payloads.
- Use Redis for shared sessions when scaling horizontally.
- Pin SCTP and Diameter pods to dedicated CPUs for jitter-sensitive traffic.
