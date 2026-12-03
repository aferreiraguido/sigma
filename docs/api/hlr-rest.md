# HLR REST API

**Service:** `sigma-hlr`  
**Default listener:** `:8080`  
**Package:** `internal/hlr`

---

## 1. Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/healthz` | Liveness |
| GET | `/stats` | Subscriber count |
| GET | `/subscribers` | List subscribers |
| POST | `/subscribers` | Create a subscriber |
| GET | `/subscribers/{imsi}` | Read a subscriber |
| PUT | `/subscribers/{imsi}` | Replace a subscriber |
| DELETE | `/subscribers/{imsi}` | Delete a subscriber |
| GET | `/subscribers/{imsi}/location` | Location information |
| GET | `/subscribers/{imsi}/services` | Service profile |
| POST | `/subscribers/{imsi}/auth` | Generate authentication vectors |
| POST | `/subscribers/bulk` | Bulk create or update |

## 2. Subscriber

```json
{
  "imsi": "001010000000001",
  "msisdn": "15551234567",
  "iccid": "89014103211118510720",
  "status": "active",
  "service_profile": "default",
  "current_vlr_gt": "15550000001",
  "current_msc_gt": "15550000002",
  "location_area_id": "0001",
  "cell_id": "00000001",
  "last_location_update": "2026-12-01T10:00:00Z",
  "roaming_allowed": true,
  "roaming_restricted": false,
  "teleservice_list": ["11", "12"],
  "bearer_service_list": ["20"],
  "ss_list": ["21"],
  "odb_data": "none"
}
```

`status` is free-form but `active`, `suspended` and `barred` are used by the
gateway.

## 3. Create

```http
POST /subscribers
Content-Type: application/json
```

Returns `201 Created` with the stored subscriber. `IMSI` and `MSISDN` are
normalized to digits only.

## 4. Read / Update / Delete

```http
GET /subscribers/001010000000001
PUT /subscribers/001010000000001
DELETE /subscribers/001010000000001
```

`PUT` requires the body `imsi` to match the path, or to be empty.

`DELETE` returns `204 No Content`.

## 5. Location

```http
GET /subscribers/001010000000001/location
```

```json
{
  "imsi": "001010000000001",
  "msisdn": "15551234567",
  "vlr_gt": "15550000001",
  "msc_gt": "15550000002",
  "location_area_id": "0001",
  "cell_id": "00000001",
  "updated_at": "2026-12-01T10:00:00Z"
}
```

## 6. Authentication Vectors

```http
POST /subscribers/001010000000001/auth
```

```json
{
  "count": 2,
  "vector_type": "EUTRAN"
}
```

```json
{
  "imsi": "001010000000001",
  "vectors": [
    {
      "type": "EUTRAN",
      "rand": "q83vASNFZ4mrze8BI0VniQ==",
      "xres": "ABEiM0RVZneImaq7zN3u/w==",
      "autn": "qrvM3e7/ABEiM0RVZneImaq7",
      "kasme": "ASNFZ4mrze8BI0VniQEjRWeJ"
    }
  ]
}
```

Vectors use the lab-grade HMAC-SHA256 KDF documented in
`docs/specs/03-vertical-nodes-spec.md`. Production deployments must replace it
with a real Milenage implementation.

## 7. Bulk

```http
POST /subscribers/bulk
Content-Type: application/json
```

Either a bare array or:

```json
{ "subscribers": [ { "imsi": "...", "msisdn": "..." } ] }
```

The result reports created, updated and failed counts:

```json
{
  "created": 10,
  "updated": 2,
  "failed": 0,
  "errors": []
}
```

The limit is 10,000 records per request.

## 8. Errors

| Status | Meaning |
|--------|---------|
| 400 | Invalid JSON or mismatched IMSI |
| 404 | Subscriber not found |
| 405 | Method not allowed |
| 409 | Duplicate subscriber |
| 413 | Bulk limit exceeded |

## 9. NATS

The same service also answers request/reply subjects:

| Subject | Request | Response |
|---------|---------|----------|
| `sigma.hlr.sri_sm` | `SRISMRequest` | `SRISMResponse` |
| `sigma.hlr.send_auth_info` | `AuthInfoRequest` | `AuthInfoResponse` |
| `sigma.hlr.update_location` | `UpdateLocationRequest` | ack |
| `sigma.hlr.insert_subscriber_data` | `Subscriber` | ack |
| `sigma.hlr.cancel_location` | `CancelLocationRequest` | ack |
