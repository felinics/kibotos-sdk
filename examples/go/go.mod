module github.com/felinics/kibotos-sdk/examples/go

go 1.26.0

require github.com/felinics/kibotos-sdk/sdks/go v0.0.0

require (
	connectrpc.com/connect/v2 v2.2.0 // indirect
	github.com/apapsch/go-jsonmerge/v2 v2.0.0 // indirect
	github.com/coder/websocket v1.8.15 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/moby/patternmatcher v0.6.1 // indirect
	github.com/oapi-codegen/runtime v1.10.0 // indirect
	google.golang.org/protobuf v1.36.12 // indirect
)

replace github.com/felinics/kibotos-sdk/sdks/go => ../../sdks/go
