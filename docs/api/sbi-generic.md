# Generic SBI Client

**Package:** `pkg/sigma-core/sba/sbi`  
**Reference:** 3GPP TS 29.500, TS 29.501

---

## 1. Purpose

The SBI client is the shared HTTP/2 JSON transport used by every 5G service
client. It handles:

- base URL selection,
- JSON encoding and decoding,
- problem-details error mapping,
- OAuth2 bearer tokens,
- request tracing headers.

## 2. Configuration

```go
client, err := sbi.NewClient(&sbi.Config{
    BaseURL: "https://smf.example.com:8000",
    Timeout: 30 * time.Second,
    TLS: &tls.Config{MinVersion: tls.VersionTLS12},
    Auth: tokenManager, // optional
})
```

## 3. Methods

| Method | Signature | Notes |
|--------|-----------|-------|
| GET | `GetJSON(ctx, path, query, out) error` | `query` may be `nil` |
| POST | `PostJSON(ctx, path, body, out) error` | `out` may be `nil` |
| PUT | `PutJSON(ctx, path, body, out) error` | |
| PATCH | `PatchJSON(ctx, path, body, out) error` | JSON Patch or merge |
| DELETE | `DeleteJSON(ctx, path) error` | |
| Generic | `Request(ctx, method, path, query, body, out) error` | |

`path` is always relative to `BaseURL` and must start with `/`.

## 4. Request Headers

| Header | Value |
|--------|-------|
| `Content-Type` | `application/json` |
| `Accept` | `application/json` |
| `Authorization` | `Bearer <token>` when Auth is set |
| `X-Request-ID` | Random UUID per request |
| `User-Agent` | `sigma-sbi/1.0` |

## 5. Error Mapping

Non-2xx responses are decoded as a problem details object:

```json
{
  "status": 404,
  "cause": "NF_NOT_FOUND",
  "detail": "no SMF available for the requested slice"
}
```

The returned Go error includes `status`, `cause` and `detail`. Callers may use
`errors.As` with `*sbi.ProblemDetails`.

## 6. OAuth2

When `Auth` is set, the client obtains an access token from the configured token
endpoint and attaches it to every request. Tokens are refreshed 30 seconds
before expiry.

```mermaid
sequenceDiagram
  participant C as SBI client
  participant T as Token endpoint
  participant S as NF
  C->>T: POST /oauth2/token
  T-->>C: access_token
  C->>S: GET /nnrf-disc/...
  S-->>C: 200 OK
```

## 7. Timeouts and Retries

- Default request timeout: 30 seconds.
- GET requests are retried once on connection reset.
- POST/PUT/PATCH/DELETE are never retried automatically.
- Callers may pass a context with a shorter deadline.

## 8. Acceptance Criteria

- [x] JSON round-trip for all methods.
- [x] Problem details mapped to Go errors.
- [x] Bearer token attached when configured.
- [x] Request ID generated per call.
- [x] Unit tests use `httptest` servers.
