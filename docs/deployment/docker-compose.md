# Docker Compose Deployment Specification

**Version:** 1.0.0  
**Status:** Active  
**File:** `deploy/docker-compose.yml`

---

## Overview

This document describes the complete Docker Compose deployment for the SIGMA lab environment, including all signaling protocol simulators, infrastructure services, and observability stack.

---

## Services

### 1. SS7/SIGTRAN Simulator

```yaml
osmo-stp:
  image: osmocom/stp:latest
  container_name: sigma-osmo-stp
  ports:
    - "2905:2905"   # SCTP port for M3UA
    - "4249:4249"   # VTY for configuration
  volumes:
    - ./osmocom/osmo-stp.cfg:/etc/osmocom/osmo-stp.cfg:ro
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "nc", "-z", "localhost", "2905"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** Provides SS7/SIGTRAN STP functionality for testing M3UA/SCCP/TCAP/MAP stacks.

**Configuration:** `deploy/osmocom/osmo-stp.cfg`

**Key Features:**
- Point Code: 1.1.1 (DPC for SGW)
- ASP for sigma-sgw (OPC=2, DPC=1)
- SCCP addresses for SSN 147 (USSD), 8 (SMS), 6 (HLR), 9 (EIR)

---

### 2. Diameter Simulator

```yaml
freediameter:
  image: ghcr.io/freediameter/freediameter:latest
  container_name: sigma-freediameter
  ports:
    - "3868:3868"   # Diameter TCP
    - "3869:3869"   # Diameter TLS
    - "5868:5868"   # Diameter SCTP
  volumes:
    - ./freediameter:/etc/freediameter:ro
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "nc", "-z", "localhost", "3868"]
    interval: 10s
    timeout: 5s
    retries: 5
  command: ["/usr/local/bin/fdctl", "start", "--config", "/etc/freediameter/fd.conf"]
```

**Purpose:** Simulates PCRF, HSS, EIR for Diameter Gx, Gy, Cx, Sh, S13 testing.

**Configuration:** `deploy/freediameter/fd.conf`

**Supported Applications:**
- Base Accounting (RFC 6733)
- Gx - Policy and Charging Control (TS 29.212)
- Gy - Online Charging (TS 32.299)
- Cx/Dx - Authentication (TS 29.272)
- Sh - User Data (TS 29.328)
- S13 - Equipment Identity Check (TS 29.272, package `swm`)

---

### 3. 5G NRF (Network Repository Function)

```yaml
nrf:
  image: open5gs/nrf:latest
  container_name: sigma-nrf
  ports:
    - "8000:8000"   # HTTP/2 for SBI
    - "9091:9091"   # Metrics
  volumes:
    - ./nrf/nrf.yaml:/etc/open5gs/nrf.yaml:ro
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "curl", "-f", "http://localhost:8000/nnrf-nfm/v1/nf-instances"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** 5G NRF for service discovery and NF registration.

**Configuration:** `deploy/nrf/nrf.yaml`

**Features:**
- NF Registration/Deregistration
- NF Discovery with filtering
- Status subscriptions
- OAuth2 token endpoint

---

### 4. Internal Event Bus

```yaml
nats:
  image: nats:2.10-alpine
  container_name: sigma-nats
  ports:
    - "4222:4222"   # Client connections
    - "8222:8222"   # HTTP monitoring
    - "6222:6222"   # Cluster routes
  command: ["-js", "-m", "8222"]
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "nats", "server", "check", "server"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** High-performance messaging backbone for inter-component communication.

**Features:**
- JetStream for persistence
- Subject-based routing
- Consumer groups for load balancing
- HTTP monitoring on :8222

---

### 5. Session Store & Cache

```yaml
redis:
  image: redis:7-alpine
  container_name: sigma-redis
  ports:
    - "6379:6379"
  command: ["redis-server", "--appendonly", "yes", "--maxmemory", "256mb", "--maxmemory-policy", "allkeys-lru"]
  volumes:
    - redis-data:/data
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "redis-cli", "ping"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** Session storage for TCAP dialogs, Diameter sessions, USSD state, rate limiting counters.

**Configuration:**
- AOF persistence enabled
- 256MB max memory
- LRU eviction policy

---

### 6. Persistent Storage

