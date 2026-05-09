package logger_test

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/forerunner-space/logger"
	"github.com/forerunner-space/logger/fields"
)

func Example() {
	ctx := context.Background()

	logger.Info(ctx, "service started", fields.Module("bootstrap"))
	logger.Warn(ctx, "cache miss", logger.String("key", "user:42"))
	logger.Error(ctx, "create user failed", errors.New("duplicate email"), fields.Module("user"))
}

func ExampleInit() {
	logger.MustInit(logger.Config{
		Level:           "info",
		Encoding:        logger.EncodingJSON,
		Service:         "user-api",
		Environment:     "prod",
		Version:         "1.2.3",
		InstanceID:      "pod-1",
		AddCaller:       true,
		AddStacktrace:   true,
		StacktraceLevel: "error",
	})
	defer logger.Sync()

	logger.Info(context.Background(), "logger initialized")
}

func ExampleNew() {
	auditLog := logger.MustNew(logger.Config{
		Service:     "audit-worker",
		Environment: "prod",
		Trace:       logger.TraceConfig{Disabled: true},
	})
	defer auditLog.Sync()

	auditLog.Info(context.Background(), "audit event",
		logger.String("resource", "user"),
		logger.String("operation", "disable"),
		fields.UID(42),
	)
}

func ExampleLogger_With() {
	ctx := context.Background()

	userLog := logger.Default().With(
		fields.Module("user"),
		fields.Action("create"),
	)

	userLog.Info(ctx, "create user")
}

func ExampleNewContext() {
	ctx := context.Background()

	ctx = logger.NewContext(ctx, logger.Default().With(fields.RequestID("req-1")))
	logger.Info(ctx, "request handled", fields.Status(200))
}

func ExampleHTTPMiddleware() {
	mux := http.NewServeMux()
	mux.HandleFunc("/users", func(w http.ResponseWriter, r *http.Request) {
		logger.Info(r.Context(), "list users", fields.Action("list"))
		w.WriteHeader(http.StatusNoContent)
	})

	handler := logger.HTTPMiddleware(logger.Default(), mux)
	_ = http.ListenAndServe(":8080", handler)
}

func ExampleWithHook() {
	log := logger.MustNew(logger.Config{}, logger.WithHook(func(entry logger.Entry) error {
		// Update metrics, counters, or audit signals here.
		return nil
	}))
	defer log.Sync()

	log.Info(context.Background(), "hook observed")
}

func ExampleWithTraceEnabled() {
	log := logger.MustNew(logger.Config{}, logger.WithTraceEnabled(false))
	defer log.Sync()

	log.Info(context.Background(), "trace fields disabled")
}

func ExampleLogger_SetLevel() {
	log := logger.MustNew(logger.Config{Level: "info"})
	defer log.Sync()

	log.Info(context.Background(), "visible")

	if err := log.SetLevel("error"); err != nil {
		log.Error(context.Background(), "set level failed", err)
	}
	log.Info(context.Background(), "suppressed")
	log.Error(context.Background(), "visible error", errors.New("boom"))
}

func ExampleConfig_fileOutput() {
	path := filepath.Join(os.TempDir(), "app.log")
	log := logger.MustNew(logger.Config{
		Output: logger.OutputConfig{
			Targets: []string{logger.OutputFile},
		},
		File: logger.FileConfig{
			Path:       path,
			MaxSize:    100,
			MaxBackups: 10,
			MaxAge:     30,
			Compress:   true,
		},
	})
	defer log.Sync()

	log.Info(context.Background(), "write to rotated file")
}

func ExampleConfig_sampling() {
	log := logger.MustNew(logger.Config{
		Sampling: logger.SamplingConfig{
			Enabled:    true,
			Initial:    100,
			Thereafter: 100,
			Tick:       time.Second,
		},
	})
	defer log.Sync()

	log.Info(context.Background(), "high frequency info log")
	log.Warn(context.Background(), "warn logs are not sampled")
}

func Example_fieldHelpers() {
	ctx := context.Background()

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
}

func Example_typedFields() {
	ctx := context.Background()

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
		logger.NamedErr("cause", errors.New("timeout")),
		logger.Any("metadata", map[string]string{"source": "example"}),
	)
}
