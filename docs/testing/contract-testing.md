# Contract Testing

## 1. Purpose

Contract tests freeze the wire format between SIGMA and its peers:

- REST APIs consumed by VAS applications.
- NATS subjects used by nodes.
- Diameter command/AVP layout.
- SBA JSON bodies and query parameters.
- SMPP and MM7 message shapes.

## 2. Golden Files

Store representative payloads under `testdata/`:

```text
internal/hlr/testdata/subscriber.json
internal/eir/testdata/equipment.json
pkg/sigma-core/sba/n11/testdata/create_pdu_session.json
pkg/sigma-core/diameter/gx/testdata/ccr.json
```

Tests decode the golden file, run it through the implementation, and compare
the re-encoded result or key fields.

## 3. REST Contracts

For each endpoint, assert:

- status code,
- `Content-Type`,
- required fields,
- error body shape.

Example:

```go
func TestHLRCreateContract(t *testing.T) {
    server := httptest.NewServer(svc.Handler())
    defer server.Close()
    body := `{"imsi":"001010000000001","msisdn":"15551234567","status":"active"}`
    resp, err := http.Post(server.URL+"/subscribers", "application/json", strings.NewReader(body))
    if err != nil {
        t.Fatal(err)
    }
    if resp.StatusCode != http.StatusCreated {
        t.Fatalf("status = %d", resp.StatusCode)
    }
}
```

## 4. NATS Contracts

For each subject, assert the envelope and payload:

```json
{
  "id": "evt-1",
  "type": "sri_sm",
  "source": "sigma-smsc",
  "timestamp": "2026-12-01T10:00:00Z",
  "payload": {
    "msisdn": "15551234567",
    "requester_gt": "15550000002"
  }
}
```

A contract test subscribes, publishes, and validates the decoded payload.

## 5. Diameter Contracts

Assert:

- application id,
- command code,
- mandatory AVPs (`Session-Id`, `Origin-Host`, `Origin-Realm`,
  `Destination-Realm`),
- result code on error answers.

```go
if msg.ApplicationID != gx.AppID || msg.CommandCode != gx.CmdCodeCCR {
    t.Fatalf("unexpected header: %+v", msg)
}
```

## 6. SBA Contracts

Assert paths, query names and JSON field names:

- `/nsmf-pdusession/v1/sm-contexts`
- `/nudm-sdm/v2/{supi}/sm-data`
- `/nudr-dr/v2/subscription-data/{ueId}`
- `/npcf-policyauthorization/v1/app-sessions`
- `/nnssf-nsselection/v2/network-slice-information`
- `target-nf-type`, `service-names`, `snssais`

Field names follow TS 29.571 lowerCamelCase.

## 7. SMPP/MM7 Contracts

- SMPP: PDUs decode to the expected command ids and mandatory fields.
- MM7: SOAP `SubmitReq` parses; Base64 content decodes; response contains
  `MessageID` and `Status`.

## 8. CI

Run contract tests on every pull request:

```bash
go test ./... -run Contract
```

Breaking a golden file requires an explicit spec change and a version bump.
