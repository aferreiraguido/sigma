# Integration Testing

Integration tests exercise a node against fake peers and the real internal bus.

## 1. Scenarios

| Scenario | Components | Assertion |
|----------|------------|-----------|
| HLR SRI-SM | SMSC → NATS → HLR | Response contains IMSI and MSC GT |
| HLR auth | HLR REST → store | Vectors have expected lengths |
| EIR check | EIR REST / S13 | Black IMEI returns status 2 |
| SMS submit | SMPP client → SMSC → fake HLR/SGW | DLR reaches client |
| MMS submit | MM1 HTTP → MMSC → media store | Preview URL returned |
| USSD menu | NATS begin → USSD → webhook | Response published on `sigma.sgw.continue` |
| 5G discovery | fake NRF + fake SMF | PDU session created |
| Firewall | Diameter request → engine | Drop action blocks dispatch |

## 2. Fakes

- **NRF**: `httptest.Server` serving `/nnrf-nfm` and `/nnrf-disc`.
- **SMF**: serves `/nsmf-pdusession/v1/sm-contexts`.
- **HLR**: in-memory `storage.SubscriberStore` plus `hlr.NewService`.
- **SGW**: captures published NATS messages instead of sending SS7.
- **Webhook**: `httptest.Server` returning a static menu.

## 3. NATS

Start a local NATS server:

```bash
docker run -p 4222:4222 nats:2.10 -js -m 8222
```

Or use `deploy/docker-compose.yml` (`docker compose up -d nats`).

## 4. Command

```bash
# All tests, including integration-tagged files
go test -tags=integration ./...

# A single scenario
go test -tags=integration ./internal/smsc -run TestSMSSubmit
```

## 5. Assertions

- Use request/reply with a short timeout (2–5 seconds).
- Assert on payload fields, not log lines.
- Always close servers and bus connections with `t.Cleanup`.

## 6. Example

```go
func TestHLRSRIShortMessage(t *testing.T) {
    store := storage.NewMemorySubscribers()
    store.Create(context.Background(), &proto.Subscriber{
        IMSI: "001010000000001", MSISDN: "15551234567",
        CurrentMSCGT: "15550000002", Status: "active",
    })
    svc := hlr.NewService(store, []byte("secret"), nil, nil)
    resp, err := svc.SRIShortMessage(context.Background(), &proto.SRISMRequest{
        MSISDN: "15551234567",
    })
    if err != nil {
        t.Fatal(err)
    }
    if resp.IMSI != "001010000000001" {
        t.Fatalf("imsi = %q", resp.IMSI)
    }
}
```

## 7. Failure Diagnosis

| Symptom | Check |
|---------|-------|
| Timeout on request | Subject name and responder registration |
| `no responders` | Node not started or subject typo |
| 502 from SBA | Fake NRF returned no instances |
| Empty DLR | `registered_delivery` not set |
| Firewall drop | Rules file or default action |
