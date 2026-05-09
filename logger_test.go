package logger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

func newBufferLogger(t *testing.T, cfg Config) (*Logger, *bytes.Buffer) {
	t.Helper()

	cfg = defaultConfig(cfg)
	if err := validateConfig(cfg); err != nil {
		t.Fatalf("validate config: %v", err)
	}

	lvl, err := parseLevel(cfg.Level)
	if err != nil {
		t.Fatalf("parse level: %v", err)
	}

	level := zap.NewAtomicLevelAt(lvl)
	buf := &bytes.Buffer{}
	encoder := buildEncoder(cfg)
	writer := zapcore.Lock(zapcore.AddSync(buf))
	core := buildCore(encoder, writer, level, cfg)

	zapOpts := []zap.Option{zap.ErrorOutput(writer)}
	if cfg.AddCaller {
		zapOpts = append(zapOpts, zap.AddCaller(), zap.AddCallerSkip(2))
	}
	if cfg.AddStacktrace {
		stackLevel, _ := parseLevel(cfg.StacktraceLevel)
		zapOpts = append(zapOpts, zap.AddStacktrace(stackLevel))
	}

	zl := zap.New(core, zapOpts...)
	return &Logger{zap: zl, level: level, traceFields: cfg.Trace.Enabled}, buf
}

func decodeLogLine(t *testing.T, buf *bytes.Buffer) map[string]any {
	t.Helper()

	line := strings.TrimSpace(buf.String())
	if line == "" {
		t.Fatal("expected log line, got empty buffer")
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(line), &payload); err != nil {
		t.Fatalf("unmarshal log line: %v\nline: %s", err, line)
	}
	return payload
}

func decodeLogLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	payloads := make([]map[string]any, 0, len(lines))
	for _, line := range lines {
		if line == "" {
			continue
		}
		var payload map[string]any
		if err := json.Unmarshal([]byte(line), &payload); err != nil {
			t.Fatalf("unmarshal log line: %v\nline: %s", err, line)
		}
		payloads = append(payloads, payload)
	}
	return payloads
}

func TestInfoWritesStructuredFields(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})
	old := Default()
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	Info(context.Background(), "create user",
		String("user_id", "u1"),
		String("module", "user"),
	)

	payload := decodeLogLine(t, buf)
	if got := payload["msg"]; got != "create user" {
		t.Fatalf("msg = %v, want create user", got)
	}
	if got := payload["user_id"]; got != "u1" {
		t.Fatalf("user_id = %v, want u1", got)
	}
	if got := payload["module"]; got != "user" {
		t.Fatalf("module = %v, want user", got)
	}
	if got := payload["level"]; got != "info" {
		t.Fatalf("level = %v, want info", got)
	}
}

func TestErrorUsesErrField(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})
	old := Default()
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	err := errors.New("boom")
	Error(context.Background(), "create user failed", err, String("module", "user"))

	payload := decodeLogLine(t, buf)
	if got := payload["msg"]; got != "create user failed" {
		t.Fatalf("msg = %v, want create user failed", got)
	}
	if got := payload["module"]; got != "user" {
		t.Fatalf("module = %v, want user", got)
	}
	if got := payload["err"]; got != "boom" {
		t.Fatalf("err = %v, want boom", got)
	}
}

func TestNewContextUsesRequestLogger(t *testing.T) {
	defaultLog, defaultBuf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})
	requestLog, requestBuf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})

	old := Default()
	SetDefault(defaultLog)
	t.Cleanup(func() { SetDefault(old) })

	ctx := NewContext(context.Background(), requestLog.With(String("request_id", "req-1")))
	Info(ctx, "request handled")

	if defaultBuf.Len() != 0 {
		t.Fatalf("default logger should not receive request-scoped entry: %s", defaultBuf.String())
	}

	payload := decodeLogLine(t, requestBuf)
	if got := payload["request_id"]; got != "req-1" {
		t.Fatalf("request_id = %v, want req-1", got)
	}
	if got := payload["msg"]; got != "request handled" {
		t.Fatalf("msg = %v, want request handled", got)
	}
}

