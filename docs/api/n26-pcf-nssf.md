# N26 PCF and NSSF APIs

**Services:** `Npcf_PolicyAuthorization`, `Nnssf_NSSelection`  
**References:** 3GPP TS 29.514, TS 29.531  
**Package:** `pkg/sigma-core/sba/n26`

---

## 1. PCF Application Sessions

| Method | Path | Purpose |
|--------|------|---------|
| POST | `/npcf-policyauthorization/v1/app-sessions` | Create an application session |
| PATCH | `/npcf-policyauthorization/v1/app-sessions/{appSessionId}` | Update |
| DELETE | `/npcf-policyauthorization/v1/app-sessions/{appSessionId}` | Delete |

### 1.1 Create

```json
{
  "ascReqData": {
    "supi": "imsi-001010000000001",
    "dnn": "internet",
    "notificationUri": "https://nef.example.com/notify",
    "medComponents": {
      "1": {
        "medType": "APPLICATION",
        "qosReference": "qos-1"
      }
    }
  }
}
```

```json
{
  "ascResData": {
    "appSessionId": "app-1",
    "evsNotifUri": "https://pcf.example.com/events/app-1"
  }
}
```

### 1.2 Update

```json
{
  "ascReqData": {
    "medComponents": {
      "1": { "qosReference": "qos-2" }
    }
  }
}
```

## 2. NSSF Slice Selection

| Method | Path | Purpose |
|--------|------|---------|
| GET | `/nnssf-nsselection/v2/network-slice-information` | Read slice selection |
| POST | `/nnssf-nsselection/v2/network-slice-information` | Request slice selection |

### 2.1 POST

```json
{
  "sliceInfoRequestForRegistration": {
    "supi": "imsi-001010000000001",
    "requestedNssai": [
      { "sst": 1, "sd": "010203" }
    ],
    "tai": {
      "plmnId": { "mcc": "001", "mnc": "01" },
      "tac": "000001"
    }
  }
}
```

```json
{
  "allowedNssaiList": [
    {
      "allowedSnssaiList": [
        { "allowedSnssai": { "sst": 1, "sd": "010203" } }
      ],
      "accessType": "3GPP_ACCESS"
    }
  ]
}
```

## 3. Flow

```mermaid
sequenceDiagram
  participant AMF
  participant NSSF
  participant PCF
  AMF->>NSSF: POST /network-slice-information
  NSSF-->>AMF: allowed NSSAI
  SMF->>PCF: POST /app-sessions
  PCF-->>SMF: appSessionId
  SMF->>PCF: PATCH /app-sessions/app-1
  PCF-->>SMF: 200 OK
```

## 4. Errors

| Status | Cause |
|--------|-------|
| 400 | `MANDATORY_IE_MISSING` |
| 403 | `REQUESTED_NSSAI_NOT_AVAILABLE` |
| 404 | `APP_SESSION_NOT_FOUND` |
| 504 | `NF_CONGESTION` |

## 5. SIGMA Usage

`sigma5g.CreateAppSession` and `sigma5g.SelectSlice` expose these calls via
`POST /n26/app-sessions` and `POST /n26/slice-selection`.
