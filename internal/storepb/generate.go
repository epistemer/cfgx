// Package storepb holds the protobuf records the cfgx store keeps.
package storepb

// Regenerate with protoc and the protoc-gen-go version pinned in go.mod.
// See docs/adr/0010-protobuf-records.md.
//go:generate sh -c "protoc --plugin=protoc-gen-go=\"$(go tool -n protoc-gen-go)\" --go_out=. --go_opt=paths=source_relative cfgx_records.proto"
