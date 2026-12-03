# MM7 Interface (OMEGA)

**Role:** MMSC server (`sigma-mmsc`)  
**Reference:** 3GPP TS 23.140  
**Package:** `internal/mmsc`

---

## 1. Endpoint

`POST /mm7/submit`

The endpoint expects a SOAP 1.1 envelope containing `SubmitReq`. HTTP Basic
authentication is required when `vasp_id` and `vasp_password` are configured.

```yaml
mmsc:
  mm7:
    enabled: true
    addr: ":8086"
    vasp_id: "sigma-mmsc"
    vasp_password: "secret"
```

## 2. Request

```xml
<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/">
  <soap:Body>
    <SubmitReq xmlns="http://www.3gpp.org/ftp/Specs/archive/23_series/23.140/schema/REL-6-MM7-1-4">
      <MM7Version>6.3.0</MM7Version>
      <SenderAddress>15551234567</SenderAddress>
      <Recipients>
        <Recipient>
          <Address>15559876543</Address>
        </Recipient>
      </Recipients>
      <Subject>Hello</Subject>
      <Content href="cid:1" />
      <ContentType>image/jpeg</ContentType>
      <Content>BASE64_ENCODED_BYTES</Content>
    </SubmitReq>
  </soap:Body>
</soap:Envelope>
```

`Content` must be standard Base64. A missing or invalid value is rejected with
`Rejected`.

## 3. Response

```xml
<?xml version="1.0" encoding="UTF-8"?>
<soap:Envelope xmlns:soap="http://schemas.xmlsoap.org/soap/envelope/">
  <soap:Body>
    <SubmitRes xmlns="http://www.3gpp.org/ftp/Specs/archive/23_series/23.140/schema/REL-6-MM7-1-4">
      <MM7Version>6.3.0</MM7Version>
      <MessageID>mms-123</MessageID>
      <Status>Retrieved</Status>
    </SubmitRes>
  </soap:Body>
</soap:Envelope>
```

| Status | Meaning |
|--------|---------|
| `Retrieved` | Accepted and stored |
| `Rejected` | Invalid request or auth |
| `Error` | Internal failure |

## 4. Authentication

```http
Authorization: Basic c2lnbWEtbW1zYzpzZWNyZXQ=
```

A failed check returns `401 Unauthorized` with
`WWW-Authenticate: Basic realm="sigma-mmsc"`.

## 5. Content Handling

1. Decode Base64.
2. Enforce `max_message_size` (default 300 KiB).
3. Store media through the configured media store.
4. If the content type is unsupported or the size is exceeded, fall back to an
   SMS notification through `sigma.smsc.mo_forward`.
5. Return a preview URL when configured.

Supported prefixes: `image/`, `audio/`, `video/`, `text/plain`,
`application/smil`.

## 6. Flow

```mermaid
sequenceDiagram
  participant VASP
  participant MMSC as sigma-mmsc
  participant STORE as Media store
  participant SMSC as sigma-smsc
  VASP->>MMSC: POST /mm7/submit (SOAP)
  MMSC->>MMSC: Basic auth + Base64 decode
  MMSC->>STORE: Put(content)
  alt supported and within size
    MMSC-->>VASP: SubmitRes Retrieved
  else fallback
    MMSC->>SMSC: SMS notification
    MMSC-->>VASP: SubmitRes Retrieved
  end
```

## 7. Errors

| HTTP | Status | Cause |
|------|--------|-------|
| 400 | `Rejected` | Bad XML or Base64 |
| 401 | `Rejected` | Invalid credentials |
| 413 | `Rejected` | Content too large and fallback disabled |
| 500 | `Error` | Store failure |
