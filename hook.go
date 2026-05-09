package logger

import "go.uber.org/zap/zapcore"

// Hook 是日志写入后的轻量观察函数，可用于计数、告警或审计复制。
// Hook 不应在请求路径中执行阻塞 I/O；错误和 panic 会被 logger 吞掉。
type Hook func(entry Entry) error

// Entry 是传递给 Hook 的最小日志事件视图。
type Entry struct {
	// Level 是日志等级字符串。
	Level string
	// Message 是日志消息。
	Message string
	// Caller 是调用方位置，格式由 zap caller encoder 决定。
	Caller string
}

// wrapHooks 将公共 Hook 转换为 zap hook，并保证 hook 异常不影响主日志链路。
func wrapHooks(hooks []Hook) []func(zapcore.Entry) error {
	if len(hooks) == 0 {
		return nil
	}
	wrapped := make([]func(zapcore.Entry) error, 0, len(hooks))
	for _, hook := range hooks {
		h := hook
		wrapped = append(wrapped, func(entry zapcore.Entry) (err error) {
			defer func() {
				if recover() != nil {
					err = nil
				}
			}()
			_ = h(Entry{
				Level:   levelString(entry.Level),
				Message: entry.Message,
				Caller:  entry.Caller.TrimmedPath(),
			})
			return nil
		})
	}
	return wrapped
}