func TestWithBindsStableFields(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})

	userLog := l.With(String("module", "user"), String("action", "create"))
	userLog.Info(context.Background(), "create user", Int64("uid", 42))

	payload := decodeLogLine(t, buf)
	if got := payload["module"]; got != "user" {
		t.Fatalf("module = %v, want user", got)
	}
	if got := payload["action"]; got != "create" {
		t.Fatalf("action = %v, want create", got)
	}
	if got := payload["uid"]; got != float64(42) {
		t.Fatalf("uid = %v, want 42", got)
	}
}

func TestTraceFieldsAreInjected(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})
	old := Default()
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID:    trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:     trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
		TraceFlags: trace.FlagsSampled,
		Remote:     false,
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	Info(ctx, "trace test")

	payload := decodeLogLine(t, buf)
	if got := payload["trace_id"]; got != sc.TraceID().String() {
		t.Fatalf("trace_id = %v, want %s", got, sc.TraceID().String())
	}
	if got := payload["span_id"]; got != sc.SpanID().String() {
		t.Fatalf("span_id = %v, want %s", got, sc.SpanID().String())
	}
	if got := payload["trace_sampled"]; got != true {
		t.Fatalf("trace_sampled = %v, want true", got)
	}
}

func TestTraceFieldsCanBeDisabled(t *testing.T) {
	l, buf := newBufferLogger(t, Config{
		AddCaller:     true,
		AddStacktrace: false,
		Trace:         TraceConfig{Disabled: true},
	})

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:  trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
	})
	ctx := trace.ContextWithSpanContext(context.Background(), sc)

	l.Info(ctx, "trace disabled")

	payload := decodeLogLine(t, buf)
	if _, ok := payload["trace_id"]; ok {
		t.Fatalf("trace_id should not be present when trace is disabled: %#v", payload)
	}
	if _, ok := payload["span_id"]; ok {
		t.Fatalf("span_id should not be present when trace is disabled: %#v", payload)
	}
}

func TestFieldHelpers(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})

	l.Info(context.Background(), "field helpers",
		Uint("uint", 1),
		Uint64("uint64", 2),
		ByteString("bytes_text", []byte("hello")),
		Binary("bytes_raw", []byte("hello")),
		Stringer("stringer", stringerValue("value")),
		NamedErr("cause", errors.New("boom")),
	)

	payload := decodeLogLine(t, buf)
	if got := payload["uint"]; got != float64(1) {
		t.Fatalf("uint = %v, want 1", got)
	}
	if got := payload["uint64"]; got != float64(2) {
		t.Fatalf("uint64 = %v, want 2", got)
	}
	if got := payload["bytes_text"]; got != "hello" {
		t.Fatalf("bytes_text = %v, want hello", got)
	}
	if got := payload["bytes_raw"]; got != "aGVsbG8=" {
		t.Fatalf("bytes_raw = %v, want aGVsbG8=", got)
	}
	if got := payload["stringer"]; got != "value" {
		t.Fatalf("stringer = %v, want value", got)
	}
	if got := payload["cause"]; got != "boom" {
		t.Fatalf("cause = %v, want boom", got)
	}
}

type stringerValue string

func (s stringerValue) String() string {
	return string(s)
}

func TestSetLevelChangesDefaultLogger(t *testing.T) {
	l, buf := newBufferLogger(t, Config{Level: "info", AddCaller: true, AddStacktrace: false})
	old := Default()
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	if err := SetLevel("error"); err != nil {
		t.Fatalf("set level: %v", err)
	}

	Info(context.Background(), "should not appear")
	if buf.Len() != 0 {
		t.Fatalf("info should be suppressed, got %s", buf.String())
	}

	Error(context.Background(), "should appear", errors.New("boom"))
	payload := decodeLogLine(t, buf)
	if got := payload["msg"]; got != "should appear" {
		t.Fatalf("msg = %v, want should appear", got)
	}
}

func TestCallerPointsToBusinessCallSite(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})
	old := Default()
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	emitCallerTestLog()

	payload := decodeLogLine(t, buf)
	caller, _ := payload["caller"].(string)
	if caller == "" {
		t.Fatal("caller is empty")
	}
	if !strings.Contains(caller, "logger_test.go") {
		t.Fatalf("caller = %q, want logger_test.go in path", caller)
	}
}

