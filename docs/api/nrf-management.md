# NRF Management API

**Service:** `Nnrf_NFManagement`  
**Reference:** 3GPP TS 29.510  
**Client:** `pkg/sigma-core/sba/nrf`

---

## 1. Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| PUT | `/nnrf-nfm/v1/nf-instances/{nfInstanceId}` | Register or replace an NF |
| PATCH | `/nnrf-nfm/v1/nf-instances/{nfInstanceId}` | Update NF status or services |
| DELETE | `/nnrf-nfm/v1/nf-instances/{nfInstanceId}` | Deregister |
| POST | `/nnrf-nfm/v1/subscriptions` | Subscribe to NF status changes |
| DELETE | `/nnrf-nfm/v1/subscriptions/{subscriptionId}` | Remove a subscription |

## 2. Register

`PUT /nnrf-nfm/v1/nf-instances/smf-1`

```json
{
  "nfInstanceId": "smf-1",
  "nfType": "SMF",
  "nfStatus": "REGISTERED",
  "fqdn": "smf.example.com",
  "ipv4Addresses": ["10.0.1.10"],
  "capacity": 65535,
  "nfServices": [
    {
      "serviceInstanceId": "smf-1-pdusession",
      "serviceName": "nsmf-pdusession",
      "scheme": "http",
      "nfServiceStatus": "REGISTERED",
      "apiPrefix": "/",
      "ipEndPoints": [
        { "ipv4Address": "10.0.1.10", "port": 8000 }
      ]
    }
  ]
}
```

SIGMA generates `nfInstanceId` with `uuid.NewString()` when the configured
value is empty.

The NRF answers `201 Created` on registration and `200 OK` on replacement.
`sigma-5g` treats any 2xx as success.

## 3. Update

`PATCH /nnrf-nfm/v1/nf-instances/smf-1`

```json
{
  "nfStatus": "REGISTERED",
  "nfServices": [
    {
      "serviceInstanceId": "smf-1-pdusession",
      "nfServiceStatus": "REGISTERED"
    }
  ]
}
```

The client sends JSON Patch documents only where the NRF supports them; the
default implementation uses a merge-style object.

## 4. Deregister

`DELETE /nnrf-nfm/v1/nf-instances/smf-1`

Returns `204 No Content`. SIGMA calls this during graceful shutdown.

## 5. Heartbeat

The client repeats the registration `PUT` every `heartbeat_interval`
(default 30s). A failed heartbeat is logged and retried; it does not stop the
data plane.

```mermaid
sequenceDiagram
  participant NF as sigma-5g
  participant NRF
  NF->>NRF: PUT /nf-instances/{id}
  NRF-->>NF: 201 Created
  loop every 30s
    NF->>NRF: PUT /nf-instances/{id}
    NRF-->>NF: 200 OK
  end
  NF->>NRF: DELETE /nf-instances/{id}
  NRF-->>NF: 204 No Content
```

## 6. Subscription

`POST /nnrf-nfm/v1/subscriptions`

```json
{
  "nfStatusNotificationUri": "https://sigma-5g.example.com/nrf/notifications",
  "subscriptionId": "sub-1",
  "reqNfType": "SMF",
  "validityTime": "2026-12-31T23:59:59Z"
}
```

## 7. Error Handling

| Status | Meaning |
|--------|---------|
| 400 | Malformed profile |
| 403 | OAuth2 token missing or insufficient scope |
| 404 | Unknown NF instance |
| 409 | Conflicting NF instance |
| 503 | NRF unavailable |

The client returns the NRF error body in the Go error string.
