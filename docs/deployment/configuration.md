# Configuration Guide

SIGMA uses one YAML file shared by every node binary. Each binary reads only
its own section plus the shared `nats` and `metrics` blocks.

- Default path: `./config.yaml`
- Override with `-config /path/to/config.yaml`
- Log level: `-log-level debug|info|warn|error`
- Missing file: built-in defaults are used

## 1. Top-Level Layout

```yaml
nats:        { ... }   # shared event bus
metrics:     { ... }   # shared observability listener

sctp:        { ... }   # sigma-sgw
m3ua:        { ... }   # sigma-sgw
diameter:    { ... }   # sigma-sgw Gx/Gy listener
firewall:    { ... }   # sigma-sgw

ussd:        { ... }   # sigma-ussd
hlr:         { ... }   # sigma-hlr
eir:         { ... }   # sigma-eir
smsc:        { ... }   # sigma-smsc
mmsc:        { ... }   # sigma-mmsc
5g:          { ... }   # sigma-5g

cdr:         { ... }   # CDR pipeline
```

## 2. Shared Blocks

### 2.1 NATS

```yaml
nats:
  urls: ["nats://nats:4222"]
  cluster_id: "sigma-cluster"
  subject_prefix: "sigma"
  consumer_group: "sigma-workers"
```

An empty `urls` list falls back to `nats://127.0.0.1:4222`.

### 2.2 Metrics

```yaml
metrics:
  enabled: true
  port: 9090
```

If `addr` is set it wins over `port`. The server exposes `/metrics`,
`/healthz`, `/readyz` and `/healthz/stats`.

## 3. Signaling Gateway

```yaml
sctp:
  local_ip: "0.0.0.0"
  local_port: 2905
  remote_ip: "osmo-stp"
  remote_port: 2905
  opc: 2
  dpc: 1
  multi_homing: ["10.0.0.1", "10.0.0.2"]

m3ua:
  asp_id: "sgw-asp-1"
  routing_context: 100
  heartbeat_interval: "30s"

diameter:
  enabled: true
  local_host: "sigma-sgw.example.com"
  local_realm: "example.com"
  listen_addr: "0.0.0.0:3868"
  tls_enabled: false

firewall:
  rules_file: "/etc/sigma/firewall/rules.yaml"
  default_action: "allow"
  rate_limit:
    enabled: true
    max_per_second: 10000
```

The firewall loads `DefaultRules()` first, then optionally replaces them with
`rules_file`.

## 4. USSD

```yaml
ussd:
  ssn: 147
  dialog_ttl: "180s"
  max_sessions: 100000
  webhook:
    url: "http://backend:8080/ussd"
    timeout: "5s"
    retries: 3
    retry_backoff: "500ms"
```

`webhook.url` is required for session processing. An empty URL makes the first
request fail with `ussd webhook url is not configured`.

## 5. HLR

```yaml
hlr:
  ssn: 6
  auth_secret: "sigma-lab-auth-secret"
  redis:
    addr: "redis:6379"
    db: 2
    key_prefix: "sigma:hlr:"
  api:
    enabled: true
    addr: ":8080"
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3868"
    local_host: "sigma-hlr.example.com"
    local_realm: "example.com"
```

An empty `redis.addr` selects the in-memory store. If Redis is configured but
unreachable at startup, the node logs a warning and uses memory.

## 6. EIR

```yaml
eir:
  ssn: 9
  redis:
    addr: "redis:6379"
    db: 3
    key_prefix: "sigma:eir:"
  api:
    enabled: true
    addr: ":8081"
  diameter:
    enabled: true
    listen_addr: "0.0.0.0:3869"
    local_host: "sigma-eir.example.com"
    local_realm: "example.com"
    cache_ttl: "5m"
```

## 7. SMSC

```yaml
smsc:
  ssn: 8
  journal_size: 100000
  redis:
    addr: "redis:6379"
    db: 1
    key_prefix: "sigma:smsc:"
  smpp:
    enabled: true
    addr: ":2775"
    system_id: "sigma-smsc"
    password: "secret"
    system_type: "SMPP"
    max_sessions: 1000
  api:
    enabled: true
    addr: ":8082"
  hlr_lookup:
    enabled: true
    subject: "sigma.hlr.sri_sm"
    timeout: "2s"
```

`journal_size` controls the in-memory message journal. `hlr_lookup.enabled`
enables SRI-SM lookups before MT forwarding.

## 8. MMSC

```yaml
mmsc:
  mm1:
    enabled: true
    addr: ":8085"
  mm7:
    enabled: true
    addr: ":8086"
    vasp_id: "sigma-mmsc"
    vasp_password: "secret"
  max_message_size: 307200
  media_dir: "/var/lib/sigma/mms"
  preview_base_url: "https://mms.example.com/preview/"
  fallback:
    enabled: true
    sms_subject: "sigma.smsc.mo_forward"
```

An empty `media_dir` selects the in-memory media store. A non-empty value uses
the local filesystem store.

## 9. 5G Gateway

```yaml
5g:
  nrf_url: "https://nrf:8000"
  nf_instance_id: ""
  nf_type: "SMF"
  nf_status: "REGISTERED"
  fqdn: "smf.example.com"
  service_names: ["nsmf-pdusession"]
  scheme: "http"
  heartbeat_interval: "30s"
  discovery_ttl: "5m"
  api:
    enabled: true
    addr: ":8090"
```

An empty `nrf_url` disables outbound SBI calls and leaves the REST API for
local inspection. An empty `nf_instance_id` is generated with a UUID.

## 10. CDR

```yaml
cdr:
  enabled: true
  kafka:
    brokers: ["kafka:9092"]
    topic: "sigma.cdr.raw"
    batch_size: 100
    flush_interval: "1s"
```

The in-process recorder publishes CDRs on the NATS subject `sigma.cdr`. The
Kafka block is reserved for an external bridge.

## 11. Validation

Start each node with `-log-level debug` and check:

```bash
curl -s localhost:9090/healthz
curl -s localhost:9090/metrics | head
```

Configuration errors are fatal at startup; unavailable optional dependencies
(Redis, NATS) degrade gracefully where documented.