func emitCallerTestLog() {
	Info(context.Background(), "caller test")
}

func TestInstanceCallerPointsToBusinessCallSite(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})

	emitInstanceCallerTestLog(l)

	payload := decodeLogLine(t, buf)
	caller, _ := payload["caller"].(string)
	if caller == "" {
		t.Fatal("caller is empty")
	}
	if !strings.Contains(caller, "logger_test.go") {
		t.Fatalf("caller = %q, want logger_test.go in path", caller)
	}
}

func emitInstanceCallerTestLog(l *Logger) {
	l.Info(context.Background(), "caller test")
}

func TestValidateConfigRejectsInvalidValues(t *testing.T) {
	tests := []struct {
		name string
		cfg  Config
	}{
		{name: "encoding", cfg: Config{Encoding: "xml"}},
		{name: "output", cfg: Config{Output: OutputConfig{Targets: []string{"socket"}}}},
		{name: "file path", cfg: Config{Output: OutputConfig{Targets: []string{OutputFile}}}},
		{name: "level", cfg: Config{Level: "verbose"}},
		{name: "stacktrace level", cfg: Config{StacktraceLevel: "verbose"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := defaultConfig(tt.cfg)
			if err := validateConfig(cfg); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestHookErrorsAndPanicsAreSwallowed(t *testing.T) {
	called := 0
	wrapped := wrapHooks([]Hook{
		func(entry Entry) error {
			called++
			return fmt.Errorf("hook failed")
		},
		func(entry Entry) error {
			called++
			panic("hook panic")
		},
	})

	for _, hook := range wrapped {
		if err := hook(zapcore.Entry{Level: zapcore.InfoLevel, Message: "hook test"}); err != nil {
			t.Fatalf("hook returned error: %v", err)
		}
	}
	if called != 2 {
		t.Fatalf("called = %d, want 2", called)
	}
}

func TestNormalizeSyncErrorIgnoresEINVAL(t *testing.T) {
	err := &os.PathError{Op: "sync", Path: "/dev/stdout", Err: syscall.EINVAL}
	if got := normalizeSyncError(err); got != nil {
		t.Fatalf("normalizeSyncError = %v, want nil", got)
	}
	if got := normalizeSyncError(errors.New("real sync failure")); got == nil {
		t.Fatal("normalizeSyncError should preserve non-EINVAL errors")
	}
}

func TestHTTPMiddlewareLogsAccessAndInjectsContextLogger(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: true, AddStacktrace: false})
	handler := HTTPMiddleware(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Info(r.Context(), "inside handler")
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	}))

	req := httptest.NewRequest(http.MethodPost, "/users?debug=true", nil)
	req.Header.Set(requestIDHeader, "req-1")
	req.Header.Set("User-Agent", "logger-test")
	req.Header.Set("X-Forwarded-For", "203.0.113.10, 10.0.0.1")
	rec := httptest.NewRecorder()

	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusCreated {
		t.Fatalf("status = %d, want %d", rec.Code, http.StatusCreated)
	}

	lines := decodeLogLines(t, buf)
	if len(lines) != 2 {
		t.Fatalf("log lines = %d, want 2\n%s", len(lines), buf.String())
	}
	if got := lines[0]["request_id"]; got != "req-1" {
		t.Fatalf("handler request_id = %v, want req-1", got)
	}
	access := lines[1]
	if got := access["msg"]; got != "http request" {
		t.Fatalf("access msg = %v, want http request", got)
	}
	if got := access["request_id"]; got != "req-1" {
		t.Fatalf("access request_id = %v, want req-1", got)
	}
	if got := access["method"]; got != http.MethodPost {
		t.Fatalf("method = %v, want POST", got)
	}
	if got := access["path"]; got != "/users" {
		t.Fatalf("path = %v, want /users", got)
	}
	if got := access["status"]; got != float64(http.StatusCreated) {
		t.Fatalf("status = %v, want %d", got, http.StatusCreated)
	}
	if got := access["bytes"]; got != float64(2) {
		t.Fatalf("bytes = %v, want 2", got)
	}
	if got := access["ip"]; got != "203.0.113.10" {
		t.Fatalf("ip = %v, want 203.0.113.10", got)
	}
	if got := access["user_agent"]; got != "logger-test" {
		t.Fatalf("user_agent = %v, want logger-test", got)
	}
}

