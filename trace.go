package logger

import (
	"context"

	"go.opentelemetry.io/otel/trace"
	"go.uber.org/zap"
)

// appendTraceFields 从 context 只读提取 OpenTelemetry span context。
// 这里不会创建 span，也不会初始化 OTel exporter，只负责日志字段关联。
func appendTraceFields(ctx context.Context, fs []zap.Field) []zap.Field {
	if ctx == nil {
		return fs
	}
	spanCtx := trace.SpanContextFromContext(ctx)
	if !spanCtx.IsValid() {
		return fs
	}

	withTrace := make([]zap.Field, 0, len(fs)+3)
	withTrace = append(withTrace,
		zap.String("trace_id", spanCtx.TraceID().String()),
		zap.String("span_id", spanCtx.SpanID().String()),
	)
	if spanCtx.TraceFlags().IsSampled() {
		withTrace = append(withTrace, zap.Bool("trace_sampled", true))
	}
	withTrace = append(withTrace, fs...)
	return withTrace
}
