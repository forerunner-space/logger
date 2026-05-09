# logger

`logger` is a small context-first structured logging library for Go services. It wraps `zap` behind a stable API and provides dynamic levels, OpenTelemetry trace correlation, file rotation, sampling, hooks, and common field helpers.

## Install

```bash
go get github.com/forerunner-space/logger
```

## Quick Start

```go
package main

import (
	"context"

	"github.com/forerunner-space/logger"
	"github.com/forerunner-space/logger/fields"
)

func main() {
	logger.MustInit(logger.Config{
		Service:     "user-api",
		Environment: "prod",
		Version:     "1.0.0",
	})
	defer logger.Sync()

	ctx := context.Background()
	log := logger.Default().With(fields.Module("user"))

	log.Info(ctx, "create user", fields.UID(42))
}
```

By default the library writes JSON logs to `stdout` at `info` level, which is suitable for container log collection.

## Configuration

```go
logger.MustInit(logger.Config{
	Level:    "debug",
	Encoding: logger.EncodingJSON,
	Output: logger.OutputConfig{
		Targets: []string{logger.OutputStdout, logger.OutputFile},
	},
	File: logger.FileConfig{
		Path:       "/var/log/app/app.log",
		MaxSize:    100,
		MaxBackups: 10,
		MaxAge:     30,
		Compress:   true,
	},
	Sampling: logger.SamplingConfig{
		Enabled:    true,
		Initial:    100,
		Thereafter: 100,
	},
	AddCaller:      true,
	AddStacktrace:  true,
	StacktraceLevel: "error",
})
```

Supported outputs are `stdout`, `stderr`, and `file`. File output uses `lumberjack` for rotation.

## Context Logger

Package-level functions first look for a request-scoped logger in `context.Context` and fall back to the default logger:

```go
ctx = logger.NewContext(ctx, logger.Default().With(fields.RequestID("req-1")))
logger.Info(ctx, "request handled", fields.Status(200))
```

## Usage Examples

### Independent Logger

Use `New` or `MustNew` when a component needs isolated configuration and should not replace the package default logger.

```go
auditLog := logger.MustNew(logger.Config{
	Service:     "audit-worker",
	Environment: "prod",
	Trace:       logger.TraceConfig{Disabled: true},
})
defer auditLog.Sync()

auditLog.Info(ctx, "audit event",
	logger.String("resource", "user"),
	logger.String("operation", "disable"),
	fields.UID(42),
)
```

### Bound Fields

Use `With` for stable fields that should appear on every log line from a module or workflow.

```go
userLog := logger.Default().With(
	fields.Module("user"),
	fields.Action("create"),
)

userLog.Info(ctx, "create user", fields.UID(42))
```

### Typed Fields

Prefer typed fields on hot paths.

```go
logger.Info(ctx, "typed fields",
	logger.String("name", "alice"),
	logger.Int("attempt", 1),
	logger.Int64("uid", 42),
	logger.Uint64("size", 1024),
	logger.Bool("active", true),
	logger.Float64("ratio", 0.95),
	logger.Duration("cost", 10*time.Millisecond),
	logger.Time("created_at", time.Now()),
	logger.ByteString("payload", []byte("ok")),
	logger.Binary("raw", []byte{0x01, 0x02}),
	logger.NamedErr("cause", err),
	logger.Any("metadata", map[string]string{"source": "example"}),
)
```

### Common Field Names

The `fields` subpackage keeps common field names consistent across services.

```go
logger.Info(ctx, "request completed",
	fields.RequestID("req-1"),
	fields.CorrelationID("corr-1"),
	fields.Module("user"),
	fields.Action("create"),
	fields.UID(42),
	fields.Method(http.MethodPost),
	fields.Path("/users"),
	fields.Status(http.StatusCreated),
	fields.Cost(25*time.Millisecond),
	fields.IP("203.0.113.10"),
	fields.UserAgent("example-client"),
)
```

## HTTP Middleware

```go
mux := http.NewServeMux()
mux.HandleFunc("/users", func(w http.ResponseWriter, r *http.Request) {
	logger.Info(r.Context(), "list users", fields.Action("list"))
	w.WriteHeader(http.StatusNoContent)
})

handler := logger.HTTPMiddleware(logger.Default(), mux)
http.ListenAndServe(":8080", handler)
```

The middleware logs one access entry per request and injects a request-scoped logger. If `X-Request-ID` is present, it is bound as `request_id` for downstream logs.

Gin can also be wrapped through its `http.Handler` interface:

```go
r := gin.New()
handler := logger.HTTPMiddleware(logger.Default(), r)
http.ListenAndServe(":8080", handler)
```

When using this style, start the server with `http.ListenAndServe` instead of `r.Run`, otherwise the wrapper is bypassed.

## File Output

```go
log := logger.MustNew(logger.Config{
	Output: logger.OutputConfig{
		Targets: []string{logger.OutputFile},
	},
	File: logger.FileConfig{
		Path:       "/var/log/app/app.log",
		MaxSize:    100,
		MaxBackups: 10,
		MaxAge:     30,
		Compress:   true,
	},
})
defer log.Sync()

log.Info(ctx, "write to rotated file")
```

## Sampling

Sampling applies to `debug` and `info` logs. `warn` and higher levels are preserved.

```go
log := logger.MustNew(logger.Config{
	Sampling: logger.SamplingConfig{
		Enabled:    true,
		Initial:    100,
		Thereafter: 100,
		Tick:       time.Second,
	},
})
```

## Trace Correlation

OpenTelemetry span context is read from `context.Context` and logged as `trace_id`, `span_id`, and `trace_sampled` when available.

Trace injection is enabled by default. To disable it:

```go
logger.MustInit(logger.Config{
	Trace: logger.TraceConfig{Disabled: true},
})
```

For tests or special call sites, `logger.WithTraceEnabled(false)` can override the config passed to `New` or `Init`.

## Hooks

Hooks observe successful log writes and are intended for lightweight counters or audit signals. Hook errors and panics are swallowed so they cannot break the main logging path.

```go
l := logger.MustNew(logger.Config{}, logger.WithHook(func(entry logger.Entry) error {
	// increment metrics counter
	return nil
}))
```

## Dynamic Levels

```go
log := logger.MustNew(logger.Config{Level: "info"})

log.Info(ctx, "visible")

if err := log.SetLevel("error"); err != nil {
	log.Error(ctx, "set level failed", err)
}

log.Info(ctx, "suppressed")
log.Error(ctx, "visible error", err)
```

## Performance Notes

Prefer typed fields such as `logger.String`, `logger.Int64`, and `logger.Duration` on hot paths. Use `logger.Any` only when a typed field is not practical.

Bound fields are efficient for stable values:

```go
userLog := logger.Default().With(fields.Module("user"), fields.Action("create"))
userLog.Info(ctx, "create user")
```

## Development

```bash
go test ./...
go vet ./...
go test -run '^$' -bench . -benchmem ./...
```
