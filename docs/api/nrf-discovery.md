# NRF Discovery API

**Service:** `Nnrf_NFDiscovery`  
**Reference:** 3GPP TS 29.510  
**Client:** `pkg/sigma-core/sba/nrf`

---

## 1. Endpoint

`GET /nnrf-disc/v1/nf-instances`

## 2. Query Parameters

| Parameter | Go field | Description |
|-----------|----------|-------------|
| `target-nf-type` | `TargetNFType` | NF type to discover (SMF, UDM, UDR, PCF, NSSF, ...) |
| `requester-nf-type` | `RequestNFType` | Type of the requesting NF |
| `service-names` | `ServiceNames` | Comma-separated service names |
| `snssais` | `SNssais` | Slice selection (`sst` and optional `sd`) |
| `preferred-locality` | `PreferredLocality` | Locality preference |
| `limit` | `Limit` | Maximum number of instances |
| `requester-nf-instance-id` | `RequesterNFInstanceID` | Requester identity |

### 2.1 Slice encoding

`snssais` is a comma-separated list of `sst` or `sst-sd` values:

```text
?target-nf-type=SMF&snssais=1-010203,1-ffffff
```

## 3. Example

```http
GET /nnrf-disc/v1/nf-instances?target-nf-type=SMF&service-names=nsmf-pdusession&limit=1
```

```json
{
  "nfInstances": [
    {
      "nfInstanceId": "smf-1",
      "nfType": "SMF",
      "nfStatus": "REGISTERED",
      "nfServices": [
        {
          "serviceInstanceId": "smf-1-pdusession",
          "serviceName": "nsmf-pdusession",
          "scheme": "http",
          "nfServiceStatus": "REGISTERED",
          "apiPrefix": "/",
          "ipEndPoints": [
            { "ipv4Address": "10.0.1.10", "port": 8000 }
          ],
          "versions": [
            { "apiVersionInUri": "v1", "apiFullVersion": "1.0.0" }
          ]
        }
      ]
    }
  ],
  "validityPeriod": 300
}
```

## 4. Caching

The SBA client caches discovery results for `DiscoveryTTL` (default 5 minutes).
Cache keys include the target NF type, service names and SNoNSSAI. A failed
discovery invalidates the entry.

## 5. Selection

`BuildServiceURL(profile, serviceName)` selects the first service whose
`serviceName` matches, then the first `ipEndPoints` entry:

```text
{scheme}://{ipv4Address}:{port}{apiPrefix}{path}
```

If no endpoint is present the client returns an error rather than guessing.

## 6. Error Handling

- `404` means no NF matched; the client returns an empty slice and no error.
- `400` means the query is invalid.
- Network errors are returned with the operation name.

```mermaid
sequenceDiagram
  participant C as sigma-5g
  participant NRF
  participant SMF
  C->>NRF: GET /nnrf-disc/v1/nf-instances?target-nf-type=SMF
  NRF-->>C: nfInstances[smf-1]
  C->>SMF: POST /nsmf-pdusession/v1/sm-contexts
  SMF-->>C: 201 Created
```
