module example.com/log-nats-demo

go 1.27.5

require github.com/taigrr/log-nats/v2 v2.1.1

require (
	github.com/klauspost/compress v1.21.0 // indirect
	github.com/nats-io/nats.go v1.56.0 // indirect
	github.com/nats-io/nkeys v0.5.1 // indirect
	github.com/nats-io/nuid v1.0.1 // indirect
	golang.org/x/crypto v0.62.0 // indirect
	golang.org/x/sys v0.51.0 // indirect
)

replace github.com/taigrr/log-nats/v2 => ../
