# TLS and Certificate Management

SIGMA uses TLS for two independent planes:

1. **Diameter** (optional, RFC 6733 over TLS).
2. **5G SBA** (HTTP/2 with TLS, 3GPP TS 29.500).

SS7/SIGTRAN runs over SCTP and is protected by network isolation, not TLS.

## 1. Diameter TLS

```yaml
diameter:
  enabled: true
  tls_enabled: true
  tls_cert: "/etc/sigma/certs/diameter.crt"
  tls_key: "/etc/sigma/certs/diameter.key"
  listen_addr: "0.0.0.0:3868"
```

Requirements:

- TLS 1.2 minimum.
- Server certificate with `serverAuth` extended key usage.
- Client certificates are optional; enable mutual TLS when the peer requires
  it.

## 2. SBA TLS

```yaml
5g:
  nrf_url: "https://nrf:8000"
  scheme: "https"
```

The SBI HTTP/2 client verifies the server certificate against the system trust
store. For private CAs, mount the CA bundle and set `SSL_CERT_FILE`:

```bash
export SSL_CERT_FILE=/etc/sigma/certs/ca.crt
```

OAuth2 token requests use the same TLS configuration.

## 3. Certificate Layout

```text
/etc/sigma/certs/
├── ca.crt            # Private CA (optional)
├── diameter.crt      # Diameter server certificate
├── diameter.key      # Diameter private key
├── sba.crt           # SBA client/server certificate
└── sba.key           # SBA private key
```

Keys must be readable only by the SIGMA user (mode `0600`).

## 4. Lab Certificates

Generate a self-signed CA and a leaf certificate:

```bash
openssl req -x509 -newkey rsa:4096 -sha256 -days 365 -nodes \
  -keyout ca.key -out ca.crt -subj "/CN=SIGMA Lab CA"

openssl req -newkey rsa:2048 -nodes \
  -keyout diameter.key -out diameter.csr \
  -subj "/CN=sigma-sgw.example.com"

openssl x509 -req -in diameter.csr -CA ca.crt -CAkey ca.key \
  -CAcreateserial -out diameter.crt -days 365 -sha256 \
  -extfile <(printf "subjectAltName=DNS:sigma-sgw.example.com,DNS:localhost,IP:127.0.0.1")
```

Do not use lab certificates in production.

## 5. Rotation

1. Issue the new certificate with the same SANs.
2. Mount it as a new Secret version.
3. Restart the pod or send `SIGHUP` if the node supports hot reload.
4. Remove the old certificate after all peers reconnect.

Diameter peers may cache the old certificate until the next TLS handshake.
Schedule rotation during a maintenance window.

## 6. Verification

```bash
openssl s_client -connect sigma-sgw.example.com:3868 -CAfile ca.crt
curl --http2 -v https://sigma-5g.example.com:8090/healthz
```

## 7. Common Failures

| Symptom | Cause |
|---------|-------|
| `x509: certificate signed by unknown authority` | CA not trusted |
| `tls: bad certificate` | SAN mismatch |
| `remote error: tls: handshake failure` | Protocol or cipher mismatch |
| `certificate has expired` | Rotation overdue |