func TestNewBindsBaseFieldsOptionsAndFileOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	hookCalled := 0

	l, err := New(Config{
		Service:     "user-api",
		Environment: "test",
		Version:     "1.2.3",
		InstanceID:  "instance-1",
		AddCaller:   false,
		Output:      OutputConfig{Targets: []string{OutputFile}},
		File:        FileConfig{Path: path},
		Trace:       TraceConfig{Disabled: true},
		Sampling:    SamplingConfig{Enabled: true, Initial: 10, Thereafter: 10},
		Development: true,
		Encoding:    EncodingJSON,
	}, WithHook(func(entry Entry) error {
		hookCalled++
		if entry.Level != "info" || entry.Message != "new path" {
			t.Fatalf("hook entry = %#v, want info/new path", entry)
		}
		return nil
	}), WithTraceEnabled(false))
	if err != nil {
		t.Fatalf("New: %v", err)
	}

	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:  trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
	})
	l.Info(trace.ContextWithSpanContext(context.Background(), sc), "new path")
	if err := l.Sync(); err != nil {
		t.Fatalf("Sync: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(data), &payload); err != nil {
		t.Fatalf("unmarshal file log: %v\n%s", err, data)
	}
	for key, want := range map[string]string{
		"service":     "user-api",
		"env":         "test",
		"version":     "1.2.3",
		"instance_id": "instance-1",
	} {
		if got := payload[key]; got != want {
			t.Fatalf("%s = %v, want %s", key, got, want)
		}
	}
	if _, ok := payload["trace_id"]; ok {
		t.Fatalf("trace_id should not be present: %#v", payload)
	}
	if hookCalled != 1 {
		t.Fatalf("hookCalled = %d, want 1", hookCalled)
	}
}

func TestInitMustConstructorsAndDefaultSync(t *testing.T) {
	old := Default()
	t.Cleanup(func() { SetDefault(old) })

	path := filepath.Join(t.TempDir(), "default.log")
	cfg := Config{
		AddCaller:     false,
		AddStacktrace: false,
		Output:        OutputConfig{Targets: []string{OutputFile}},
		File:          FileConfig{Path: path},
	}
	if got := MustNew(cfg); got == nil {
		t.Fatal("MustNew returned nil")
	}
	if err := Init(cfg); err != nil {
		t.Fatalf("Init: %v", err)
	}
	MustInit(cfg)

	Info(context.Background(), "default path")
	if err := Sync(); err != nil {
		t.Fatalf("package Sync: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read default log: %v", err)
	}
	if !bytes.Contains(data, []byte("default path")) {
		t.Fatalf("default log does not contain message: %s", data)
	}
}

func TestContextNilFallbacks(t *testing.T) {
	old := Default()
	l, _ := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	if got := NewContext(nil, nil); got == nil {
		t.Fatal("NewContext(nil, nil) returned nil")
	}
	if got := FromContext(nil); got != l {
		t.Fatalf("FromContext(nil) = %p, want default %p", got, l)
	}
	ctx := NewContext(nil, l)
	if got := FromContext(ctx); got != l {
		t.Fatalf("FromContext(ctx) = %p, want %p", got, l)
	}

	SetDefault(nil)
	if got := Default(); got != l {
		t.Fatalf("SetDefault(nil) changed default logger")
	}
}

