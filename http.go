package logger

import (
	"bufio"
	"net"
	"net/http"
	"strings"
	"time"
)

// requestIDHeader 是 HTTP middleware 默认识别的请求 ID 头。
// 读取到该头时会绑定为 request_id 字段，并随 request-scoped logger 传入下游。
const requestIDHeader = "X-Request-ID"

// HTTPMiddleware 记录一条紧凑的 HTTP access log，并将 request-scoped logger 注入请求 context。
// 如果请求携带 X-Request-ID，会自动绑定为 request_id，后续 logger.Info(r.Context(), ...)
// 等包级调用都会复用这个请求级 logger。
func HTTPMiddleware(l *Logger, next http.Handler) http.Handler {
	if l == nil {
		l = Default()
	}
	if next == nil {
		next = http.NotFoundHandler()
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rw := &httpResponseWriter{ResponseWriter: w, status: http.StatusOK}

		reqLog := l
		if requestID := r.Header.Get(requestIDHeader); requestID != "" {
			reqLog = l.With(String("request_id", requestID))
		}
		r = r.WithContext(NewContext(r.Context(), reqLog))

		defer func() {
			if recovered := recover(); recovered != nil {
				if !rw.wrote {
					rw.status = http.StatusInternalServerError
				}
				logHTTPRequest(reqLog, r, rw, start)
				panic(recovered)
			}
			logHTTPRequest(reqLog, r, rw, start)
		}()

		next.ServeHTTP(rw, r)
	})
}

// httpResponseWriter 包装 http.ResponseWriter，用于捕获状态码和响应字节数。
// 它尽量透传常见可选接口，避免 middleware 破坏 streaming、hijack 或 HTTP/2 push 能力。
type httpResponseWriter struct {
	http.ResponseWriter
	// status 记录最终响应状态码；handler 未显式写入时按 HTTP 语义默认为 200。
	status int
	// bytes 累计 Write 成功写出的响应体字节数。
	bytes int
	// wrote 标记是否已经写过响应头，避免重复 WriteHeader 覆盖首个状态码。
	wrote bool
}

// WriteHeader 捕获首个状态码，并将调用透传给底层 ResponseWriter。
func (w *httpResponseWriter) WriteHeader(status int) {
	if w.wrote {
		return
	}
	w.status = status
	w.wrote = true
	w.ResponseWriter.WriteHeader(status)
}

// Write 捕获响应体字节数；如果 handler 未显式写头，则先按 200 写入。
func (w *httpResponseWriter) Write(data []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(data)
	w.bytes += n
	return n, err
}

// Unwrap 返回底层 ResponseWriter，便于 net/http 或测试代码识别原始 writer。
func (w *httpResponseWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// Flush 透传 http.Flusher；底层不支持时保持静默，匹配可选接口语义。
func (w *httpResponseWriter) Flush() {
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Hijack 透传 http.Hijacker；底层不支持时返回 http.ErrNotSupported。
func (w *httpResponseWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := w.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, http.ErrNotSupported
	}
	return hijacker.Hijack()
}

// Push 透传 http.Pusher；底层不支持时返回 http.ErrNotSupported。
func (w *httpResponseWriter) Push(target string, opts *http.PushOptions) error {
	pusher, ok := w.ResponseWriter.(http.Pusher)
	if !ok {
		return http.ErrNotSupported
	}
	return pusher.Push(target, opts)
}

// logHTTPRequest 根据捕获到的响应信息写 access log。
// 5xx 使用 warn 级别，其他状态使用 info 级别，避免服务端错误被普通日志淹没。
func logHTTPRequest(l *Logger, r *http.Request, rw *httpResponseWriter, start time.Time) {
	fields := []Field{
		String("method", r.Method),
		String("path", r.URL.Path),
		Int("status", rw.status),
		Int("bytes", rw.bytes),
		Int64("cost_ms", time.Since(start).Milliseconds()),
		String("ip", clientIP(r)),
		String("user_agent", r.UserAgent()),
	}
	if rw.status >= http.StatusInternalServerError {
		l.Warn(r.Context(), "http request", fields...)
		return
	}
	l.Info(r.Context(), "http request", fields...)
}

// clientIP 按常见代理头提取客户端 IP，优先级为 X-Forwarded-For、X-Real-IP、RemoteAddr。
// X-Forwarded-For 可能包含多级代理链，这里取最左侧的原始客户端地址。
func clientIP(r *http.Request) string {
	if forwardedFor := r.Header.Get("X-Forwarded-For"); forwardedFor != "" {
		if ip, _, ok := strings.Cut(forwardedFor, ","); ok {
			return strings.TrimSpace(ip)
		}
		return strings.TrimSpace(forwardedFor)
	}
	if realIP := r.Header.Get("X-Real-IP"); realIP != "" {
		return realIP
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err == nil {
		return host
	}
	return r.RemoteAddr
}
