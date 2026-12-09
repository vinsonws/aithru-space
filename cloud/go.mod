module github.com/vinsonws/aithru-space/cloud

go 1.26.4

require (
	github.com/coder/websocket v1.8.16
	github.com/lib/pq v1.10.9
	github.com/quic-go/quic-go v0.66.0
	github.com/vinsonws/aithru-space/shared v0.0.0
	golang.org/x/crypto v0.54.0
)

require (
	github.com/hashicorp/yamux v0.1.2 // indirect
	golang.org/x/net v0.56.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
)

replace github.com/vinsonws/aithru-space/shared => ../shared
