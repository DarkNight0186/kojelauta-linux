package main

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Games outside Steam's own list are remembered in a small text file, one folder per line.

var gamesMu sync.Mutex

func gamesFile() string { return filepath.Join(configDir(), "games.txt") }

func savedGames() (out []string) {
	b, _ := os.ReadFile(gamesFile())
	for _, l := range strings.Split(string(b), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return
}

func saveGame(root string) error {
	gamesMu.Lock()
	defer gamesMu.Unlock()
	games := savedGames()
	if slices.Contains(games, root) || strings.Contains(root, "\n") {
		return nil
	}
	defer knownGames.forget()
	return writeFile(gamesFile(), []byte(strings.Join(append(games, root), "\n")+"\n"), 0600)
}

const searchLimit = 3 * time.Minute

// gameSearch looks through the home folder and mounted drives in the background.
type gameSearch struct {
	mu      sync.Mutex
	running bool
	done    bool
	found   int
}

type searchState struct {
	Running bool `json:"running"`
	Done    bool `json:"done"`
	Found   int  `json:"found"`
}

func (s *gameSearch) state() searchState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return searchState{s.running, s.done, s.found}
}

// start searches unless a search already runs. done is called at the end.
func (s *gameSearch) start(done func(found int)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running {
		return
	}
	s.running, s.done, s.found = true, false, 0
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), searchLimit)
		defer cancel()
		logf("searching this PC for My Summer Car and My Winter Car")
		finished := make(chan struct{})
		go func() {
			defer close(finished)
			searchGames(ctx, searchPlaces(), func(root string) {
				logf("found %s", root)
				if err := saveGame(root); err != nil {
					logf("cannot remember the game: %v", err)
				}
				s.mu.Lock()
				s.found++
				s.mu.Unlock()
			})
		}()
		select {
		case <-finished:
		case <-time.After(searchLimit + 10*time.Second): // a network drive that does not answer can hold it up forever
			logf("a drive does not answer; giving up on it")
		}
		s.mu.Lock()
		s.running, s.done = false, true
		found := s.found
		s.mu.Unlock()
		logf("search finished: %d found", found)
		done(found)
	}()
}

// searchPlaces is the home folder plus every mounted disk that is not part of the system.
func searchPlaces() []string {
	home := homeDir()
	if real, err := filepath.EvalSymlinks(home); err == nil {
		home = real
	}
	places := []string{home}
	b, _ := os.ReadFile("/proc/self/mounts")
	for _, line := range strings.Split(string(b), "\n") {
		f := strings.Fields(line)
		if len(f) < 3 || !strings.HasPrefix(f[0], "/dev/") {
			continue
		}
		dir := strings.NewReplacer(`\040`, " ", `\011`, "\t", `\134`, `\`).Replace(f[1])
		if dir == "/" || dir == home || strings.HasPrefix(dir, home+"/") || systemMount(dir) {
			continue
		}
		places = append(places, dir)
	}
	return append(places, "/mnt", "/media", "/run/media", "/var/mnt")
}

func systemMount(dir string) bool {
	for _, p := range []string{"/boot", "/usr", "/etc", "/var", "/sysroot", "/ostree", "/snap", "/nix", "/tmp", "/home", "/var/home", "/root"} {
		if dir == p || strings.HasPrefix(dir, p+"/") && p != "/var" && p != "/home" && p != "/var/home" {
			return true
		}
	}
	return false
}

var skippedFolders = map[string]bool{".cache": true, ".git": true, "node_modules": true, "compatdata": true, "shadercache": true, "workshop": true,
	"proc": true, "sys": true, "dev": true, "$RECYCLE.BIN": true, "System Volume Information": true, "Windows": true, "containers": true, "lost+found": true,
	"Trash": true, ".snapshots": true, "timeshift": true}

func searchGames(ctx context.Context, places []string, found func(root string)) {
	visited, reported := map[string]bool{}, map[string]bool{}
	for _, place := range places {
		filepath.WalkDir(place, func(path string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil {
				return fs.SkipAll
			}
			if d == nil { // the place itself does not exist
				return fs.SkipDir
			}
			if !d.IsDir() {
				return nil
			}
			if err != nil || (skippedFolders[d.Name()] || strings.HasPrefix(d.Name(), ".Trash-")) && path != place || visited[path] || strings.Count(strings.TrimPrefix(path, place), "/") > 14 {
				return fs.SkipDir
			}
			visited[path] = true
			if !strings.HasSuffix(d.Name(), "_Data") {
				return nil
			}
			if root := filepath.Dir(path); gameAt(root) != "" && !reported[root] {
				reported[root] = true
				found(root)
			}
			return fs.SkipDir
		})
	}
}
