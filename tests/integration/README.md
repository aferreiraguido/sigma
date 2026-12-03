# SIGMA Integration Tests

This directory contains integration tests that require external dependencies (freeDiameter, Redis, NATS, etc.).

## Running Integration Tests

### Prerequisites

Start the required services using docker-compose:

```bash
docker-compose -f ../../deploy/docker-compose.yml up -d freediameter redis nats
```

This starts:
- **freeDiameter** on ports 3868 (TCP), 3869 (TLS), 5868 (SCTP)
- **Redis** on port 6379
- **NATS** on ports 4222, 8222, 6222

### Run Tests

```bash
# Run all integration tests
go test -tags=integration -v ./tests/integration/...

# Run specific test
go test -tags=integration -v ./tests/integration/... -run TestIMSModeAgainstFreeDiameter
```

### Tests

| Test | Description |
|------|-------------|
| `TestIMSModeAgainstFreeDiameter` | MME → freeDiameter → SIGMA HLR (IMS mode) with SIP-Auth-Data-Item |

### Test Details: IMS Cx Mode

The test validates the IMS Cx flow:
1. SIGMA HLR starts in IMS mode (`ims_mode: true`) on port 3870
2. Test acts as MME, connects to freeDiameter on port 3868
3. Sends MAR (cmd 303) with IMSI
4. freeDiameter routes to HLR
5. HLR responds with MAA containing `SIP-Auth-Data-Item` (AVP 612)
6. Test verifies:
   - `SIP-Authentication-Scheme` = "EAP-AKA"
   - Embedded `Authentication-Info` with EUTRAN vectors

### Configuration

Environment variables (with defaults):

| Variable | Default | Description |
|----------|---------|-------------|
| `REDIS_ADDR` | `localhost:6379` | Redis address |
| `HLR_LISTEN` | `0.0.0.0:3870` | HLR listen address |
| `HLR_HOST` | `sigma-hlr.example.com` | HLR Origin-Host |
| `HLR_REALM` | `example.com` | HLR Origin-Realm |
| `FREEDIAMETER_ADDR` | `localhost:3868` | freeDiameter address |

### Manual Testing

You can also use the standalone test program:

```bash
# With services running
go run tests/integration/ims_cx_test.go
```

Note: The standalone test in `ims_cx_test.go` is an example; the formal test is `ims_cx_integration_test.go` with the `integration` build tag.