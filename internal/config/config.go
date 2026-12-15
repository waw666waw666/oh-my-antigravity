package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// UpstreamMode controls outbound transport selection.
type UpstreamMode string

const (
	UpstreamAuto   UpstreamMode = "auto"
	UpstreamManual UpstreamMode = "manual"
	UpstreamDirect UpstreamMode = "direct"
)

// Settings stores minimal user-facing preferences (no internal routing strings stored).
type Settings struct {
	ClientPath       string       `json:"clientPath"`
	ListenPort       int          `json:"listenPort"`
	AutoPortFallback bool         `json:"autoPortFallback"`
	UpstreamMode     UpstreamMode `json:"upstreamMode"`
	ManualUpstream   string       `json:"manualUpstream"`
	RelaxedCert      bool         `json:"relaxedCert"`
	CompatChannel    bool         `json:"compatChannel"`
	WSLCompat        bool         `json:"wslCompat"`
	MinimizeToTray   bool         `json:"minimizeToTray"`
}

func DefaultSettings() Settings {
	return Settings{
		ListenPort:       50100,
		AutoPortFallback: true,
		UpstreamMode:     UpstreamAuto,
		ManualUpstream:   "http://127.0.0.1:7890",
		RelaxedCert:      false,
		CompatChannel:    true,
		WSLCompat:        runtime.GOOS == "windows",
		MinimizeToTray:   true,
	}
}

type Store struct {
	mu       sync.RWMutex
	dataDir  string
	filePath string
	settings Settings
}

func ResolveDataDir() (string, error) {
	if exe, err := os.Executable(); err == nil {
		portableDir := filepath.Join(filepath.Dir(exe), "data")
		if info, statErr := os.Stat(portableDir); statErr == nil && info.IsDir() {
			return portableDir, nil
		}
	}
	if runtime.GOOS == "darwin" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir := filepath.Join(home, "Library", "Application Support", "AgyLauncher")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		return dir, nil
	}
	if runtime.GOOS != "windows" {
		cfgBase := os.Getenv("XDG_CONFIG_HOME")
		if cfgBase == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			cfgBase = filepath.Join(home, ".config")
		}
		dir := filepath.Join(cfgBase, "agy-launcher")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
		return dir, nil
	}
	appData := os.Getenv("APPDATA")
	if appData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		appData = filepath.Join(home, "AppData", "Roaming")
	}
	dir := filepath.Join(appData, "AgyLauncher")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func LoadOrInit(customDataDir string) (*Store, error) {
	dataDir := customDataDir
	var err error
	if dataDir == "" {
		dataDir, err = ResolveDataDir()
		if err != nil {
			return nil, err
		}
	} else if absDir, absErr := filepath.Abs(dataDir); absErr == nil {
		dataDir = absDir
	}
	for _, sub := range []string{"certs", "logs"} {
		if err := os.MkdirAll(filepath.Join(dataDir, sub), 0o755); err != nil {
			return nil, err
		}
	}

	fp := filepath.Join(dataDir, "settings.json")
	cfg := DefaultSettings()
	if raw, readErr := os.ReadFile(fp); readErr == nil {
		_ = json.Unmarshal(raw, &cfg)
		if cfg.ListenPort <= 0 || cfg.ListenPort > 65535 {
			cfg.ListenPort = 50100
		}
		if cfg.UpstreamMode != UpstreamAuto && cfg.UpstreamMode != UpstreamManual && cfg.UpstreamMode != UpstreamDirect {
			cfg.UpstreamMode = UpstreamAuto
		}
	}

	s := &Store{
		dataDir:  dataDir,
		filePath: fp,
		settings: cfg,
	}
	_ = s.Save(cfg)
	return s, nil
}

func (s *Store) DataDir() string  { return s.dataDir }
func (s *Store) CertsDir() string { return filepath.Join(s.dataDir, "certs") }
func (s *Store) LogsDir() string  { return filepath.Join(s.dataDir, "logs") }

func (s *Store) Get() Settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.settings
}

func (s *Store) Save(next Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings = next
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}
