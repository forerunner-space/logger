package logger

import "context"

// contextKey 是包内私有 key，避免与业务代码或其他库的 context key 冲突。
type contextKey struct{}

// NewContext 返回携带 Logger 的派生 context。
// 它主要用于 middleware、adapter、测试和请求入口，不推荐业务代码频繁调用。
func NewContext(ctx context.Context, l *Logger) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	if l == nil {
		return ctx
	}
	return context.WithValue(ctx, contextKey{}, l)
}

// FromContext 从 context 中读取 request-scoped logger。
// 如果没有注入 logger，则返回包级默认 logger，保证调用方无需处理 nil。
func FromContext(ctx context.Context) *Logger {
	if ctx == nil {
		return Default()
	}
	if l, ok := ctx.Value(contextKey{}).(*Logger); ok && l != nil {
		return l
	}
	return Default()
}
