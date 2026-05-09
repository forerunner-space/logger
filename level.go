package logger

import (
	"fmt"
	"strings"

	"go.uber.org/zap/zapcore"
)

// parseLevel 将字符串等级解析为 zapcore.Level，并统一包装错误信息。
func parseLevel(level string) (zapcore.Level, error) {
	var zl zapcore.Level
	if err := zl.UnmarshalText([]byte(strings.ToLower(level))); err != nil {
		return zl, fmt.Errorf("logger: invalid level %q: %w", level, err)
	}
	return zl, nil
}

// levelString 返回日志等级的标准字符串形式。
func levelString(level zapcore.Level) string {
	return level.String()
}
