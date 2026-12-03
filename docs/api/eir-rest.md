# EIR REST API

**Service:** `sigma-eir`  
**Default listener:** `:8081`  
**Package:** `internal/eir`

---

## 1. Endpoints

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/healthz` | Liveness |
| GET | `/stats` | Equipment count |
| GET | `/equipment` | List equipment |
| POST | `/equipment` | Create an entry |
| GET | `/equipment/{imei}` | Read an entry |
| PUT | `/equipment/{imei}` | Replace an entry |
| DELETE | `/equipment/{imei}` | Delete an entry |
| POST | `/equipment/check` | Check an IMEI |
| POST | `/equipment/bulk` | Bulk import (JSON or CSV) |
| GET | `/equipment/export` | Export as JSON or CSV |

## 2. Equipment

```json
{
  "imei": "356938035643809",
  "imei_sv": "3569380356438091",
  "status": "black",
  "tac": "35693803",
  "manufacturer": "Example",
  "model": "X1",
  "device_type": "smartphone",
  "list_reason": "stolen",
  "reported_by": "operator-1",
  "reported_at": "2026-12-01T10:00:00Z"
}
```

Status values:

| Value | List | MAP/S13 status |
|-------|------|----------------|
| `white` | Allowed | 0 |
| `grey` | Monitor | 1 |
| `black` | Barred | 2 |

`gray`, `greylist` and `graylist` are accepted aliases for grey. `blacklist`
is accepted for black.

## 3. Check

```http
POST /equipment/check
Content-Type: application/json
```

```json
{ "imei": "356938035643809" }
```

```json
{
  "imei": "356938035643809",
  "status": "black",
  "status_value": 2,
  "tac": "35693803",
  "manufacturer": "Example",
  "model": "X1",
  "device_type": "smartphone",
  "reason": "stolen"
}
```

Unknown IMEIs are reported as `white` with status value `0`.

## 4. Bulk Import

### JSON

```http
POST /equipment/bulk
Content-Type: application/json
```

A bare array or `{ "equipment": [...] }`.

### CSV

```http
POST /equipment/bulk
Content-Type: text/csv
```

```csv
imei,status,manufacturer,model
356938035643809,black,Example,X1
356938035643810,white,Example,X2
```

The first row is a header. Missing optional fields are left empty.

## 5. Export

```http
GET /equipment/export?format=csv
GET /equipment/export?format=json
```

`json` is the default. The response is streamed with the appropriate content
type.

## 6. Errors

| Status | Meaning |
|--------|---------|
| 400 | Invalid JSON, CSV or IMEI |
| 404 | Equipment not found |
| 405 | Method not allowed |
| 409 | Duplicate IMEI |

## 7. NATS and Diameter

| Interface | Subject / application | Purpose |
|-----------|-----------------------|---------|
| NATS request | `sigma.eir.check_imei` | `EquipmentCheckRequest` → `EquipmentCheckResponse` |
| Diameter S13 | `ME-Identity-Check-Request` (324, app 16777252) | HSS/MME equipment check |
| DIAMETER event | `sigma.5g.events` | Optional audit event |

The S13 adapter (package `swm`) caches results for `eir.diameter.cache_ttl` (default 5 minutes).
