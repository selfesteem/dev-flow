// Package logger appends error logs to .dev-flow/logs/dev-flow-error.log.
package logger

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/selfesteem/dev-flow/internal/config"
)

var ansiPattern = regexp.MustCompile(`\x1B\[[0-9;]*m`)

func timestamp() string {
	return time.Now().Format("2006-01-02 15:04:05")
}

func logFilePath() string {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return filepath.Join(cwd, config.LogsDir, "dev-flow-error.log")
}

func LogError(logType, message string) {
	clean := ansiPattern.ReplaceAllString(message, "")
	clean = fmt.Sprintf("%s", clean)

	if clean == "" || clean == " " {
		return
	}

	line := fmt.Sprintf("[%s] [%s] %s\n", timestamp(), logType, clean)

	logPath := logFilePath()

	file, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		return
	}
	defer file.Close()

	file.WriteString(line)
}
