// Package fields 提供一组固定命名的业务字段构造器。
// 这些 helper 用于在不同服务之间统一 request_id、trace_id、module、cost_ms 等常见字段名，
// 避免调用方在各处手写字符串导致日志检索口径不一致。
package fields

import (
	"time"

	"github.com/forerunner-space/logger"
)

// TraceID 构造链路 ID 字段，字段名固定为 trace_id。
func TraceID(id string) logger.Field {
	return logger.String("trace_id", id)
}

// SpanID 构造 span ID 字段，字段名固定为 span_id。
func SpanID(id string) logger.Field {
	return logger.String("span_id", id)
}

// RequestID 构造请求 ID 字段，字段名固定为 request_id。
func RequestID(id string) logger.Field {
	return logger.String("request_id", id)
}

// CorrelationID 构造跨系统关联 ID 字段，字段名固定为 correlation_id。
func CorrelationID(id string) logger.Field {
	return logger.String("correlation_id", id)
}

// UID 构造用户 ID 字段，字段名固定为 uid。
func UID(uid int64) logger.Field {
	return logger.Int64("uid", uid)
}

// Module 构造模块字段，适合通过 logger.With 绑定一次后复用。
func Module(module string) logger.Field {
	return logger.String("module", module)
}

// Action 构造业务动作字段，例如 create/update/delete。
func Action(action string) logger.Field {
	return logger.String("action", action)
}

// CostMS 构造毫秒耗时字段，字段名固定为 cost_ms。
func CostMS(ms int64) logger.Field {
	return logger.Int64("cost_ms", ms)
}

// Cost 根据 time.Duration 构造毫秒耗时字段，字段名固定为 cost_ms。
func Cost(duration time.Duration) logger.Field {
	return logger.Int64("cost_ms", duration.Milliseconds())
}

// Method 构造 HTTP method 字段。
func Method(method string) logger.Field {
	return logger.String("method", method)
}

// Path 构造请求路径字段。
func Path(path string) logger.Field {
	return logger.String("path", path)
}

// IP 构造客户端 IP 字段，字段名固定为 ip。
func IP(ip string) logger.Field {
	return logger.String("ip", ip)
}

// UserAgent 构造 HTTP User-Agent 字段。
func UserAgent(userAgent string) logger.Field {
	return logger.String("user_agent", userAgent)
}

// Status 构造状态码字段，通常用于 HTTP access log。
func Status(code int) logger.Field {
	return logger.Int("status", code)
}

// Err 构造统一命名的错误字段，字段名固定为 err。
func Err(err error) logger.Field {
	return logger.Err(err)
}

// NamedErr 构造指定字段名的错误字段。
func NamedErr(key string, err error) logger.Field {
	return logger.NamedErr(key, err)
}
