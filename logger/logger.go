package logger

import "go.uber.org/zap"

var Logger *zap.Logger

func InitLogger(level string) {
	switch level {
	case "debug":
		Logger, _ = zap.NewDevelopment()
	case "info":
		Logger, _ = zap.NewProduction()
	default:
		Logger, _ = zap.NewProduction()
	}
}

// Sync flushes any buffered log entries.
func Sync() {
	_ = Logger.Sync()
}
