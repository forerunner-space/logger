package logger

import (
	"fmt"
	"time"

	"go.uber.org/zap"
)

// Field 是公共结构化日志字段类型。它隐藏 zap.Field，避免把 zap 类型
// 变成业务代码必须依赖的公共协议。
type Field struct {
	zap zap.Field
}

// String 构造字符串字段。
func String(key, val string) Field {
	return Field{zap: zap.String(key, val)}
}

// Int 构造 int 字段。
func Int(key string, val int) Field {
	return Field{zap: zap.Int(key, val)}
}

// Int64 构造 int64 字段。
func Int64(key string, val int64) Field {
	return Field{zap: zap.Int64(key, val)}
}

// Uint 构造 uint 字段。
func Uint(key string, val uint) Field {
	return Field{zap: zap.Uint(key, val)}
}

// Uint64 构造 uint64 字段。
func Uint64(key string, val uint64) Field {
	return Field{zap: zap.Uint64(key, val)}
}

// Bool 构造 bool 字段。
func Bool(key string, val bool) Field {
	return Field{zap: zap.Bool(key, val)}
}

// Float64 构造 float64 字段。
func Float64(key string, val float64) Field {
	return Field{zap: zap.Float64(key, val)}
}

// Duration 构造 time.Duration 字段，编码方式由底层 encoder 决定。
func Duration(key string, val time.Duration) Field {
	return Field{zap: zap.Duration(key, val)}
}

// Time 构造时间字段。
func Time(key string, val time.Time) Field {
	return Field{zap: zap.Time(key, val)}
}

// ByteString 构造字节字符串字段，适合已知为文本的 []byte。
func ByteString(key string, val []byte) Field {
	return Field{zap: zap.ByteString(key, val)}
}

// Binary 构造二进制字段，JSON encoder 会使用 base64 编码。
func Binary(key string, val []byte) Field {
	return Field{zap: zap.Binary(key, val)}
}

// Stringer 构造 fmt.Stringer 字段。
func Stringer(key string, val fmt.Stringer) Field {
	return Field{zap: zap.Stringer(key, val)}
}

// Any 构造任意类型字段。热路径中优先使用具体类型字段以减少反射成本。
func Any(key string, val any) Field {
	return Field{zap: zap.Any(key, val)}
}

// Err 构造统一命名的错误字段，字段名固定为 err。
func Err(err error) Field {
	return Field{zap: zap.NamedError("err", err)}
}

// NamedErr 构造指定字段名的错误字段。
func NamedErr(key string, err error) Field {
	return Field{zap: zap.NamedError(key, err)}
}

// fieldsToZap 是公共 Field 到内部 zap.Field 的转换边界。
func fieldsToZap(fields []Field) []zap.Field {
	if len(fields) == 0 {
		return nil
	}
	zfs := make([]zap.Field, 0, len(fields))
	for _, field := range fields {
		zfs = append(zfs, field.zap)
	}
	return zfs
}

// appendZapField 将内部字段追加到业务字段前面，当前用于保证 err 字段统一写入。
func appendZapField(fields []Field, field zap.Field) []zap.Field {
	zfs := make([]zap.Field, 0, len(fields)+1)
	zfs = append(zfs, field)
	for _, f := range fields {
		zfs = append(zfs, f.zap)
	}
	return zfs
}
