package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	glog "github.com/Laisky/go-utils/v7/log"
	"github.com/Laisky/zap"
	"github.com/Laisky/zap/zapcore"
	"github.com/spf13/viper"
)

func setupLogger(ctx context.Context, settings *viper.Viper, logger *glog.LoggerT) (*glog.LoggerT, error) {
	if !settings.GetBool("log-alert") {
		return logger, nil
	}
	logger = logger.Named("go-httpguard-" + settings.GetString("host"))
	if endpoint := settings.GetString("logger.push_api"); endpoint != "" {
		var options []glog.AlertOption
		if kind := settings.GetString("logger.alert_type"); kind != "" {
			options = append(options, glog.WithAlertType(kind))
		}
		if token := settings.GetString("logger.push_token"); token != "" {
			options = append(options, glog.WithAlertToken(token))
		}
		alert, err := glog.NewAlert(ctx, endpoint, options...)
		if err != nil {
			return nil, fmt.Errorf("initialize GraphQL alert: %w", err)
		}
		logger = logger.WithOptions(zap.HooksWithFields(alert.GetZapHook()))
	}
	if endpoint := settings.GetString("pateo_alert.push_api"); endpoint != "" {
		pusher, err := glog.NewPusher(ctx,
			glog.WithPusherFormatter(pateoFormatter{fields: glog.NewDefaultPusherFormatter()}),
			glog.WithPusherSender(glog.NewPusherHTTPSender(nil, endpoint, map[string]string{
				"Content-Type":  "application/json",
				"Authorization": "Bearer " + settings.GetString("pateo_alert.token"),
			})),
			glog.WithPusherFilter(func(entry zapcore.Entry, _ []zapcore.Field) bool {
				return entry.Level >= zapcore.ErrorLevel
			}),
		)
		if err != nil {
			return nil, fmt.Errorf("initialize Pateo alert: %w", err)
		}
		logger = logger.WithOptions(zap.HooksWithFields(pusher.GetZapHook()))
	}
	return logger, nil
}

type pateoFormatter struct {
	fields glog.PusherFormatter
}

func (p pateoFormatter) Format(entry zapcore.Entry, fields []zapcore.Field) ([]byte, error) {
	data, err := p.fields.Format(entry, fields)
	if err != nil {
		return nil, fmt.Errorf("encode alert log fields: %w", err)
	}
	stamp := entry.Time.Format(time.RFC3339Nano)
	payload, err := json.Marshal(struct {
		Title   string `json:"title"`
		Content string `json:"content"`
		Time    string `json:"time"`
	}{
		Title: entry.LoggerName + ":" + entry.Message,
		Content: fmt.Sprintf("logger: %s\ntime: %s\nlevel: %s\ncaller: %s\nstack: %s\nmessage: %s\n%s",
			entry.LoggerName, stamp, entry.Level, entry.Caller.FullPath(), entry.Stack, entry.Message, data),
		Time: stamp,
	})
	if err != nil {
		return nil, fmt.Errorf("encode Pateo alert: %w", err)
	}
	return payload, nil
}
