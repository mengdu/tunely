package logger

import (
	"encoding/json"
	"os"
	"time"

	"github.com/mengdu/mo"
	"github.com/mengdu/mo/record"
	"gopkg.in/natefinch/lumberjack.v2"
)

func Init(logfile string, isDev bool) error {
	logout := &lumberjack.Logger{
		Filename:   logfile,
		MaxSize:    500, // MB
		MaxBackups: 10,
		MaxAge:     30, // days
		Compress:   false,
		LocalTime:  false,
	}

	consoleRecorder := &record.Console{
		FilterEmptyField: true,
		Stdout:           os.Stdout,
		Stderr:           os.Stderr,
		LevelType:        "char",
	}

	jsonRecorder := &record.JSON{
		Encoder: json.NewEncoder(logout),
	}

	mo.SetRecorder(mo.Combine(consoleRecorder, jsonRecorder))
	mo.SetBase(
		mo.Value("ts", mo.Timestamp(time.RFC3339)),
	)
	return nil
}
