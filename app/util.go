package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const maxLogLines = 500

// recentLog keeps the last messages for the window: started from a menu, nobody sees the output.
var recentLog struct {
	mu    sync.Mutex
	lines []string
	first int // number of the first kept line
}

func logf(format string, args ...any) {
	line := time.Now().Format("15:04:05") + "  " + fmt.Sprintf(format, args...)
	fmt.Println(line)
	l := &recentLog
	l.mu.Lock()
	defer l.mu.Unlock()
	l.lines = append(l.lines, line)
	if extra := len(l.lines) - maxLogLines; extra > 0 {
		l.lines = append([]string{}, l.lines[extra:]...)
		l.first += extra
	}
}

func logSince(next int) ([]string, int) {
	l := &recentLog
	l.mu.Lock()
	defer l.mu.Unlock()
	from := max(next-l.first, 0)
	return append([]string{}, l.lines[from:]...), l.first + len(l.lines)
}

var logged sync.Map

// logOnce logs a repeating problem again only when its text changes.
func logOnce(key, format string, args ...any) {
	text := fmt.Sprintf(format, args...)
	if old, ok := logged.Swap(key, text); !ok || old != text {
		logf("%s", text)
	}
}

func homeDir() string {
	home, _ := os.UserHomeDir()
	return home
}

func configDir() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		dir = filepath.Join(homeDir(), ".config")
	}
	return filepath.Join(dir, "kojelauta")
}

// writeFile replaces a file in one step, so that a full disk or a crash never leaves half of it.
func writeFile(path string, data []byte, mode os.FileMode) error {
	folderMode := os.FileMode(0755)
	if mode&0077 == 0 {
		folderMode = 0700
	}
	if err := os.MkdirAll(filepath.Dir(path), folderMode); err != nil {
		return err
	}
	tmp := path + ".new"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

func isFile(parts ...string) bool {
	s, err := os.Stat(filepath.Join(parts...))
	return err == nil && !s.IsDir()
}

func isDir(parts ...string) bool {
	s, err := os.Stat(filepath.Join(parts...))
	return err == nil && s.IsDir()
}

// downloads is the user's download folder, or the home folder when there is none.
func downloads() string {
	if out, err := exec.Command("xdg-user-dir", "DOWNLOAD").Output(); err == nil {
		if d := strings.TrimSpace(string(out)); filepath.IsAbs(d) && isDir(d) {
			return d
		}
	}
	if d := filepath.Join(homeDir(), "Downloads"); isDir(d) {
		return d
	}
	return homeDir()
}
