package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"

	"github.com/relaypool/relaypool/internal/api"
	"github.com/relaypool/relaypool/internal/armor"
	"github.com/relaypool/relaypool/internal/buildinfo"
	"github.com/relaypool/relaypool/internal/config"
)

// Check only local files. Never print configuration values containing secrets.
func checkPackage(path string, out io.Writer) error {
	if path != "" {
		if st, err := os.Stat(path); err != nil || !st.Mode().IsRegular() {
			return errors.New("指定配置文件不存在或不可读")
		}
	}
	cfg, err := config.Load(path)
	if err != nil {
		return errors.New("配置校验失败，请检查配置文件和环境变量")
	}
	count, err := api.CheckConsole()
	if err != nil {
		return err
	}
	presets := 0
	if cfg.Armor.Dir != "" {
		presets, err = armor.NewRegistry().LoadDir(cfg.Armor.Dir)
		if err != nil {
			return errors.New("预设目录解析失败")
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"ok": true, "version": buildinfo.Version, "console_assets": count, "disk_presets": presets, "routing": cfg.Routing, "max_attempts": cfg.Pool.MaxAttempts, "request_logs": cfg.Logging.RequestLogEnabled})
}
