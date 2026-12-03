# N20 UDR API

**Service:** `Nudr_DataRepository`  
**Reference:** 3GPP TS 29.504  
**Package:** `pkg/sigma-core/sba/n20`

---

## 1. Resources

| Resource | Path |
|----------|------|
| Subscription data | `/nudr-dr/v2/subscription-data/{ueId}` |
| Policy data | `/nudr-dr/v2/policy-data/{ueId}` |
| Application data | `/nudr-dr/v2/application-data/{ueId}/app/{appId}` |

`ueId` is a `supi`, `gpsi`, `pei` or `external-group-id` prefixed value such as
`imsi-001010000000001`.

## 2. Methods

| Method | Path | Purpose |
|--------|------|---------|
| PUT | `/subscription-data/{ueId}` | Replace subscription data |
| GET | `/subscription-data/{ueId}` | Read subscription data |
| PATCH | `/subscription-data/{ueId}` | Partial update |
| DELETE | `/subscription-data/{ueId}` | Delete |
| PUT/GET/PATCH/DELETE | `/policy-data/{ueId}` | Policy data |
| PUT/GET/DELETE | `/application-data/{ueId}/app/{appId}` | Application data |

## 3. Subscription Data

```json
{
  "accessAndMobilitySubscriptionData": {
    "gpsis": ["msisdn-15551234567"],
    "subscribedUeAmbr": { "uplink": "1 Gbps", "downlink": "2 Gbps" }
  },
  "smfSelectionSubscriptionData": {
    "subscribedSnssaiInfos": {
      "1-010203": {
        "dnnInfos": [{ "dnn": "internet" }]
      }
    }
  },
  "smSessionManagementSubscriptionData": [
    {
      "singleNssai": { "sst": 1, "sd": "010203" },
      "dnnConfigurations": {
        "internet": {
          "pduSessionTypes": {
            "defaultSessionType": "IPV4",
            "allowedSessionTypes": ["IPV4", "IPV6"]
          }
        }
      }
    }
  ]
}
```

## 4. Policy Data

```json
{
  "smPolicyData": {
    "smPolicySnssaiData": {
      "1-010203": {
        "smPolicyDnnData": {
          "internet": { "dnn": "internet" }
        }
      }
    }
  }
}
```

## 5. PATCH Semantics

PATCH uses RFC 6902 JSON Patch. SIGMA implements:

- `add`, `remove`, `replace`, `copy`, `move`, `test`
- pointer escaping `~0` for `~` and `~1` for `/`
- arrays and root replacement

```json
[
  { "op": "replace", "path": "/smPolicyData/smPolicySnssaiData/1-010203", "value": {} }
]
```

## 6. Flow

```mermaid
sequenceDiagram
  participant PCF
  participant UDR
  PCF->>UDR: GET /policy-data/imsi-001...
  UDR-->>PCF: policy data
  PCF->>UDR: PATCH /policy-data/imsi-001...
  UDR-->>PCF: 204 No Content
```

## 7. Errors

| Status | Cause |
|--------|-------|
| 404 | `DATA_NOT_FOUND` |
| 412 | `CONTEXT_IN_ACTIVE_STATE` |
| 500 | `SYSTEM_FAILURE` |
