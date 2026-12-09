// Package deps mengunci dependency pihak ketiga yang dipakai kurikulum, supaya `go mod tidy`
// tidak menghapusnya. Tidak diimpor oleh aplikasi.
package deps

import (
	_ "github.com/coder/websocket"
	_ "go.opentelemetry.io/otel"
	_ "go.opentelemetry.io/otel/sdk/trace"
	_ "go.opentelemetry.io/otel/sdk/trace/tracetest"
	_ "golang.org/x/crypto/bcrypt"
	_ "golang.org/x/sync/errgroup"
	_ "golang.org/x/time/rate"
	_ "google.golang.org/grpc"
	_ "google.golang.org/protobuf/encoding/protowire"
	_ "modernc.org/sqlite"
)
