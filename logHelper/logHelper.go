package logHelper

import (
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"sync"
	"time"
)

const (
	dateLayout = "2006-01-02"
	timeLayout = "2006-01-02 15:04:05"
	redPre     = "31"
	greenPre   = "32"
	yellowPre  = "33"
	bluePre    = "34"
	blackBack  = "40"
)

var logMu sync.Mutex

func formatMessage(log string, a ...any) string {
	if len(a) == 0 {
		return log
	}
	return fmt.Sprintf(log, a...)
}

func cmdOutput(outType, log, preground, background string, a ...any) {
	currentTime := time.Now().Format(timeLayout)
	msg := formatMessage(log, a...)
	fmt.Printf("\033[1;%s;%sm %s | %s | %s\033[0m\n", preground, background, outType, currentTime, msg)
}

func Info(log string, a ...any) {
	cmdOutput("INFO", log, greenPre, blackBack, a...)
}

func Debug(log string, a ...any) {
	cmdOutput("DEBUG", log, bluePre, blackBack, a...)
}

func Warn(log string, a ...any) {
	cmdOutput("WARN", log, yellowPre, blackBack, a...)
}

func Error(log string, a ...any) {
	cmdOutput("ERROR", log, redPre, blackBack, a...)
	writeLog(2, "ERROR", log, a...)
}

func WriteInfo(log string, a ...any) {
	cmdOutput("INFO", log, greenPre, blackBack, a...)
	writeLog(2, "INFO", log, a...)
}

func WriteLog(log string, a ...any) {
	writeLog(2, "ERROR", log, a...)
}

// RecoverPanic 必须在 defer 语句中直接调用，用于捕获并落盘无控制台 GUI 程序的 panic 堆栈。
func RecoverPanic(tag string) {
	if r := recover(); r != nil {
		msg := fmt.Sprintf("PANIC [%s]: %v\n%s", tag, r, string(debug.Stack()))
		cmdOutput("ERROR", "%s", redPre, blackBack, msg)
		writeLog(2, "PANIC", "%s", msg)
	}
}

func writeLog(skip int, level, log string, a ...any) {
	msg := formatMessage(log, a...)

	// 获取报错位置
	_, callFile, line, _ := runtime.Caller(skip)

	// 获取当前日期
	currentDate := time.Now().Format(dateLayout)

	logMu.Lock()
	defer logMu.Unlock()

	if err := os.MkdirAll("logs", 0755); err != nil {
		fmt.Fprintf(os.Stderr, "创建logs文件夹失败: %v\n", err)
		return
	}

	// 创建logFile
	file, err := os.OpenFile(fmt.Sprintf("logs/%s logfile.log", currentDate), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "打开日志文件失败: %v | 原始日志: %s\n", err, msg)
		return
	}
	defer file.Close()

	// 获取当前时间
	currentTime := time.Now().Format(timeLayout)
	if _, err = fmt.Fprintf(file, "%s | %s | %s:%d | info: %s\n", level, currentTime, callFile, line, msg); err != nil {
		fmt.Fprintf(os.Stderr, "写入日志文件失败: %v\n", err)
	}
}
