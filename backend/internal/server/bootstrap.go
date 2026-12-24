package server

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"os"
	"path"
	"strings"
	"time"

	"sefirot/internal/indexing"
	"sefirot/internal/vaultfs"
)

var legacyWelcomeHashes = map[string]bool{
	"2e0718a152db15ee15cbece5a5abb61cf8ee3ad41d3c6551722e5ec642f029ec": true,
	"00d1376a67f2928fbbdf05e1e8fad07719044579aadb9589fc3aaac2a5576486": true,
	"563ed2bed1d1e67cc7c92329d40a37908cf513a2b5cef2f338f7ed88acc43660": true,
}

func (a *App) Bootstrap() error {
	if err := a.seed(); err != nil {
		return err
	}
	if err := a.upgradeLegacyWelcome(); err != nil {
		log.Printf("welcome note upgrade: %v", err)
	}
	if err := a.upgradeLegacyGuides(); err != nil {
		log.Printf("agent guide upgrade: %v", err)
	}
	if err := a.seedAgentGuides(); err != nil {
		return err
	}
	if err := a.seedUserPreferences(); err != nil {
		return err
	}
	vaultfs.CleanTmp(a.root)
	if _, err := vaultfs.PurgeExpiredTrash(a.root, time.Now()); err != nil {
		log.Printf("trash retention: %v", err)
	}
	return nil
}

func (a *App) upgradeLegacyWelcome() error {
	if a.welcomeHTML == "" {
		return nil
	}
	raw, err := indexing.ReadRootFile(a.root, "welcome.html")
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	sum := sha256.Sum256(raw)
	if !legacyWelcomeHashes[hex.EncodeToString(sum[:])] {
		return nil
	}
	return vaultfs.WriteAtomic(a.root, "welcome.html", []byte(a.welcomeHTML))
}

var errHTMLFound = errors.New("html note found")

func (a *App) seed() error {
	var scan func(string) error
	scan = func(dir string) error {
		entries, err := indexing.ReadDir(a.root, dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Type()&os.ModeSymlink != 0 {
				continue
			}
			rel := entry.Name()
			if dir != "." {
				rel = path.Join(dir, entry.Name())
			}
			if indexing.IsReserved(rel) {
				continue
			}
			if entry.IsDir() {
				if err := scan(rel); err != nil {
					return err
				}
			} else if strings.EqualFold(path.Ext(entry.Name()), ".html") {
				return errHTMLFound
			}
		}
		return nil
	}
	err := scan(".")
	if errors.Is(err, errHTMLFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if a.welcomeHTML == "" {
		return nil
	}
	_, err = vaultfs.WriteExclusive(a.root, "welcome.html", []byte(a.welcomeHTML))
	return err
}

var agentGuideFiles = []string{"AGENTS.md", "CLAUDE.md", "CODEX.md", "GEMINI.md", "CONVENTIONS.md"}

var legacyGuideHashes = map[string]bool{
	"a6d330eee272fe33d24c961c1561d2bddf5211ee6d2ffbd573e75d730d25fef4": true,
	"04373da05a1b549072c8bacd60e561c16ba45f37c77f7e037d35a463518b4d9d": true,
}

func (a *App) upgradeLegacyGuides() error {
	if a.agentGuide == "" {
		return nil
	}
	for _, name := range agentGuideFiles {
		raw, err := indexing.ReadRootFile(a.root, name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		sum := sha256.Sum256(raw)
		if !legacyGuideHashes[hex.EncodeToString(sum[:])] {
			continue
		}
		if err := vaultfs.WriteAtomic(a.root, name, []byte(a.agentGuide)); err != nil {
			return err
		}
	}
	return nil
}

func (a *App) seedAgentGuides() error {
	if a.agentGuide == "" {
		return nil
	}
	data := []byte(a.agentGuide)
	for _, name := range agentGuideFiles {
		if _, err := vaultfs.WriteExclusive(a.root, name, data); err != nil {
			return err
		}
	}
	return nil
}

const userPreferencesFile = "userPreferences.md"

func (a *App) seedUserPreferences() error {
	if a.userPreferences == "" {
		return nil
	}
	_, err := vaultfs.WriteExclusive(a.root, userPreferencesFile, []byte(a.userPreferences))
	return err
}