func TestPackageAndInstanceLevelMethods(t *testing.T) {
	l, buf := newBufferLogger(t, Config{Level: "debug", AddCaller: false, AddStacktrace: false})
	old := Default()
	SetDefault(l)
	t.Cleanup(func() { SetDefault(old) })

	Debug(context.Background(), "package debug")
	Warn(context.Background(), "package warn")
	l.Debug(context.Background(), "instance debug")
	l.Warn(context.Background(), "instance warn")
	l.Error(context.Background(), "instance error", errors.New("boom"))

	lines := decodeLogLines(t, buf)
	if len(lines) != 5 {
		t.Fatalf("log lines = %d, want 5\n%s", len(lines), buf.String())
	}
	want := []string{"debug", "warn", "debug", "warn", "error"}
	for i, payload := range lines {
		if got := payload["level"]; got != want[i] {
			t.Fatalf("line %d level = %v, want %s", i, got, want[i])
		}
	}
	if got := lines[4]["err"]; got != "boom" {
		t.Fatalf("instance error err = %v, want boom", got)
	}
}

func TestSetLevelInvalidDoesNotChangeLevel(t *testing.T) {
	l, buf := newBufferLogger(t, Config{Level: "info", AddCaller: false, AddStacktrace: false})
	if err := l.SetLevel("verbose"); err == nil {
		t.Fatal("expected invalid level error")
	}
	l.Info(context.Background(), "still info")
	payload := decodeLogLine(t, buf)
	if got := payload["msg"]; got != "still info" {
		t.Fatalf("msg = %v, want still info", got)
	}
}

func TestAdditionalFieldHelpers(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})
	at := time.Date(2026, 5, 8, 9, 10, 11, 0, time.UTC)

	l.Info(context.Background(), "more fields",
		Bool("ok", true),
		Float64("ratio", 1.5),
		Duration("cost", 1500*time.Millisecond),
		Time("at", at),
		Any("labels", map[string]string{"team": "core"}),
		Err(errors.New("boom")),
	)

	payload := decodeLogLine(t, buf)
	if got := payload["ok"]; got != true {
		t.Fatalf("ok = %v, want true", got)
	}
	if got := payload["ratio"]; got != 1.5 {
		t.Fatalf("ratio = %v, want 1.5", got)
	}
	if got := payload["cost"]; got != float64(1500) {
		t.Fatalf("cost = %v, want 1500", got)
	}
	if got := payload["at"]; got != "2026-05-08T09:10:11.000Z" {
		t.Fatalf("at = %v, want ISO8601 time", got)
	}
	if labels, ok := payload["labels"].(map[string]any); !ok || labels["team"] != "core" {
		t.Fatalf("labels = %#v, want team=core", payload["labels"])
	}
	if got := payload["err"]; got != "boom" {
		t.Fatalf("err = %v, want boom", got)
	}
}

func TestConsoleEncodingDevelopmentAndCallerStacktrace(t *testing.T) {
	consoleLog, consoleBuf := newBufferLogger(t, Config{
		Encoding:      EncodingConsole,
		Development:   true,
		AddCaller:     false,
		AddStacktrace: false,
	})
	consoleLog.Info(context.Background(), "console message")
	if got := consoleBuf.String(); !strings.Contains(got, "console message") || !strings.Contains(got, "INFO") {
		t.Fatalf("console output = %q, want message and INFO", got)
	}

	noCallerLog, noCallerBuf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})
	noCallerLog.Info(context.Background(), "no caller")
	if _, ok := decodeLogLine(t, noCallerBuf)["caller"]; ok {
		t.Fatal("caller should not be present when AddCaller=false")
	}

	stackLog, stackBuf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: true, StacktraceLevel: "error"})
	stackLog.Info(context.Background(), "no stack")
	stackLog.Error(context.Background(), "with stack", errors.New("boom"))
	lines := decodeLogLines(t, stackBuf)
	if _, ok := lines[0]["stacktrace"]; ok {
		t.Fatalf("info log should not contain stacktrace: %#v", lines[0])
	}
	if stack, _ := lines[1]["stacktrace"].(string); !strings.Contains(stack, "TestConsoleEncodingDevelopmentAndCallerStacktrace") {
		t.Fatalf("stacktrace = %q, want test frame", stack)
	}
}

