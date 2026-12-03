# Monitoring and Observability

SIGMA exposes structured logs, Prometheus-text metrics, health endpoints and
CDRs.

## 1. Endpoints

Every node with metrics enabled exposes:

| Path | Purpose |
|------|---------|
| `/metrics` | Prometheus text format |
| `/healthz` | Liveness |
| `/readyz` | Readiness |
| `/healthz/stats` | Uptime and metric count |

Default ports:

| Node | Metrics |
|------|---------|
| `sigma-sgw` | 9090 |
| `sigma-hlr` | 9091 |
| `sigma-eir` | 9092 |
| `sigma-smsc` | 9093 |
| `sigma-mmsc` | 9094 |
| `sigma-ussd` | 9095 |
| `sigma-5g` | 9096 |

## 2. Metric Families

| Metric | Type | Labels |
|--------|------|--------|
| `sigma_5g_operations_total` | counter | `operation`, `result` |
| `sigma_5g_registered` | gauge | – |
| `sigma_sgw_gx_requests_total` | counter | `type` |
| `sigma_sgw_gy_requests_total` | counter | `type` |
| `sigma_sgw_ss7_messages_total` | counter | `direction` |
| `sigma_ussd_events_total` | counter | `event` |
| `sigma_ussd_webhook_total` | counter | `result` |
| `sigma_ussd_responses_total` | counter | `action` |

Node-specific counters follow the `sigma_<node>_<subject>_total` convention.

## 3. Prometheus

```yaml
scrape_configs:
  - job_name: sigma
    static_configs:
      - targets:
          - sigma-sgw:9090
          - sigma-hlr:9091
          - sigma-eir:9092
          - sigma-smsc:9093
          - sigma-mmsc:9094
          - sigma-ussd:9095
          - sigma-5g:9096
```

## 4. Logs

Logs are JSON-compatible zerolog output in production and human-readable in
development (`ConsoleWriter`). Recommended fields:

- `level`
- `time`
- `message`
- `session_id`, `imsi`, `msisdn`, `peer` where relevant

Ship logs with Promtail to Loki, or with any stdout collector.

## 5. CDRs

Every significant operation can emit a CDR:

```json
{
  "id": "cdr-1",
  "type": "sms",
  "timestamp": "2026-12-01T10:00:00Z",
  "imsi": "001010000000001",
  "msisdn": "15551234567",
  "operation": "submit_sm",
  "result": "success",
  "metadata": { "message_id": "sms-1" }
}
```

CDRs are published on `sigma.cdr` and stored in the in-memory recorder. Use the
Kafka bridge for long-term retention.

## 6. Alert Ideas

| Alert | Condition |
|-------|-----------|
| NRF registration lost | `sigma_5g_registered == 0` for 2m |
| Gx error spike | rate of `result="failure"` > 5% |
| SMPP queue full | `ESME_RMSGQFUL` responses > 0 |
| Firewall drops | rate of dropped contexts > baseline |
| USSD webhook failures | `sigma_ussd_webhook_total{result="failure"}` > 0 |

## 7. Health Checks

Use `/healthz` for liveness and `/readyz` for readiness. Readiness should
verify critical dependencies:

- NATS connection
- Redis connection (when configured)
- NRF registration (`sigma-5g`)

The default readiness check is the same as the liveness check; override it with
`SetReadyCheck` when a dependency check is available.

## 8. Grafana

Import the dashboard from `deploy/grafana` if present, or build panels from the
metric families above. Suggested rows:

1. Traffic: operations per second by node.
2. Errors: failure ratio by operation.
3. Diameter: Gx/Gy request rates.
4. SS7: inbound messages.
5. Firewall: drops and quarantines.
