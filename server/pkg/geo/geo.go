package geo

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"os"
	"sync"

	"v2ray-server/pkg/utils"
)

type Options struct {
	GeoIP       string
	GeoSite     string
	GeoDir      string
	URLProvider func() (geoIP, geoSite string, ok bool)
}

type Manager struct {
	mu     sync.Mutex
	client *http.Client
	opts   Options
}

func NewManager(opts Options) *Manager {
	return &Manager{opts: opts, client: utils.LongRunningHTTPClient()}
}

func (m *Manager) GetFileInfo() map[string]any {
	info := map[string]any{"data_dir": m.opts.GeoDir}
	m.addFileInfo(info, "geoip", m.opts.GeoIP)
	m.addFileInfo(info, "geosite", m.opts.GeoSite)
	return info
}

func (m *Manager) addFileInfo(info map[string]any, name, path string) {
	if stat, err := os.Stat(path); err == nil {
		info[name+"_exists"] = true
		info[name+"_size"] = stat.Size()
		info[name+"_modified"] = stat.ModTime()
	} else {
		info[name+"_exists"] = false
	}
}

func (m *Manager) DownloadAll(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.opts.URLProvider == nil {
		return fmt.Errorf("geo url provider not configured")
	}
	geoIP, geoSite, ok := m.opts.URLProvider()
	if !ok {
		return fmt.Errorf("unknown geo source")
	}
	if err := m.download(ctx, geoIP, m.opts.GeoIP); err != nil {
		return fmt.Errorf("download geoip: %w", err)
	}
	if err := m.download(ctx, geoSite, m.opts.GeoSite); err != nil {
		return fmt.Errorf("download geosite: %w", err)
	}
	return nil
}

func (m *Manager) download(ctx context.Context, url, path string) error {
	tmpFile := path + ".tmp"
	_ = os.Remove(tmpFile)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	resp, err := m.client.Do(req)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("bad status: %s", resp.Status)
	}

	out, err := os.Create(tmpFile)
	if err != nil {
		return fmt.Errorf("create file: %w", err)
	}

	_, copyErr := io.Copy(out, resp.Body)
	closeErr := out.Close()
	if copyErr != nil {
		os.Remove(tmpFile)
		return fmt.Errorf("write file: %w", copyErr)
	}
	if closeErr != nil {
		os.Remove(tmpFile)
		return fmt.Errorf("close file: %w", closeErr)
	}

	if err := os.Rename(tmpFile, path); err != nil {
		os.Remove(tmpFile)
		return fmt.Errorf("rename file: %w", err)
	}

	return nil
}
