module github.com/org/sigma

go 1.26.0

require (
	// Utilities
	github.com/google/uuid v1.6.0
	// Transport
	github.com/ishidawataru/sctp v0.0.0-20251114114122-19ddcbc6aae2

	// Storage
	github.com/redis/go-redis/v9 v9.5.0

	// Observability
	github.com/rs/zerolog v1.32.0

	// HTTP/2 & OAuth2 for 5G SBA
	golang.org/x/net v0.58.0
	golang.org/x/oauth2 v0.18.0

	// Configuration
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/nats-io/nats.go v1.56.0
	github.com/stretchr/testify v1.12.1
)

require (
	github.com/cespare/xxhash/v2 v2.2.0 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
	github.com/golang/protobuf v1.5.3 // indirect
	github.com/google/go-cmp v0.6.0 // indirect
	github.com/klauspost/compress v1.20.0 // indirect
	github.com/kr/pretty v0.3.1 // indirect
	github.com/mattn/go-colorable v0.1.13 // indirect
	github.com/mattn/go-isatty v0.0.19 // indirect
	github.com/nats-io/nkeys v0.4.16 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/crypto v0.57.0 // indirect
	golang.org/x/sys v0.48.0 // indirect
	golang.org/x/text v0.42.0 // indirect
	google.golang.org/appengine v1.6.8 // indirect
	google.golang.org/protobuf v1.33.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
)
