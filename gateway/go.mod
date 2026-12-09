module github.com/vinsonws/aithru-space/gateway

go 1.26.4

require github.com/vinsonws/aithru-space/shared v0.0.0

require (
	github.com/coder/websocket v1.8.16 // indirect
	github.com/hashicorp/yamux v0.1.2 // indirect
	github.com/quic-go/quic-go v0.66.0 // indirect
	go.yaml.in/yaml/v3 v3.0.5
	golang.org/x/crypto v0.54.0 // indirect
	golang.org/x/net v0.56.0 // indirect
	golang.org/x/sys v0.47.0 // indirect
)

replace github.com/vinsonws/aithru-space/shared => ../shared
