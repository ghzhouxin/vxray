package config

import (
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"

	"v2ray-server/pkg/utils"
)

//go:embed xray.config.default.json
var embedded embed.FS

func (s *State) ReadXrayConfig() (map[string]any, error) {
	var cfg map[string]any
	if err := utils.ReadJSON(s.SystemMeta().Paths.XrayConfigPath, &cfg); err != nil {
		return nil, fmt.Errorf("read xray config: %w", err)
	}
	return cfg, nil
}

func (s *State) WriteXrayConfig(cfg any) error {
	if err := utils.WriteJSON(s.SystemMeta().Paths.XrayConfigPath, cfg); err != nil {
		return fmt.Errorf("write xray config: %w", err)
	}
	return nil
}

func (s *State) XrayConfigContent() (string, error) {
	data, err := os.ReadFile(s.SystemMeta().Paths.XrayConfigPath)
	if errors.Is(err, fs.ErrNotExist) {
		return s.DefaultXrayConfigContent()
	}
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func (s *State) DefaultXrayConfigContent() (string, error) {
	cfg, err := loadDefaultXrayConfig()
	if err != nil {
		return "", err
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal default xray config: %w", err)
	}
	return string(data), nil
}

func loadDefaultXrayConfig() (map[string]any, error) {
	data, err := embedded.ReadFile("xray.config.default.json")
	if err != nil {
		return nil, fmt.Errorf("read embedded xray config: %w", err)
	}
	var result map[string]any
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	return result, nil
}

type XrayPorts struct {
	HTTPPort  int
	SOCKSPort int
}

func (s *State) XrayPorts() (*XrayPorts, error) {
	cfg, err := s.ReadXrayConfig()
	if err != nil {
		return nil, err
	}
	ports := &XrayPorts{}
	inbounds, ok := cfg["inbounds"].([]any)
	if !ok {
		return ports, nil
	}
	for _, ib := range inbounds {
		inbound, ok := ib.(map[string]any)
		if !ok {
			continue
		}
		protocol, ok := inbound["protocol"].(string)
		if !ok {
			continue
		}
		port := utils.PortOf(inbound["port"])
		if port == 0 {
			continue
		}
		switch protocol {
		case "http":
			ports.HTTPPort = port
		case "socks":
			ports.SOCKSPort = port
		}
	}
	return ports, nil
}

const (
	RoutingModeRule   = "rule"
	RoutingModeGlobal = "global"
	RoutingModeDirect = "direct"
)

func IsValidRoutingMode(mode string) bool {
	return mode == RoutingModeRule || mode == RoutingModeGlobal || mode == RoutingModeDirect
}

func (s *State) RoutingMode() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.routingMode == "" {
		return RoutingModeRule
	}
	return s.routingMode
}

func (s *State) SetRoutingMode(mode string) error {
	if !IsValidRoutingMode(mode) {
		return fmt.Errorf("invalid routing mode: %s", mode)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.routingMode = mode
	return s.store.Set("routing_mode", mode)
}

func (s *State) ActiveNodeID() uint {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.activeNodeID
}

func (s *State) SetActiveNodeID(id uint) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeNodeID = id
	return s.store.Set("active_node_id", id)
}

func (s *State) GeoUpdateURL() (geoIP, geoSite string, ok bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	sourceName := s.settings.Geo.SelectedSource
	if sourceName == "" {
		sourceName = "loyalsoldier"
	}
	source, exists := s.system.Assets.GeoSources[sourceName]
	if !exists {
		return "", "", false
	}
	return source.GeoIP, source.GeoSite, true
}

func (s *State) ensureXrayConfig() error {
	system := s.SystemMeta()
	if _, err := exec.LookPath(system.Xray.Binary); err != nil {
		return fmt.Errorf("xray binary not found: %w", err)
	}

	path := system.Paths.XrayConfigPath
	data, err := embedded.ReadFile("xray.config.default.json")
	if err != nil {
		return fmt.Errorf("read embedded xray config: %w", err)
	}
	return utils.EnsureFile(path, data)
}
