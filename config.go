package logger

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// EncodingJSON 表示使用 JSON encoder，适合生产环境和日志采集系统。
	EncodingJSON = "json"
	// EncodingConsole 表示使用 console encoder，适合本地开发调试。
	EncodingConsole = "console"

	// OutputStdout 表示输出到标准输出，容器环境推荐使用该目标。
	OutputStdout = "stdout"
	// OutputStderr 表示输出到标准错误。
	OutputStderr = "stderr"
	// OutputFile 表示输出到本地文件，并可配合 FileConfig 做切割。
	OutputFile = "file"
)

// Config 描述 logger 的核心行为。零值配置会被 defaultConfig 补全，
// 因此调用方可以从 logger.Config{} 开始，只覆盖关心的字段。
type Config struct {
	// Level 是日志等级，支持 debug/info/warn/error/dpanic/panic/fatal。
	Level string
	// Encoding 是日志编码格式，支持 json 和 console。
	Encoding string
	// Development 开启 zap development 行为，主要用于本地开发。
	Development bool

	// Service 是服务名，会作为基础字段写入每条日志。
	Service string
	// Environment 是运行环境，例如 dev/staging/prod。
	Environment string
	// Version 是应用版本，便于按发布版本排查问题。
	Version string
	// InstanceID 是实例标识，便于在多副本场景定位具体实例。
	InstanceID string

	// Output 配置日志输出目标。
	Output OutputConfig
	// File 配置 file 输出目标的路径和切割策略。
	File FileConfig
	// Sampling 配置高频日志采样，默认关闭。
	Sampling SamplingConfig
	// Trace 配置是否从 context 中自动注入 OpenTelemetry trace 字段。
	Trace TraceConfig

	// AddCaller 控制是否输出调用方文件和行号。
	AddCaller bool
	// AddStacktrace 控制是否在指定等级及以上输出 stacktrace。
	AddStacktrace bool
	// StacktraceLevel 是输出 stacktrace 的最低等级，默认 error。
	StacktraceLevel string
}

// OutputConfig 描述日志输出目标。Targets 为空时默认输出到 stdout。
type OutputConfig struct {
	// Targets 是输出目标列表，支持 stdout、stderr、file。
	Targets []string
}

// FileConfig 描述本地日志文件和 lumberjack 切割参数。
type FileConfig struct {
	// Path 是日志文件路径，启用 file 输出时必填。
	Path string
	// MaxSize 是单个日志文件最大体积，单位 MB。
	MaxSize int
	// MaxBackups 是最多保留的旧日志文件数量。
	MaxBackups int
	// MaxAge 是旧日志文件最长保留天数。
	MaxAge int
	// Compress 控制是否压缩切割后的旧日志文件。
	Compress bool
}

// SamplingConfig 描述 debug/info 高频日志采样策略。
// warn/error 默认不采样，避免关键错误日志被丢弃。
type SamplingConfig struct {
	// Enabled 控制是否启用采样。
	Enabled bool
	// Initial 表示每个采样周期内先完整保留的日志条数。
	Initial int
	// Thereafter 表示超过 Initial 后每 N 条保留一条。
	Thereafter int
	// Tick 是采样周期，默认 1 秒。
	Tick time.Duration
}

// TraceConfig 描述 trace 字段自动注入策略。
type TraceConfig struct {
	// Enabled 控制是否从 context 读取 OTel span context 并注入 trace_id/span_id。
	// 零值 Config 会默认开启 trace 注入。
	Enabled bool
	// Disabled 显式关闭 trace 注入。由于 bool 零值无法区分“未设置”和“显式 false”，
	// 需要关闭默认 trace 注入时应设置 Disabled，或使用 WithTraceEnabled(false)。
	Disabled bool
}

// Option 是 New/Init 的扩展选项，用于少量不适合放入 Config 的能力。
type Option func(*options)

type options struct {
	// hooks 是通过 WithHook 注入的日志观察函数，会在 zap core 写入后触发。
	hooks []Hook
	// traceEnabled 记录调用方是否通过 Option 显式覆盖 trace 注入开关。
	// 使用指针是为了区分“未设置”和“显式设置为 false”。
	traceEnabled *bool
}

// WithHook 注册日志写入后的轻量观察函数。
// Hook 只适合做计数、审计信号等轻量操作，不应执行阻塞 I/O。
func WithHook(h Hook) Option {
	return func(o *options) {
		if h != nil {
			o.hooks = append(o.hooks, h)
		}
	}
}

// WithTraceEnabled 覆盖 Config.Trace.Enabled/Disabled 的最终结果。
// 常用于测试、性能敏感路径，或需要临时关闭 context trace 字段注入的场景。
func WithTraceEnabled(enabled bool) Option {
	return func(o *options) {
		o.traceEnabled = &enabled
	}
}

// defaultConfig 为零值配置填充保守默认值，默认面向容器环境输出 stdout。
func defaultConfig(cfg Config) Config {
	if cfg.Level == "" {
		cfg.Level = "info"
	}
	if cfg.Encoding == "" {
		cfg.Encoding = EncodingJSON
	}
	if len(cfg.Output.Targets) == 0 {
		cfg.Output.Targets = []string{OutputStdout}
	}
	if cfg.File.MaxSize == 0 {
		cfg.File.MaxSize = 100
	}
	if cfg.File.MaxAge == 0 {
		cfg.File.MaxAge = 30
	}
	if cfg.File.MaxBackups == 0 {
		cfg.File.MaxBackups = 10
	}
	if cfg.Sampling.Initial == 0 {
		cfg.Sampling.Initial = 100
	}
	if cfg.Sampling.Thereafter == 0 {
		cfg.Sampling.Thereafter = 100
	}
	if cfg.Sampling.Tick == 0 {
		cfg.Sampling.Tick = time.Second
	}
	if cfg.StacktraceLevel == "" {
		cfg.StacktraceLevel = "error"
	}
	if cfg.Trace.Disabled {
		cfg.Trace.Enabled = false
	} else {
		cfg.Trace.Enabled = true
	}
	return cfg
}

// validateConfig 校验配置合法性，避免初始化后才在写日志路径暴露错误。
func validateConfig(cfg Config) error {
	switch strings.ToLower(cfg.Encoding) {
	case EncodingJSON, EncodingConsole:
	default:
		return fmt.Errorf("logger: unsupported encoding %q", cfg.Encoding)
	}

	for _, target := range cfg.Output.Targets {
		switch strings.ToLower(target) {
		case OutputStdout, OutputStderr:
		case OutputFile:
			if cfg.File.Path == "" {
				return errors.New("logger: file output requires file path")
			}
		default:
			return fmt.Errorf("logger: unsupported output target %q", target)
		}
	}

	if _, err := parseLevel(cfg.Level); err != nil {
		return err
	}
	if _, err := parseLevel(cfg.StacktraceLevel); err != nil {
		return err
	}

	return nil
}