```yaml
postgres:
  image: postgres:16-alpine
  container_name: sigma-postgres
  ports:
    - "5432:5432"
  environment:
    POSTGRES_DB: sigma
    POSTGRES_USER: sigma
    POSTGRES_PASSWORD: sigma
  volumes:
    - postgres-data:/var/lib/postgresql/data
    - ./init-schema.sql:/docker-entrypoint-initdb.d/init-schema.sql:ro
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD-SHELL", "pg_isready -U sigma -d sigma"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** Persistent storage for HLR/EIR subscriber data, CDR records.

**Schema:** `deploy/init-schema.sql`

**Tables:**
- `hlr_subscribers` - Subscriber profiles
- `eir_equipment` - Equipment identity register
- `cdrs` - Call detail records
- `ussd_sessions` - USSD session backup

---

### 7. Object Storage

```yaml
minio:
  image: minio/minio:latest
  container_name: sigma-minio
  ports:
    - "9000:9000"   # API
    - "9001:9001"   # Console
  environment:
    MINIO_ROOT_USER: sigma
    MINIO_ROOT_PASSWORD: sigma123
  command: server /data --console-address ":9001"
  volumes:
    - minio-data:/data
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "curl", "-f", "http://localhost:9000/minio/health/live"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** S3-compatible storage for MMS media files, CDR archives.

**Features:**
- MMS media storage
- Presigned URLs for fallback links
- Web console on :9001

---

### 8. Event Streaming

```yaml
kafka:
  image: confluentinc/cp-kafka:7.5.0
  container_name: sigma-kafka
  ports:
    - "9092:9092"
  environment:
    KAFKA_BROKER_ID: 1
    KAFKA_ZOOKEEPER_CONNECT: zookeeper:2181
    KAFKA_ADVERTISED_LISTENERS: PLAINTEXT://kafka:9092
    KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR: 1
    KAFKA_TRANSACTION_STATE_LOG_MIN_ISR: 1
    KAFKA_TRANSACTION_STATE_LOG_REPLICATION_FACTOR: 1
  volumes:
    - kafka-data:/var/lib/kafka/data
  networks:
    - sigma-net
  depends_on:
    - zookeeper
  healthcheck:
    test: ["CMD", "kafka-broker-api-versions", "--bootstrap-server", "localhost:9092"]
    interval: 10s
    timeout: 10s
    retries: 5

zookeeper:
  image: confluentinc/cp-zookeeper:7.5.0
  container_name: sigma-zookeeper
  ports:
    - "2181:2181"
  environment:
    ZOOKEEPER_CLIENT_PORT: 2181
    ZOOKEEPER_TICK_TIME: 2000
  volumes:
    - zookeeper-data:/var/lib/zookeeper/data
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "nc", "-z", "localhost", "2181"]
    interval: 10s
    timeout: 5s
    retries: 5
```

**Purpose:** Event streaming for CDR pipeline, audit logs, inter-service events.

**Topics:**
- `sigma.cdr.raw` - Raw CDR events
- `sigma.cdr.enriched` - Enriched CDRs
- `sigma.audit` - Audit trail
- `sigma.firewall.logs` - Firewall events

---

### 9. Log Aggregation

```yaml
loki:
  image: grafana/loki:2.9.0
  container_name: sigma-loki
  ports:
    - "3100:3100"
  volumes:
    - ./loki-config.yaml:/etc/loki/local-config.yaml:ro
    - loki-data:/loki
  networks:
    - sigma-net
  healthcheck:
    test: ["CMD", "curl", "-f", "http://localhost:3100/ready"]
    interval: 10s
    timeout: 5s
    retries: 5

promtail:
  image: grafana/promtail:2.9.0
  container_name: sigma-promtail
  volumes:
    - ./promtail-config.yaml:/etc/promtail/config.yml:ro
    - /var/log:/var/log
    - /var/lib/docker/containers:/var/lib/docker/containers:ro
  networks:
    - sigma-net
  depends_on:
    - loki
```

**Purpose:** Centralized log aggregation and querying.

**Configuration:**
- `deploy/loki-config.yaml` - Loki storage config
- `deploy/promtail-config.yaml` - Log collection config

---

### 10. Metrics Collection

```yaml
prometheus:
  image: prom/prometheus:v2.52.0
  container_name: sigma-prometheus
  ports:
    - "9090:9090"
  volumes:
    - ./prometheus.yml:/etc/prometheus/prometheus.yml:ro
    - prometheus-data:/prometheus
  command:
    - '--config.file=/etc/prometheus/prometheus.yml'
    - '--storage.tsdb.path=/prometheus'
    - '--web.enable-lifecycle'
  networks:
    - sigma-net
```

**Purpose:** Metrics collection and storage.

**Configuration:** `deploy/prometheus.yml`

**Scrape Targets:**
- sigma-sgw:9090
- sigma-ussd:9090
- sigma-smsc:9090
- sigma-hlr:9090
- sigma-eir:9090
- sigma-mmsc:9090
- sigma-5g:9090
- nats:8222
- freediameter:9090
- nrf:9091
- kafka:9092
- loki:3100

---

### 11. Visualization

```yaml
grafana:
  image: grafana/grafana:10.3.0
  container_name: sigma-grafana
  ports:
    - "3000:3000"
  environment:
    GF_SECURITY_ADMIN_USER: admin
    GF_SECURITY_ADMIN_PASSWORD: admin
    GF_INSTALL_PLUGINS: grafana-piechart-panel
  volumes:
    - grafana-data:/var/lib/grafana
    - ./grafana-datasources.yml:/etc/grafana/provisioning/datasources/datasources.yml:ro
  networks:
    - sigma-net
  depends_on:
    - prometheus
```

