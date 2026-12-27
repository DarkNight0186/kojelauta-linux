package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MSCLoader by piotrulos (GPL-3.0) loads the mods in both games. Its installer is a Windows program that unpacks four
// archives into the game folder and writes one config file. This does the same without Wine. MSCLoader updates itself in
// the game later, so a fixed version with a known checksum is enough to start with.
const (
	loaderVersion = "1.4.2"
	loaderPage    = "https://github.com/piotrulos/MSCModLoader/releases"
)

var (
	loaderURL    = loaderPage + "/download/v" + loaderVersion + "/MSCLoader.zip" // the tests change these two
	loaderSum    = "1ee948c0ccb83bf54f1fae775cc000cc78c77bbf108eb6ced52b1f43e9418ae5"
	errOddLoader = errors.New("The MSCLoader package looks different than expected. Nothing was switched on.")
)

func downloadLoader() ([]byte, error) {
	client := &http.Client{Timeout: 2 * time.Minute}
	answer, err := client.Get(loaderURL)
	if err != nil {
		return nil, fmt.Errorf("MSCLoader could not be downloaded from GitHub. Check your internet connection and try again. (%w)", errors.Unwrap(err))
	}
	defer answer.Body.Close()
	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("MSCLoader could not be downloaded: GitHub answered %s.", answer.Status)
	}
	data, err := io.ReadAll(io.LimitReader(answer.Body, 30<<20))
	if err != nil {
		return nil, fmt.Errorf("The MSCLoader download broke off. Please try again. (%w)", err)
	}
	if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != loaderSum {
		return nil, errors.New("The MSCLoader download is damaged or has changed, so nothing was installed.")
	}
	return data, nil
}

func openZip(data []byte) (*zip.Reader, error) {
	return zip.NewReader(bytes.NewReader(data), int64(len(data)))
}

func readZip(z *zip.Reader, name string) ([]byte, error) {
	for _, f := range z.File {
		if f.Name == name {
			r, err := f.Open()
			if err != nil {
				return nil, err
			}
			defer r.Close()
			return io.ReadAll(io.LimitReader(r, 100<<20))
		}
	}
	return nil, fs.ErrNotExist
}

// innerZip opens an archive inside an archive.
func innerZip(z *zip.Reader, name string) (*zip.Reader, error) {
	data, err := readZip(z, name)
	if err != nil {
		return nil, err
	}
	return openZip(data)
}

func unpack(z *zip.Reader, target string) error {
	for _, f := range z.File {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		if strings.HasSuffix(name, "/") {
			continue // writing the files makes their folders
		}
		if !filepath.IsLocal(name) || strings.Contains(name, ":") {
			return errOddLoader
		}
		data, err := readZip(z, f.Name)
		if err != nil {
			return errOddLoader
		}
		if err := writeFile(filepath.Join(target, name), data, 0644); err != nil {
			return err
		}
	}
	return nil
}

// is32Bit reads the header of a Windows program. Summer Car also exists as a 32-bit version.
func is32Bit(path string) (bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer f.Close()
	head := make([]byte, 4096)
	n, _ := io.ReadFull(f, head)
	if n >= 0x40 && string(head[:2]) == "MZ" {
		if at := int(binary.LittleEndian.Uint32(head[0x3c:])); at > 0 && at+6 <= n && string(head[at:at+4]) == "PE\x00\x00" {
			return binary.LittleEndian.Uint16(head[at+4:]) == 0x14c, nil
		}
	}
	return false, fmt.Errorf("%s does not look like the Windows version of the game.", filepath.Base(path))
}

// loaderConfig fills in the config. The package names Summer Car's folder in it; in Winter Car the loader would never start.
func loaderConfig(shipped []byte, values [][2]string) ([]byte, error) {
	for _, v := range values {
		if v[1] == "" {
			continue
		}
		line := regexp.MustCompile(`(?m)^` + v[0] + `=[^\r\n]*`)
		if len(line.FindAllIndex(shipped, -1)) != 1 {
			return nil, errOddLoader
		}
		shipped = line.ReplaceAllLiteral(shipped, []byte(v[0]+"="+v[1]))
	}
	return shipped, nil
}

func installLoader(root string) error {
	installing.Lock()
	defer installing.Unlock()
	defer knownGames.forget()
	i, ok := inspect(root, steamLibraries())
	switch {
	case !ok:
		return errNoGame
	case i.Loader:
		return nil
	case i.Other != "":
		return fmt.Errorf("%s is installed in this game. MSCLoader cannot run next to it, so remove that first.", i.Other)
	}
	game := gameKinds[i.Key]
	coreName := "core64.pack"
	if old, err := is32Bit(filepath.Join(root, game.program+".exe")); err != nil {
		return err
	} else if old {
		coreName = "core32.pack"
	}
	logf("downloading MSCLoader %s from %s", loaderVersion, loaderPage)
	data, err := downloadLoader()
	if err != nil {
		return err
	}
	// An earlier config can hold choices of the user. The game folder is the usual place for mods.
	mods, place := i.Mods, setting(root, "mods")
	if mods == "" {
		mods, place = filepath.Join(root, "Mods"), "GF"
	}
	pack, err := openZip(data)
	var core, libraries, main, program, assets *zip.Reader
	for _, part := range []struct {
		to, from **zip.Reader
		name     string
	}{{&core, &pack, coreName}, {&libraries, &pack, "main_ref.pack"}, {&main, &pack, "main_" + i.Key + ".pack"},
		{&program, &main, "Managed.zip"}, {&assets, &main, "Mods.zip"}} {
		if err == nil {
			*part.to, err = innerZip(*part.from, part.name)
		}
	}
	if err != nil {
		return errOddLoader
	}
	shipped, err := readZip(core, "doorstop_config.ini")
	if err != nil {
		return errOddLoader
	}
	starter, err := readZip(core, "winhttp.dll")
	if err != nil {
		return errOddLoader
	}
	config, err := loaderConfig(shipped, [][2]string{{"target_assembly", game.program + `_Data\Managed\MSCLoader.Preloader.dll`},
		{"mods", place}, {"skipIntro", setting(root, "skipIntro")}, {"skipConfigScreen", setting(root, "skipConfigScreen")}})
	if err != nil {
		return err
	}
	for _, step := range []func() error{
		func() error { return unpack(libraries, i.managed()) },
		func() error { return unpack(program, i.managed()) },
		func() error { return unpack(assets, mods) },
		func() error { return writeFile(filepath.Join(root, "doorstop_config.ini"), config, 0644) },
		// winhttp.dll switches the loader on, so it goes in last.
		func() error { return writeFile(filepath.Join(root, "winhttp.dll"), starter, 0644) },
	} {
		if err := step(); err != nil {
			return fmt.Errorf("MSCLoader could not be installed: %w", err)
		}
	}
	logf("installed MSCLoader %s in %s", loaderVersion, root)
	return nil
}
