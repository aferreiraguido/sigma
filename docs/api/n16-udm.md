# N16 UDM API

**Service:** `Nudm_SDM` and `Nudm_UEAU`  
**Reference:** 3GPP TS 29.503  
**Package:** `pkg/sigma-core/sba/n16`

---

## 1. Subscription Data

`GET /nudm-sdm/v2/{supi}/{dataSet}`

| Data set | Path segment |
|----------|--------------|
| Access and mobility | `am-data` |
| SMF selection | `smf-selection-data` |
| Session management | `sm-data` |
| SMS | `sms-data` |
| Slice selection | `nssai` |
| Location | `loc-data` |
| Subscribed services | `smf-registration-data` |

Example:

```http
GET /nudm-sdm/v2/imsi-001010000000001/sm-data
```

```json
{
  "dnnConfigurations": {
    "internet": {
      "pduSessionTypes": {
        "defaultSessionType": "IPV4",
        "allowedSessionTypes": ["IPV4", "IPV6"]
      },
      "sscModes": { "defaultSscMode": "SSC_MODE_1" }
    }
  }
}
```

The client merges multiple data sets into a `SubscriptionDataSets` value.

## 2. Shared Data

`GET /nudm-sdm/v2/shared-data?sharedDataIds=...`

Returns subscribed data shared by several UEs.

## 3. SDM Subscriptions

| Method | Path |
|--------|------|
| POST | `/nudm-sdm/v2/{supi}/sdm-subscriptions` |
| DELETE | `/nudm-sdm/v2/{supi}/sdm-subscriptions/{subscriptionId}` |

Subscription body:

```json
{
  "sdmSubscription": {
    "nfInstanceId": "smf-1",
    "callbackReference": "https://smf.example.com/notify",
    "monitoredResourceUris": [
      "/nudm-sdm/v2/imsi-001010000000001/sm-data"
    ]
  }
}
```

## 4. Authentication Data

`POST /nudm-ueau/v1/{supi}/security-information/generate-auth-data`

```json
{
  "servingNetworkName": "5G:mnc001.mcc001.3gppnetwork.org",
  "ausfInstanceId": "ausf-1",
  "supportedFeatures": "f0"
}
```

```json
{
  "authType": "5G_AKA",
  "authenticationVector": {
    "avType": "5G_HE_AKA",
    "rand": "000102030405060708090a0b0c0d0e0f",
    "xresStar": "00112233445566778899aabbccddeeff",
    "autn": "aabbccddeeff00112233445566778899",
    "kausf": "0123456789abcdef0123456789abcdef"
  },
  "supi": "imsi-001010000000001"
}
```

Confirmed authentication:

`POST /nudm-ueau/v1/{supi}/security-information/confirm`

```json
{
  "servingNetworkName": "5G:mnc001.mcc001.3gppnetwork.org",
  "authType": "5G_AKA",
  "success": true
}
```

## 5. Flow

```mermaid
sequenceDiagram
  participant AUSF
  participant UDM
  participant UDR
  AUSF->>UDM: POST /generate-auth-data
  UDM->>UDR: GET /subscription-data/{ue}
  UDR-->>UDM: credentials
  UDM-->>AUSF: authentication vector
  AUSF->>UDM: POST /confirm
```

## 6. Errors

| Status | Cause |
|--------|-------|
| 403 | `USER_NOT_FOUND` |
| 404 | `DATA_NOT_FOUND` |
| 500 | `SYSTEM_FAILURE` |

## 7. SIGMA Usage

`sigma5g.GetSubscriptionData` calls `Nudm_SDM`; `sigma5g.GenerateAuthData`
calls `Nudm_UEAU`. Both are exposed through the 5G gateway HTTP API.