func TestSamplingSamplesDebugInfoOnly(t *testing.T) {
	l, buf := newBufferLogger(t, Config{
		Level:         "debug",
		AddCaller:     false,
		AddStacktrace: false,
		Sampling: SamplingConfig{
			Enabled:    true,
			Initial:    1,
			Thereafter: 1000,
			Tick:       time.Hour,
		},
	})

	for i := 0; i < 5; i++ {
		l.Info(context.Background(), "sampled info")
		l.Warn(context.Background(), "unsampled warn")
	}

	lines := decodeLogLines(t, buf)
	info, warn := 0, 0
	for _, payload := range lines {
		switch payload["level"] {
		case "info":
			info++
		case "warn":
			warn++
		}
	}
	if info != 1 {
		t.Fatalf("info lines = %d, want 1", info)
	}
	if warn != 5 {
		t.Fatalf("warn lines = %d, want 5", warn)
	}
}

func TestTraceInvalidAndUnsampledContexts(t *testing.T) {
	l, buf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})

	l.Info(nil, "nil context")
	l.Info(context.Background(), "no span")
	sc := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{0x01, 0x02, 0x03, 0x04, 0x05, 0x06, 0x07, 0x08, 0x09, 0x0a, 0x0b, 0x0c, 0x0d, 0x0e, 0x0f, 0x10},
		SpanID:  trace.SpanID{0x11, 0x12, 0x13, 0x14, 0x15, 0x16, 0x17, 0x18},
	})
	l.Info(trace.ContextWithSpanContext(context.Background(), sc), "unsampled span")

	lines := decodeLogLines(t, buf)
	for i := 0; i < 2; i++ {
		if _, ok := lines[i]["trace_id"]; ok {
			t.Fatalf("line %d should not contain trace_id: %#v", i, lines[i])
		}
	}
	if got := lines[2]["trace_id"]; got != sc.TraceID().String() {
		t.Fatalf("trace_id = %v, want %s", got, sc.TraceID().String())
	}
	if _, ok := lines[2]["trace_sampled"]; ok {
		t.Fatalf("unsampled span should not contain trace_sampled: %#v", lines[2])
	}
}

func TestBuildWriteSyncerTargets(t *testing.T) {
	cfg := defaultConfig(Config{
		Output: OutputConfig{Targets: []string{OutputStdout, OutputStderr, OutputFile}},
		File:   FileConfig{Path: filepath.Join(t.TempDir(), "multi.log")},
	})
	ws := buildWriteSyncer(cfg)
	if _, err := ws.Write([]byte("multi target\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := normalizeSyncError(ws.Sync()); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

func TestHTTPMiddlewareErrorPanicAndFallbacks(t *testing.T) {
	t.Run("server error logs warn without request id", func(t *testing.T) {
		l, buf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})
		handler := HTTPMiddleware(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}))
		req := httptest.NewRequest(http.MethodGet, "/fail", nil)
		req.Header.Set("X-Real-IP", "198.51.100.7")
		handler.ServeHTTP(httptest.NewRecorder(), req)

		payload := decodeLogLine(t, buf)
		if got := payload["level"]; got != "warn" {
			t.Fatalf("level = %v, want warn", got)
		}
		if got := payload["ip"]; got != "198.51.100.7" {
			t.Fatalf("ip = %v, want X-Real-IP", got)
		}
		if _, ok := payload["request_id"]; ok {
			t.Fatalf("request_id should not be present: %#v", payload)
		}
	})

	t.Run("panic logs internal server error and re-panics", func(t *testing.T) {
		l, buf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})
		handler := HTTPMiddleware(l, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			panic("boom")
		}))
		defer func() {
			if recovered := recover(); recovered == nil {
				t.Fatal("expected panic")
			}
			payload := decodeLogLine(t, buf)
			if got := payload["status"]; got != float64(http.StatusInternalServerError) {
				t.Fatalf("status = %v, want 500", got)
			}
			if got := payload["level"]; got != "warn" {
				t.Fatalf("level = %v, want warn", got)
			}
		}()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/panic", nil))
	})

	t.Run("nil next uses not found handler", func(t *testing.T) {
		l, buf := newBufferLogger(t, Config{AddCaller: false, AddStacktrace: false})
		handler := HTTPMiddleware(l, nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/missing", nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
		payload := decodeLogLine(t, buf)
		if got := payload["status"]; got != float64(http.StatusNotFound) {
			t.Fatalf("logged status = %v, want 404", got)
		}
	})
}

