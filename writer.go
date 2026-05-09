package logger

import (
	"os"
	"strings"

	"go.uber.org/zap/zapcore"
	"gopkg.in/natefinch/lumberjack.v2"
)

// buildWriteSyncer 根据输出配置构建写入目标。多个 target 会被合并写入。
func buildWriteSyncer(cfg Config) zapcore.WriteSyncer {
	sinks := make([]zapcore.WriteSyncer, 0, len(cfg.Output.Targets))
	for _, target := range cfg.Output.Targets {
		switch strings.ToLower(target) {
		case OutputStdout:
			sinks = append(sinks, zapcore.AddSync(os.Stdout))
		case OutputStderr:
			sinks = append(sinks, zapcore.AddSync(os.Stderr))
		case OutputFile:
			sinks = append(sinks, zapcore.AddSync(&lumberjack.Logger{
				Filename:   cfg.File.Path,
				MaxSize:    cfg.File.MaxSize,
				MaxBackups: cfg.File.MaxBackups,
				MaxAge:     cfg.File.MaxAge,
				Compress:   cfg.File.Compress,
			}))
		}
	}
	return zapcore.Lock(zapcore.NewMultiWriteSyncer(sinks...))
}

// buildEncoder 构建 zap encoder，并统一时间、等级、caller、duration 的编码格式。
func buildEncoder(cfg Config) zapcore.Encoder {
	encCfg := zapcore.EncoderConfig{
		TimeKey:        "ts",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		FunctionKey:    "",
		MessageKey:     "msg",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.MillisDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}
	if cfg.Development {
		encCfg.EncodeLevel = zapcore.CapitalColorLevelEncoder
	}
	if strings.ToLower(cfg.Encoding) == EncodingConsole {
		return zapcore.NewConsoleEncoder(encCfg)
	}
	return zapcore.NewJSONEncoder(encCfg)
}
