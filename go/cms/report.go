package cms

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/log"
	"go.laravel.com/tracing"
)

// report hands a failure the cms reads past (the page still renders without
// the block, the write has still happened) to the app's error handler, as
// laravel.Report does: logged at the error level and passed to the
// Errors.Report hook, where a host forwards it to Sentry or another tracker.
// what says what the cms was doing; attrs go on the context with log.With,
// so they reach the log line and the hook (log.Attrs).
//
// A ctx without the application (context.Background in a host's tool or a
// unit test) has no handler to report to: the failure is logged instead.
func report(ctx context.Context, err error, what string, attrs ...any) {
	if len(attrs) > 0 {
		ctx = log.With(ctx, attrs...)
	}
	if rc := resolvingFrom(ctx); rc != nil {
		rc.failed.Store(true)
	}
	err = fmt.Errorf("tbtop-cms: %s: %w", what, err)
	defer func() {
		if p := recover(); p != nil {
			if !strings.Contains(fmt.Sprint(p), "needs the application's context") {
				panic(p)
			}
			slog.ErrorContext(ctx, err.Error(), "type", fmt.Sprintf("%T", errors.Unwrap(err)))
		}
	}()
	laravel.Report(ctx, err)
}

// traced is rc inside a span named name: attrs go on the span (exported when
// the app traces, OTEL_EXPORTER_OTLP_ENDPOINT) and on the context's log
// values, so a report or a log line from inside carries them too. The
// caller ends the span.
func (rc *ResolveContext) traced(name string, attrs ...any) (*ResolveContext, tracing.Span) {
	ctx, span := tracing.Start(rc.Context, name, attrs...)
	out := *rc
	out.Context = log.With(ctx, attrs...)

	return &out, span
}
