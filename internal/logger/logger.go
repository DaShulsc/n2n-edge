package logger

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type Level int32

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

func ParseLevel(s string) Level {
	switch strings.ToUpper(s) {
	case "DEBUG":
		return LevelDebug
	case "WARN", "WARNING":
		return LevelWarn
	case "ERROR":
		return LevelError
	default:
		return LevelInfo
	}
}

func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "INFO"
	}
}

// Entry is a single structured log record sent to UI and disk.
type Entry struct {
	ID      uint64 `json:"id"`
	Time    string `json:"time"`
	Level   string `json:"level"`
	Source  string `json:"source"` // "app" | "edge"
	Message string `json:"message"`
}

// Logger is an asynchronous, non-blocking, low-overhead logger with:
// - bounded channel (never blocks callers; drops and counts overflow)
// - single dedicated writer goroutine with bufio.Writer + size-based rotation
// - bounded in-memory ring buffer for UI history
// - 200ms batched callback for UI updates
type Logger struct {
	dir        string
	filePath   string
	minLevel   atomic.Int32
	maxBytes   atomic.Int64
	maxBackups atomic.Int32
	recordRaw  atomic.Bool
	dropped    atomic.Uint64
	seq        atomic.Uint64

	chMu   sync.RWMutex
	ch     chan Entry
	done   chan struct{}
	closed atomic.Bool

	ringMu  sync.RWMutex
	ring    []Entry
	ringCap int

	uiMu     sync.Mutex
	uiBatch  []Entry
	onBatch  func([]Entry)
	uiTicker *time.Ticker

	file   *os.File
	bw     *bufio.Writer
	curLen int64
}

type Options struct {
	Dir        string
	Level      string
	MaxSizeMB  int
	MaxBackups int
	UIBuffer   int
	RecordRaw  bool
	OnBatch    func([]Entry)
}

func New(opts Options) (*Logger, error) {
	if err := os.MkdirAll(opts.Dir, 0755); err != nil {
		return nil, err
	}
	if opts.MaxSizeMB < 1 {
		opts.MaxSizeMB = 10
	}
	if opts.MaxBackups < 1 {
		opts.MaxBackups = 7
	}
	if opts.UIBuffer < 200 {
		opts.UIBuffer = 2000
	}

	l := &Logger{
		dir:      opts.Dir,
		filePath: filepath.Join(opts.Dir, "edge.log"),
		ch:       make(chan Entry, 4096),
		done:     make(chan struct{}),
		ring:     make([]Entry, 0, opts.UIBuffer),
		ringCap:  opts.UIBuffer,
		onBatch:  opts.OnBatch,
		uiTicker: time.NewTicker(200 * time.Millisecond),
	}
	l.minLevel.Store(int32(ParseLevel(opts.Level)))
	l.maxBytes.Store(int64(opts.MaxSizeMB) * 1024 * 1024)
	l.maxBackups.Store(int32(opts.MaxBackups))
	l.recordRaw.Store(opts.RecordRaw)

	if err := l.openFile(); err != nil {
		return nil, err
	}
	go l.loop()
	return l, nil
}

func (l *Logger) UpdateOptions(level string, maxSizeMB, maxBackups, uiBuffer int, recordRaw bool) {
	l.minLevel.Store(int32(ParseLevel(level)))
	if maxSizeMB >= 1 {
		l.maxBytes.Store(int64(maxSizeMB) * 1024 * 1024)
	}
	if maxBackups >= 1 {
		l.maxBackups.Store(int32(maxBackups))
	}
	l.recordRaw.Store(recordRaw)
	if uiBuffer >= 200 {
		l.ringMu.Lock()
		l.ringCap = uiBuffer
		if len(l.ring) > l.ringCap {
			l.ring = append([]Entry(nil), l.ring[len(l.ring)-l.ringCap:]...)
		}
		l.ringMu.Unlock()
	}
}

func (l *Logger) SetBatchHandler(fn func([]Entry)) {
	l.uiMu.Lock()
	l.uiBatch = l.uiBatch[:0]
	l.onBatch = fn
	l.uiMu.Unlock()
}

func (l *Logger) Dir() string {
	return l.dir
}

func (l *Logger) Dropped() uint64 {
	return l.dropped.Load()
}

func (l *Logger) Debug(msg string) { l.log(LevelDebug, "app", msg) }
func (l *Logger) Info(msg string)  { l.log(LevelInfo, "app", msg) }
func (l *Logger) Warn(msg string)  { l.log(LevelWarn, "app", msg) }
func (l *Logger) Error(msg string) { l.log(LevelError, "app", msg) }

func (l *Logger) Debugf(format string, args ...any) { l.log(LevelDebug, "app", fmt.Sprintf(format, args...)) }
func (l *Logger) Infof(format string, args ...any)  { l.log(LevelInfo, "app", fmt.Sprintf(format, args...)) }
func (l *Logger) Warnf(format string, args ...any)  { l.log(LevelWarn, "app", fmt.Sprintf(format, args...)) }
func (l *Logger) Errorf(format string, args ...any) { l.log(LevelError, "app", fmt.Sprintf(format, args...)) }