**Purpose:** Dashboards and visualization.

**Access:** http://localhost:3000 (admin/admin)

**Provisioned Data Sources:**
- Prometheus (default)
- Loki

---

## Network

```yaml
networks:
  sigma-net:
    driver: bridge
```

All services communicate over the `sigma-net` bridge network.

---

## Volumes

```yaml
volumes:
  redis-data:
  postgres-data:
  minio-data:
  prometheus-data:
  grafana-data:
  kafka-data:
  zookeeper-data:
  loki-data:
```

Persistent volumes for all stateful services.

---

## Usage Commands

### Start All Services

```bash
# Start everything
make full-lab-up

# Or manually
docker-compose -f deploy/docker-compose.yml up -d
```

### Start Specific Stacks

```bash
# SS7 Lab only
make lab-up

# Diameter Lab
make diameter-lab-up

# 5G SBA Lab
make sba-lab-up
```

### View Logs

```bash
# All services
make docker-logs

# Specific service
docker-compose -f deploy/docker-compose.yml logs -f osmo-stp
docker-compose -f deploy/docker-compose.yml logs -f freediameter
docker-compose -f deploy/docker-compose.yml logs -f nrf
```

### Stop Services

```bash
# Stop all
make docker-down

# Stop with volume cleanup
make docker-down-volumes
```

### Check Status

```bash
make docker-ps
```

---

## Health Checks

All services include health checks. Wait for all to report `healthy`:

```bash
# Check health status
docker-compose -f deploy/docker-compose.yml ps

# Wait for specific service
docker-compose -f deploy/docker-compose.yml exec osmo-stp nc -z localhost 2905
docker-compose -f deploy/docker-compose.yml exec freediameter nc -z localhost 3868
docker-compose -f deploy/docker-compose.yml exec nrf curl -f http://localhost:8000/nnrf-nfm/v1/nf-instances
```

---

## Resource Requirements

### Minimum (Development)

| Resource | Value |
|----------|-------|
| CPU | 4 cores |
| RAM | 8 GB |
| Disk | 20 GB |

### Recommended (Full Lab)

| Resource | Value |
|----------|-------|
| CPU | 8 cores |
| RAM | 16 GB |
| Disk | 50 GB |

---

## Port Summary

| Port | Service | Protocol |
|------|---------|----------|
| 2905 | osmo-stp | SCTP (M3UA) |
| 4249 | osmo-stp | VTY (Telnet) |
| 3868 | freediameter | Diameter TCP |
| 3869 | freediameter | Diameter TLS |
| 5868 | freediameter | Diameter SCTP |
| 8000 | nrf | HTTP/2 (SBI) |
| 9091 | nrf | Metrics |
| 4222 | nats | Client |
| 8222 | nats | HTTP Monitor |
| 6222 | nats | Cluster |
| 6379 | redis | Redis |
| 5432 | postgres | PostgreSQL |
| 9000 | minio | S3 API |
| 9001 | minio | Console |
| 9092 | kafka | Kafka |
| 2181 | zookeeper | ZK Client |
| 3100 | loki | Loki API |
| 9090 | prometheus | Prometheus |
| 3000 | grafana | Grafana UI |

---

## Troubleshooting

### Common Issues

**osmo-stp not starting:**
```bash
# Check config
docker-compose -f deploy/docker-compose.yml logs osmo-stp

# Verify config file exists
ls -la deploy/osmocom/osmo-stp.cfg
```

**freediameter not starting:**
```bash
# Check config
docker-compose -f deploy/docker-compose.yml logs freediameter

# Verify TLS certs exist (if TLS enabled)
ls -la deploy/freediameter/tls/
```

**NRF not healthy:**
```bash
# Check NRF logs
docker-compose -f deploy/docker-compose.yml logs nrf

# Test endpoint manually
curl -k https://localhost:8000/nnrf-nfm/v1/nf-instances
```

**NATS not connecting:**
```bash
# Check NATS logs
docker-compose -f deploy/docker-compose.yml logs nats

# Test connection
docker-compose -f deploy/docker-compose.yml exec nats nats server check server
```

---

## Security Notes

### Development Defaults (NOT for Production)

- Default passwords: `sigma` / `sigma123`
- TLS disabled or self-signed certs
- No authentication on NATS/Redis
- Open network access

### Production Hardening Checklist

- [ ] Change all default passwords
- [ ] Enable TLS for all services
- [ ] Configure proper certificates
- [ ] Enable authentication on NATS/Redis
- [ ] Restrict network access with firewall rules
- [ ] Enable audit logging
- [ ] Configure backup for persistent volumes
- [ ] Set resource limits (CPU/Memory)

---

*End of Docker Compose Deployment Specification*