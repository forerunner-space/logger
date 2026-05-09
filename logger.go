package logger

import (
	"context"
	"errors"
	"sync/atomic"
	"syscall"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// Logger 是日志实例，内部封装 zap.Logger、动态等级和 trace 注入开关。
// 调用方可以通过 With 派生带稳定字段的 logger，避免每条日志重复传字段。
type Logger struct {
	// zap 是底层日志实现，不对外暴露，保持公共 API 与 zap 解耦。
	zap *zap.Logger
	// level 是 zap.AtomicLevel，所有 core 共享它以支持运行时动态调级。
	level zap.AtomicLevel
	// traceFields 控制是否从 context 中自动附加 trace_id/span_id。
	traceFields bool
}

// defaultLogger 保存包级默认 Logger。
// 使用 atomic.Pointer 是为了允许 Init/SetDefault 在运行期安全替换默认实例，
// 同时让高频日志调用只做一次无锁读取。
var defaultLogger atomic.Pointer[Logger]

func init() {
	// 包加载时提供一个保守可用的默认 logger，避免调用方忘记初始化时丢日志。
	// 如果初始化失败，则降级为 nop logger，保证 Default 始终返回非 nil。
	l, err := New(Config{AddCaller: true, AddStacktrace: true})
	if err != nil {
		zl := zap.NewNop()
		l = &Logger{zap: zl, level: zap.NewAtomicLevelAt(zapcore.InfoLevel), traceFields: true}
	}
	defaultLogger.Store(l)
}

// New 根据配置创建独立 Logger 实例。
// 它不会替换包级默认 logger；如果希望启动时初始化全局 logger，应使用 Init/MustInit。
// New 更适合测试、多实例、组件级日志隔离或临时 logger。
func New(cfg Config, opts ...Option) (*Logger, error) {
	cfg = defaultConfig(cfg)
	if err := validateConfig(cfg); err != nil {
		return nil, err
	}

	parsedLevel, err := parseLevel(cfg.Level)
	if err != nil {
		return nil, err
	}
	level := zap.NewAtomicLevelAt(parsedLevel)
	encoder := buildEncoder(cfg)
	writer := buildWriteSyncer(cfg)

	core := buildCore(encoder, writer, level, cfg)
	o := options{}
	for _, opt := range opts {
		if opt != nil {
			opt(&o)
		}
	}
	for _, hook := range wrapHooks(o.hooks) {
		core = zapcore.RegisterHooks(core, hook)
	}

	zapOpts := []zap.Option{zap.ErrorOutput(writer)}
	if cfg.Development {
		zapOpts = append(zapOpts, zap.Development())
	}
	if cfg.AddCaller {
		zapOpts = append(zapOpts, zap.AddCaller(), zap.AddCallerSkip(2))
	}
	if cfg.AddStacktrace {
		stackLevel, _ := parseLevel(cfg.StacktraceLevel)
		zapOpts = append(zapOpts, zap.AddStacktrace(stackLevel))
	}

	// 基础字段会绑定到 logger 上，后续每条日志都会自动携带。
	baseFields := make([]zap.Field, 0, 4)
	if cfg.Service != "" {
		baseFields = append(baseFields, zap.String("service", cfg.Service))
	}
	if cfg.Environment != "" {
		baseFields = append(baseFields, zap.String("env", cfg.Environment))
	}
	if cfg.Version != "" {
		baseFields = append(baseFields, zap.String("version", cfg.Version))
	}
	if cfg.InstanceID != "" {
		baseFields = append(baseFields, zap.String("instance_id", cfg.InstanceID))
	}

	zl := zap.New(core, zapOpts...)
	if len(baseFields) > 0 {
		zl = zl.With(baseFields...)
	}

	traceFields := cfg.Trace.Enabled
	if o.traceEnabled != nil {
		traceFields = *o.traceEnabled
	}

	return &Logger{zap: zl, level: level, traceFields: traceFields}, nil
}

// MustNew 与 New 相同，但初始化失败时 panic。
// 注意：MustNew 只返回独立 Logger，不会修改包级默认 logger；返回值通常需要保存。
func MustNew(cfg Config, opts ...Option) *Logger {
	l, err := New(cfg, opts...)
	if err != nil {
		panic(err)
	}
	return l
}

// Init 创建 logger 并替换包级默认 logger。
// 应用启动阶段希望后续 logger.Info/logger.Default 全局可用时，通常使用 Init。
func Init(cfg Config, opts ...Option) error {
	l, err := New(cfg, opts...)
	if err != nil {
		return err
	}
	SetDefault(l)
	return nil
}

// MustInit 与 Init 相同，但初始化失败时 panic，适合 main/init 阶段快速失败。
func MustInit(cfg Config, opts ...Option) {
	if err := Init(cfg, opts...); err != nil {
		panic(err)
	}
}

// Default 返回当前包级默认 logger。默认 logger 始终非 nil。
// 调用方可以直接使用 Default().With(...) 派生模块 logger。
func Default() *Logger {
	if l := defaultLogger.Load(); l != nil {
		return l
	}
	return MustNew(Config{})
}

// SetDefault 替换包级默认 logger。传入 nil 时不会修改当前默认值。
// 主要用于框架初始化、测试隔离或将外部构造好的 Logger 设为全局实例。
func SetDefault(l *Logger) {
	if l == nil {
		return
	}
	defaultLogger.Store(l)
}

// Debug 使用 context 中的 request-scoped logger 或默认 logger 写 debug 日志。
func Debug(ctx context.Context, msg string, fields ...Field) {
	FromContext(ctx).log(ctx, zapcore.DebugLevel, msg, fieldsToZap(fields))
}

// Info 使用 context 中的 request-scoped logger 或默认 logger 写 info 日志。
func Info(ctx context.Context, msg string, fields ...Field) {
	FromContext(ctx).log(ctx, zapcore.InfoLevel, msg, fieldsToZap(fields))
}

// Warn 使用 context 中的 request-scoped logger 或默认 logger 写 warn 日志。
func Warn(ctx context.Context, msg string, fields ...Field) {
	FromContext(ctx).log(ctx, zapcore.WarnLevel, msg, fieldsToZap(fields))
}

// Error 使用 context 中的 request-scoped logger 或默认 logger 写 error 日志。
// err 会固定输出为 err 字段，保证错误字段命名统一。
func Error(ctx context.Context, msg string, err error, fields ...Field) {
	FromContext(ctx).log(ctx, zapcore.ErrorLevel, msg, appendZapField(fields, zap.NamedError("err", err)))
}

// SetLevel 修改默认 logger 的动态日志等级。
func SetLevel(level string) error {
	return Default().SetLevel(level)
}

// Sync 刷新默认 logger 的缓冲输出。应用退出前建议调用。
func Sync() error {
	return Default().Sync()
}

// Debug 写入当前 Logger 实例的 debug 日志。
func (l *Logger) Debug(ctx context.Context, msg string, fields ...Field) {
	l.log(ctx, zapcore.DebugLevel, msg, fieldsToZap(fields))
}

// Info 写入当前 Logger 实例的 info 日志。
func (l *Logger) Info(ctx context.Context, msg string, fields ...Field) {
	l.log(ctx, zapcore.InfoLevel, msg, fieldsToZap(fields))
}

// Warn 写入当前 Logger 实例的 warn 日志。
func (l *Logger) Warn(ctx context.Context, msg string, fields ...Field) {
	l.log(ctx, zapcore.WarnLevel, msg, fieldsToZap(fields))
}

// Error 写入当前 Logger 实例的 error 日志，并统一使用 err 字段保存错误。
func (l *Logger) Error(ctx context.Context, msg string, err error, fields ...Field) {
	l.log(ctx, zapcore.ErrorLevel, msg, appendZapField(fields, zap.NamedError("err", err)))
}

// With 派生一个携带稳定字段的新 Logger。
// 适合绑定 module、action、request_id 等重复字段，减少业务调用噪音。
func (l *Logger) With(fields ...Field) *Logger {
	if l == nil {
		l = Default()
	}
	return &Logger{
		zap:         l.zap.With(fieldsToZap(fields)...),
		level:       l.level,
		traceFields: l.traceFields,
	}
}

// Sync 刷新当前 Logger 实例的缓冲输出。
func (l *Logger) Sync() error {
	if l == nil || l.zap == nil {
		return nil
	}
	return normalizeSyncError(l.zap.Sync())
}

// SetLevel 修改当前 Logger 实例的动态日志等级。
func (l *Logger) SetLevel(level string) error {
	if l == nil {
		l = Default()
	}
	parsed, err := parseLevel(level)
	if err != nil {
		return err
	}
	l.level.SetLevel(parsed)
	return nil
}

// log 是所有日志方法的热路径。先通过 Check 避免 disabled level 下的额外成本，
// 再为实际会写出的日志注入 trace 字段。
func (l *Logger) log(ctx context.Context, level zapcore.Level, msg string, fields []zap.Field) {
	if l == nil || l.zap == nil {
		l = Default()
	}
	if ce := l.zap.Check(level, msg); ce != nil {
		if l.traceFields {
			fields = appendTraceFields(ctx, fields)
		}
		ce.Write(fields...)
	}
}

// buildCore 构建 zap core。
// 启用 sampling 时将 debug/info 放入采样 core，将 warn 及以上放入非采样 core，
// 这样高频普通日志可以降噪，而故障排查需要的关键日志不会被丢弃。
func buildCore(encoder zapcore.Encoder, writer zapcore.WriteSyncer, level zap.AtomicLevel, cfg Config) zapcore.Core {
	if !cfg.Sampling.Enabled {
		return zapcore.NewCore(encoder, writer, level)
	}

	lowLevel := zap.LevelEnablerFunc(func(lvl zapcore.Level) bool {
		return level.Enabled(lvl) && lvl <= zapcore.InfoLevel
	})
	highLevel := zap.LevelEnablerFunc(func(lvl zapcore.Level) bool {
		return level.Enabled(lvl) && lvl >= zapcore.WarnLevel
	})

	lowCore := zapcore.NewCore(encoder, writer, lowLevel)
	lowCore = zapcore.NewSamplerWithOptions(lowCore, cfg.Sampling.Tick, cfg.Sampling.Initial, cfg.Sampling.Thereafter)
	highCore := zapcore.NewCore(encoder, writer, highLevel)
	return zapcore.NewTee(lowCore, highCore)
}

// normalizeSyncError 过滤 stdout/stderr 在部分平台上 Sync 返回的无害 EINVAL。
// zap 对标准输出调用 Sync 时可能触发该错误；应用退出时不应因此误判为日志刷新失败。
func normalizeSyncError(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, syscall.EINVAL) {
		return nil
	}
	return err
}