// LogRaw records a line from edge stdout/stderr if RecordRaw is enabled.
func (l *Logger) LogRaw(level Level, msg string) {
	if !l.recordRaw.Load() {
		return
	}
	l.log(level, "edge", msg)
}

func (l *Logger) log(level Level, source, msg string) {
	if int32(level) < l.minLevel.Load() {
		return
	}
	l.chMu.RLock()
	if l.closed.Load() {
		l.chMu.RUnlock()
		return
	}
	e := Entry{
		ID:      l.seq.Add(1),
		Time:    time.Now().Format("15:04:05"),
		Level:   level.String(),
		Source:  source,
		Message: strings.TrimRight(msg, "\r\n"),
	}
	select {
	case l.ch <- e:
	default:
		l.dropped.Add(1)
	}
	l.chMu.RUnlock()
}

func (l *Logger) Recent() []Entry {
	l.ringMu.RLock()
	defer l.ringMu.RUnlock()
	out := make([]Entry, len(l.ring))
	copy(out, l.ring)
	return out
}

func (l *Logger) ClearUI() {
	l.ringMu.Lock()
	l.ring = l.ring[:0]
	l.ringMu.Unlock()

	l.uiMu.Lock()
	l.uiBatch = l.uiBatch[:0]
	l.uiMu.Unlock()
}

// Close flushes all pending log entries to disk and closes the file.
func (l *Logger) Close() {
	l.chMu.Lock()
	if l.closed.Swap(true) {
		l.chMu.Unlock()
		return
	}
	close(l.ch)
	l.chMu.Unlock()
	<-l.done
}

func (l *Logger) loop() {
	defer close(l.done)
	flushTicker := time.NewTicker(1 * time.Second)
	defer flushTicker.Stop()
	defer l.uiTicker.Stop()

	for {
		select {
		case e, ok := <-l.ch:
			if !ok {
				l.flushUI()
				l.flushDisk()
				if l.file != nil {
					_ = l.file.Close()
				}
				return
			}
			l.writeEntry(e)
		case <-l.uiTicker.C:
			l.flushUI()
		case <-flushTicker.C:
			l.flushDisk()
		}
	}
}

func (l *Logger) writeEntry(e Entry) {
	// 1. Update ring buffer
	l.ringMu.Lock()
	if len(l.ring) >= l.ringCap {
		copy(l.ring, l.ring[1:])
		l.ring[len(l.ring)-1] = e
	} else {
		l.ring = append(l.ring, e)
	}
	l.ringMu.Unlock()

	// 2. Queue for batched UI push
	l.uiMu.Lock()
	l.uiBatch = append(l.uiBatch, e)
	l.uiMu.Unlock()

	// 3. Write to buffered file
	if l.bw == nil {
		return
	}
	line := fmt.Sprintf("%s [%s] [%s] %s\n", time.Now().Format("2006-01-02 15:04:05"), e.Level, e.Source, e.Message)
	n, err := l.bw.WriteString(line)
	if err == nil {
		l.curLen += int64(n)
		if l.curLen >= l.maxBytes.Load() {
			l.rotate()
		}
	}
}

func (l *Logger) flushUI() {
	l.uiMu.Lock()
	if len(l.uiBatch) == 0 || l.onBatch == nil {
		l.uiBatch = l.uiBatch[:0]
		l.uiMu.Unlock()
		return
	}
	batch := make([]Entry, len(l.uiBatch))
	copy(batch, l.uiBatch)
	l.uiBatch = l.uiBatch[:0]
	fn := l.onBatch
	l.uiMu.Unlock()
	fn(batch)
}

func (l *Logger) flushDisk() {
	if l.bw != nil {
		_ = l.bw.Flush()
	}
}

func (l *Logger) openFile() error {
	f, err := os.OpenFile(l.filePath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err == nil {
		l.curLen = info.Size()
	}
	l.file = f
	l.bw = bufio.NewWriterSize(f, 32*1024)
	return nil
}

func (l *Logger) rotate() {
	if l.bw != nil {
		_ = l.bw.Flush()
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
		l.bw = nil
	}
	ts := time.Now().Format("20060102-150405")
	backup := filepath.Join(l.dir, fmt.Sprintf("edge-%s.log", ts))
	_ = os.Rename(l.filePath, backup)
	l.pruneBackups()
	_ = l.openFile()
}

func (l *Logger) pruneBackups() {
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return
	}
	var backups []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, "edge-") && strings.HasSuffix(name, ".log") {
			backups = append(backups, name)
		}
	}
	sort.Strings(backups)
	keep := int(l.maxBackups.Load())
	for len(backups) > keep {
		_ = os.Remove(filepath.Join(l.dir, backups[0]))
		backups = backups[1:]
	}
}
