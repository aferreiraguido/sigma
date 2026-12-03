# Unit Testing Standard

## 1. Principles

- Every exported function has at least one test or is covered indirectly by a
  protocol round-trip test.
- Tests are deterministic: no wall-clock sleeps longer than necessary, no
  external network.
- Use `httptest` for HTTP dependencies and in-memory stores for state.
- Table-driven tests are preferred for codecs and matchers.

## 2. Layout

```text
pkg/sigma-core/asn1/ber_test.go
pkg/sigma-core/map3gpp/map_test.go
pkg/sigma-core/diameter/gx/gx_test.go
pkg/sigma-core/sba/nrf/nrf_test.go
internal/firewall/firewall_test.go
internal/hlr/hlr_test.go
```

## 3. Commands

```bash
go test ./...
go test -race ./...
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

On Windows PowerShell use `go test ./...` and filter with
`Select-Object -Last 50`.

## 4. Conventions

- Test names: `Test<Thing>_<Behaviour>` or `Test<Thing>` for a suite.
- Use `t.Fatalf` for setup failures, `t.Errorf` for assertions that can
  continue.
- Prefer `t.Cleanup` over `defer` for servers and stores.
- Do not depend on map iteration order.
- For time-sensitive code, inject a clock (`SetClock`).

## 5. Coverage Targets

| Package | Target |
|---------|--------|
| `asn1`, `map3gpp` | 80% |
| `diameter/*` | 75% |
| `sba/json`, `sba/nrf` | 80% |
| `firewall` | 80% |
| `internal/<node>` | 70% |

## 6. Example

```go
func TestEncodeDecodeUSSDString(t *testing.T) {
    layer := NewMAPLayer()
    payload, err := layer.EncodeUSSDRequest(1, "*123#", 15)
    if err != nil {
        t.Fatalf("encode: %v", err)
    }
    arg, err := layer.DecodeUSSDRequest(payload)
    if err != nil {
        t.Fatalf("decode: %v", err)
    }
    if arg.USSDString != "*123#" {
        t.Fatalf("got %q", arg.USSDString)
    }
}
```
