package logger

import (
	"diploma-1/pkg/logger/drivers"
	"diploma-1/pkg/logger/message"
)

var Log Interface

// Interface is a main interface for all app loggers
type Interface interface {
	Debug(msg *message.LogMessage)
	Info(msg *message.LogMessage)
	Warn(msg *message.LogMessage)
	Error(msg *message.LogMessage)
	Fatal(msg *message.LogMessage)
	Panic(msg *message.LogMessage)
}

func New(level string) Interface {
	Log = drivers.MakeStdoutLogger(level)
	return Log
}
