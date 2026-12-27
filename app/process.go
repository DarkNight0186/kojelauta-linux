package main

import (
	"bytes"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// runningGame is a game process. It is only looked for while no data comes in, to say what is wrong.
type runningGame struct {
	key       string
	overrides bool // Wine loads the mod loader's winhttp.dll instead of its own
}

type gameWatch struct {
	mu   sync.Mutex
	at   time.Time
	last *runningGame
}

// Linux cuts process names after 15 characters.
var gameProcesses = map[string]string{"mysummercar.exe": "msc", "mywintercar.exe": "mwc", "mysummercar.x86": "msc", "mywintercar.x86": "mwc"}

func (g *gameWatch) get() *runningGame {
	g.mu.Lock()
	defer g.mu.Unlock()
	if time.Since(g.at) > 2*time.Second {
		g.last, g.at = findProcess(), time.Now()
	}
	return g.last
}

func findProcess() *runningGame {
	entries, _ := os.ReadDir("/proc")
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := "/proc/" + e.Name()
		name, _ := os.ReadFile(dir + "/comm")
		key := gameProcesses[strings.TrimSpace(string(name))]
		if key == "" {
			continue
		}
		stat, _ := os.ReadFile(dir + "/stat")
		if f := strings.Fields(string(stat[bytes.LastIndexByte(stat, ')')+1:])); len(f) == 0 || f[0] == "Z" || f[0] == "X" {
			continue // a crashed game can stay listed
		}
		found := &runningGame{key: key, overrides: strings.HasSuffix(strings.TrimSpace(string(name)), ".x86")}
		environment, err := os.ReadFile(dir + "/environ")
		if err != nil {
			found.overrides = true // unknown, so do not blame it
		}
		for _, v := range bytes.Split(environment, []byte{0}) {
			if list, ok := bytes.CutPrefix(v, []byte("WINEDLLOVERRIDES=")); ok && bytes.Contains(bytes.ToLower(list), []byte("winhttp")) {
				found.overrides = true
			}
		}
		return found
	}
	return nil
}
