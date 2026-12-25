package main

import (
	"strings"
	"sync"
	"time"
)

type LogEntry struct {
	ID      int64  `json:"id"`
	Time    string `json:"time"`
	Level   string `json:"level"` // info, ok, warn, err, cmd
	Message string `json:"message"`
}

type Logger struct {
	mu      sync.Mutex
	entries []LogEntry
	nextID  int64
	maxKeep int
}

func NewLogger(maxKeep int) *Logger {
	return &Logger{
		entries: make([]LogEntry, 0, 256),
		maxKeep: maxKeep,
	}
}

func (l *Logger) Add(level, msg string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nextID++
	entry := LogEntry{
		ID:      l.nextID,
		Time:    time.Now().Format("15:04:05"),
		Level:   level,
		Message: strings.TrimSpace(msg),
	}
	l.entries = append(l.entries, entry)
	if len(l.entries) > l.maxKeep {
		l.entries = l.entries[len(l.entries)-l.maxKeep:]
	}
}

func (l *Logger) Info(msg string) { l.Add("info", msg) }
func (l *Logger) OK(msg string)   { l.Add("ok", msg) }
func (l *Logger) Warn(msg string) { l.Add("warn", msg) }
func (l *Logger) Err(msg string)  { l.Add("err", msg) }
func (l *Logger) Cmd(msg string)  { l.Add("cmd", msg) }

func (l *Logger) Since(afterID int64) []LogEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	if afterID <= 0 {
		out := make([]LogEntry, len(l.entries))
		copy(out, l.entries)
		return out
	}
	out := make([]LogEntry, 0)
	for _, e := range l.entries {
		if e.ID > afterID {
			out = append(out, e)
		}
	}
	return out
}

func (l *Logger) Clear() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.entries = l.entries[:0]
}