func TestHTTPResponseWriterOptionalInterfaces(t *testing.T) {
	base := httptest.NewRecorder()
	rw := &httpResponseWriter{ResponseWriter: base, status: http.StatusOK}

	if got := rw.Unwrap(); got != base {
		t.Fatalf("Unwrap = %p, want %p", got, base)
	}
	rw.WriteHeader(http.StatusCreated)
	rw.WriteHeader(http.StatusAccepted)
	if rw.status != http.StatusCreated {
		t.Fatalf("status = %d, want 201", rw.status)
	}
	if _, _, err := rw.Hijack(); !errors.Is(err, http.ErrNotSupported) {
		t.Fatalf("Hijack error = %v, want ErrNotSupported", err)
	}
	if err := rw.Push("/asset.js", nil); !errors.Is(err, http.ErrNotSupported) {
		t.Fatalf("Push error = %v, want ErrNotSupported", err)
	}

	flusher := &flushRecorder{ResponseRecorder: httptest.NewRecorder()}
	rw = &httpResponseWriter{ResponseWriter: flusher, status: http.StatusOK}
	rw.Flush()
	if !flusher.flushed {
		t.Fatal("Flush did not call underlying flusher")
	}
}

type flushRecorder struct {
	*httptest.ResponseRecorder
	flushed bool
}

func (r *flushRecorder) Flush() {
	r.flushed = true
}

func TestClientIPRemoteAddrFallback(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	if got := clientIP(req); got != "192.0.2.10" {
		t.Fatalf("clientIP = %q, want host without port", got)
	}

	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "bad-remote-addr"
	if got := clientIP(req); got != "bad-remote-addr" {
		t.Fatalf("clientIP = %q, want raw remote addr", got)
	}
}

func TestConcurrentLoggingAndLevelChanges(t *testing.T) {
	l, _ := newBufferLogger(t, Config{Level: "debug", AddCaller: false, AddStacktrace: false})

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				l.Info(context.Background(), "concurrent", Int("id", id), Int("n", j))
			}
		}(i)
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		levels := []string{"debug", "info", "warn", "error"}
		for i := 0; i < 100; i++ {
			if err := l.SetLevel(levels[i%len(levels)]); err != nil {
				t.Errorf("SetLevel: %v", err)
			}
		}
	}()
	wg.Wait()
}

func TestNilLoggerMethods(t *testing.T) {
	var l *Logger
	l.Debug(context.Background(), "nil debug")
	l.Info(context.Background(), "nil info")
	l.Warn(context.Background(), "nil warn")
	l.Error(context.Background(), "nil error", errors.New("boom"))
	if err := l.Sync(); err != nil {
		t.Fatalf("nil Sync = %v, want nil", err)
	}
	if err := l.SetLevel("info"); err != nil {
		t.Fatalf("nil SetLevel = %v", err)
	}
	if got := l.With(String("k", "v")); got == nil {
		t.Fatal("nil With returned nil")
	}
}

func TestNormalizeSyncErrorNil(t *testing.T) {
	if err := normalizeSyncError(nil); err != nil {
		t.Fatalf("normalizeSyncError(nil) = %v, want nil", err)
	}
}

func TestDefaultFallbackWhenPointerEmpty(t *testing.T) {
	old := defaultLogger.Swap(nil)
	t.Cleanup(func() { defaultLogger.Store(old) })

	if got := Default(); got == nil {
		t.Fatal("Default returned nil")
	}
}

func TestSyncWriterErrorOutput(t *testing.T) {
	l := &Logger{zap: zap.New(zapcore.NewCore(buildEncoder(defaultConfig(Config{})), zapcore.AddSync(io.Discard), zapcore.InfoLevel)), level: zap.NewAtomicLevelAt(zapcore.InfoLevel)}
	if err := l.Sync(); err != nil {
		t.Fatalf("Sync with discard writer = %v", err)
	}
}
