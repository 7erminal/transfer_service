// Package gatewaylog adapts Beego's logs package to the shared slog handler so
// that existing `logs.*` calls emit structured JSON through slog with no
// call-site changes, keeping a single log format.
package gatewaylog

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/beego/beego/v2/core/logs"
)

// SlogJSONAdapter implements logs.Logger by forwarding every message to the slog
// default logger. It is registered and enabled in main.go.
type SlogJSONAdapter struct {
	service string
}

// NewSlogJSONAdapter returns an adapter that tags every line with service.
func NewSlogJSONAdapter(service string) *SlogJSONAdapter {
	return &SlogJSONAdapter{service: service}
}

// Init is required by logs.Logger; the slog handler needs no config.
func (a *SlogJSONAdapter) Init(config string) error { return nil }

// Destroy is required by logs.Logger.
func (a *SlogJSONAdapter) Destroy() {}

// Flush is required by logs.Logger.
func (a *SlogJSONAdapter) Flush() {}

// SetFormatter is required by logs.Logger. The slog adapter formats messages
// itself, so the Beego formatter is intentionally ignored.
func (a *SlogJSONAdapter) SetFormatter(f logs.LogFormatter) {}

// WriteMsg receives a LogMsg from Beego and re-emits it via slog. Beego performs
// its own level filtering before calling WriteMsg; slog performs the final level
// filtering based on its configured handler.
func (a *SlogJSONAdapter) WriteMsg(lm *logs.LogMsg) error {
	if lm == nil {
		return nil
	}
	msg := lm.Msg
	if len(lm.Args) > 0 {
		msg = fmt.Sprintf(lm.Msg, lm.Args...)
	}
	slog.Log(context.Background(), mapLevel(lm.Level), msg,
		slog.String("service", a.service))
	return nil
}

func mapLevel(level int) slog.Level {
	switch level {
	case logs.LevelEmergency, logs.LevelAlert, logs.LevelCritical, logs.LevelError:
		return slog.LevelError
	case logs.LevelWarning:
		return slog.LevelWarn
	case logs.LevelNotice, logs.LevelInfo:
		return slog.LevelInfo
	case logs.LevelDebug, logs.LevelTrace:
		return slog.LevelDebug
	default:
		return slog.LevelInfo
	}
}

// Ensure the adapter satisfies the Beego logs.Logger interface.
var _ logs.Logger = (*SlogJSONAdapter)(nil)
