# Kubernetes Deployment

SIGMA nodes are stateless with respect to protocol state; sessions live in
Redis or in-memory caches. This makes them straightforward Deployments.

## 1. Namespace and ConfigMap

```yaml
apiVersion: v1
kind: Namespace
metadata:
  name: sigma
---
apiVersion: v1
kind: ConfigMap
metadata:
  name: sigma-config
  namespace: sigma
data:
  config.yaml: |
    nats:
      urls: ["nats://nats.sigma.svc:4222"]
    metrics:
      enabled: true
      port: 9090
    hlr:
      api: { enabled: true, addr: ":8080" }
      redis: { addr: "redis.sigma.svc:6379", db: 2 }
    # ... remaining sections
```

## 2. Secret

```yaml
apiVersion: v1
kind: Secret
metadata:
  name: sigma-secrets
  namespace: sigma
type: Opaque
stringData:
  auth-secret: "change-me"
  smpp-password: "change-me"
  vasp-password: "change-me"
```

## 3. Deployment Template

```yaml
apiVersion: apps/v1
kind: Deployment
metadata:
  name: sigma-hlr
  namespace: sigma
spec:
  replicas: 2
  selector:
    matchLabels: { app: sigma-hlr }
  template:
    metadata:
      labels: { app: sigma-hlr }
    spec:
      containers:
        - name: sigma-hlr
          image: sigma/sigma-hlr:1.0.0
          args: ["-config", "/etc/sigma/config.yaml", "-log-level", "info"]
          ports:
            - { name: http, containerPort: 8080 }
            - { name: diameter, containerPort: 3868 }
            - { name: metrics, containerPort: 9090 }
          readinessProbe:
            httpGet: { path: /healthz, port: 9090 }
            initialDelaySeconds: 5
          livenessProbe:
            httpGet: { path: /healthz, port: 9090 }
            initialDelaySeconds: 15
          resources:
            requests: { cpu: "100m", memory: "128Mi" }
            limits: { cpu: "1", memory: "512Mi" }
          volumeMounts:
            - { name: config, mountPath: /etc/sigma }
      volumes:
        - name: config
          configMap: { name: sigma-config }
```

## 4. Service

```yaml
apiVersion: v1
kind: Service
metadata:
  name: sigma-hlr
  namespace: sigma
spec:
  selector: { app: sigma-hlr }
  ports:
    - { name: http, port: 8080, targetPort: 8080 }
    - { name: diameter, port: 3868, targetPort: 3868 }
```

## 5. Scaling Notes

| Component | Scaling | State |
|-----------|---------|-------|
| `sigma-sgw` | Active/standby per SCTP peer | M3UA ASP state |
| `sigma-ussd` | Horizontal | Sessions in memory (sticky) or Redis |
| `sigma-smsc` | Horizontal | Journal in memory; use Redis for HA |
| `sigma-hlr` | Horizontal | Redis store |
| `sigma-eir` | Horizontal | Redis store |
| `sigma-5g` | Horizontal | NRF registration per instance |

For SCTP, use a `hostNetwork` pod or a Service with `protocol: SCTP` and a
single active ASP. Multiple ASPs require M3UA load sharing, which is outside
the current scope.

## 6. Network Policies

Allow:

- Diameter 3868/3869 between SIGMA and PCRF/OCS/HSS/EIR.
- SCTP 2905 between SIGMA and the STP.
- HTTP 8080-8090 between SIGMA and applications.
- NATS 4222 and Redis 6379 inside the namespace.

Deny all other ingress by default.

## 7. Observability

Add Prometheus annotations:

```yaml
metadata:
  annotations:
    prometheus.io/scrape: "true"
    prometheus.io/port: "9090"
    prometheus.io/path: "/metrics"
```

## 8. Limitations

- No Kubernetes operator yet.
- No Helm chart in this repository; the manifests above are a starting point.
- Diameter TLS certificates must be mounted from a Secret.
