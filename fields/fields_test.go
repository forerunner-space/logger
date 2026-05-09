package fields

import (
	"errors"
	"testing"
	"time"

	"github.com/forerunner-space/logger"
)

func TestConstructors(t *testing.T) {
	fields := []logger.Field{
		TraceID("trace-1"),
		SpanID("span-1"),
		RequestID("req-1"),
		CorrelationID("corr-1"),
		UID(42),
		Module("user"),
		Action("create"),
		CostMS(10),
		Cost(10 * time.Millisecond),
		Method("GET"),
		Path("/users"),
		IP("127.0.0.1"),
		UserAgent("test-agent"),
		Status(200),
		Err(errors.New("boom")),
		NamedErr("cause", errors.New("cause")),
	}
	if len(fields) != 16 {
		t.Fatalf("fields = %d, want 16", len(fields))
	}
}
