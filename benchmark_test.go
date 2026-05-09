package logger

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func newDiscardLogger(b *testing.B, cfg Config) *Logger {
	b.Helper()

	cfg = defaultConfig(cfg)
	levelValue, err := parseLevel(cfg.Level)
	if err != nil {
		b.Fatalf("parse level: %v", err)
	}

	level := zap.NewAtomicLevelAt(levelValue)
	core := buildCore(buildEncoder(cfg), zapcore.AddSync(io.Discard), level, cfg)
	zapOpts := []zap.Option{zap.ErrorOutput(zapcore.AddSync(io.Discard))}
	if cfg.AddCaller {
		zapOpts = append(zapOpts, zap.AddCaller(), zap.AddCallerSkip(2))
	}
	if cfg.AddStacktrace {
		stackLevel, _ := parseLevel(cfg.StacktraceLevel)
		zapOpts = append(zapOpts, zap.AddStacktrace(stackLevel))
	}
	zl := zap.New(core, zapOpts...)
	return &Logger{zap: zl, level: level, traceFields: cfg.Trace.Enabled}
}

func BenchmarkInfoDisabled(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "error"})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "disabled")
	}
}

func BenchmarkInfoEnabledNoFields(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkInfoEnabledWithFields(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled",
			String("user_id", "u1"),
			Int("count", i),
		)
	}
}

func BenchmarkInfoWithBoundFields(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"}).With(
		String("module", "user"),
		String("action", "create"),
	)
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkInfoWithContextLogger(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	ctx := NewContext(context.Background(), l.With(String("request_id", "req-1")))

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		Info(ctx, "enabled")
	}
}

func BenchmarkInfoWithTraceContext(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:  trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkInfoTraceDisabled(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info", Trace: TraceConfig{Disabled: true}})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkInfoWithCaller(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info", AddCaller: true})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkErrorWithStacktrace(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info", AddStacktrace: true})
	ctx := context.Background()
	err := errors.New("boom")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Error(ctx, "failed", err)
	}
}

func BenchmarkInfoConsoleEncoder(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info", Encoding: EncodingConsole})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkInfoSamplingEnabled(b *testing.B) {
	l := newDiscardLogger(b, Config{
		Level: "info",
		Sampling: SamplingConfig{
			Enabled:    true,
			Initial:    100,
			Thereafter: 100,
		},
	})
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled")
	}
}

func BenchmarkHTTPMiddleware(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	handler := HTTPMiddleware(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(http.MethodGet, "/users", nil)
	req.Header.Set(requestIDHeader, "req-1")

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		handler.ServeHTTP(httptest.NewRecorder(), req)
	}
}

func BenchmarkParallelInfoNoFields(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	ctx := context.Background()

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			l.Info(ctx, "enabled")
		}
	})
}

func BenchmarkParallelInfoWithFields(b *testing.B) {
	l := newDiscardLogger(b, Config{Level: "info"})
	ctx := context.Background()

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			l.Info(ctx, "enabled",
				String("user_id", "u1"),
				Int("count", 1),
			)
		}
	})
}

func BenchmarkFileWriterSmoke(b *testing.B) {
	l, err := New(Config{
		Level:  "info",
		Output: OutputConfig{Targets: []string{OutputFile}},
		File:   FileConfig{Path: filepath.Join(b.TempDir(), "bench.log")},
		Trace:  TraceConfig{Disabled: true},
	})
	if err != nil {
		b.Fatalf("New: %v", err)
	}
	b.Cleanup(func() { _ = l.Sync() })
	ctx := context.Background()

	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		l.Info(ctx, "enabled", Int("count", i))
	}
}
