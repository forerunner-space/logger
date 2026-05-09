// Package logger 提供一个 context-first 的结构化日志 SDK。
//
// 包级函数会使用默认 logger，并优先使用 NewContext 注入到 context 中的
// request-scoped logger：
//
//	logger.Info(ctx, "create user")
//
// 对 module、action、request_id 这类稳定字段，推荐先绑定再复用：
//
//	userLog := logger.Default().With(fields.Module("user"))
//	userLog.Info(ctx, "create user")
//
// zap 是内部实现细节，公共 API 不直接暴露 zap.Logger 或 zap.Field。
package logger
