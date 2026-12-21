package config

import (
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"go.yaml.in/yaml/v3"
)

type Config struct {
	Server struct {
		Host     string
		Port     int
		Read     time.Duration `yaml:"read_timeout"`
		Write    time.Duration `yaml:"write_timeout"`
		Shutdown time.Duration `yaml:"shutdown_timeout"`
	}
	Database struct{ Path string }
	Auth     struct {
		Salt    string        `yaml:"salt"`
		File    string        `yaml:"accounts_file"`
		TTL     time.Duration `yaml:"session_ttl"`
		Max     int           `yaml:"max_failed_attempts"`
		Window  time.Duration `yaml:"failure_window"`
		Secure  bool          `yaml:"cookie_secure"`
		Origins []string      `yaml:"allowed_origins"`
	}
	Import struct {
		Size  int64 `yaml:"max_file_size"`
		Batch int   `yaml:"batch_size"`
	}
	Cache struct {
		TTL time.Duration `yaml:"dimension_ttl"`
	}
	Query struct {
		Days     int    `yaml:"max_analysis_days"`
		Months   int    `yaml:"max_trend_months"`
		Products int    `yaml:"max_selected_products"`
		Zone     string `yaml:"time_zone"`
	}
	SQL struct {
		Enabled bool
		Token   string
		Timeout time.Duration
		Rows    int `yaml:"max_rows"`
	} `yaml:"sql_query"`
	Log struct {
		Level  slog.Level
		Format string
	}
}

func decode(path string, dest any) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err = d.Decode(dest); err != nil {
		return fmt.Errorf("%s 配置格式无效", path)
	}
	if d.Decode(new(any)) != io.EOF {
		return fmt.Errorf("%s 只能包含一个 YAML 文档", path)
	}
	return nil
}

func Load(path string) (Config, []Seed, error) {
	var c Config
	if err := decode(path, &c); err != nil {
		return c, nil, err
	}
	if c.Server.Port < 1 || c.Server.Port > 65535 || c.Server.Host == "" || c.Server.Read <= 0 || c.Server.Write <= 0 || c.Server.Shutdown <= 0 ||
		c.Database.Path == "" || strings.TrimSpace(c.Auth.Salt) == "" || c.Auth.File == "" || c.Auth.TTL < time.Second || c.Auth.Max < 1 || c.Auth.Window <= 0 ||
		c.Import.Size <= 0 || c.Import.Size > 1<<40 || c.Import.Batch < 1 || c.Cache.TTL <= 0 || c.Query.Days < 1 || c.Query.Months < 1 || c.Query.Products < 1 || c.Query.Zone == "" ||
		(c.SQL.Enabled && (strings.TrimSpace(c.SQL.Token) == "" || c.SQL.Timeout <= 0 || c.SQL.Rows < 1)) || (c.Log.Format != "json" && c.Log.Format != "text") {
		return c, nil, fmt.Errorf("配置不完整或参数超出范围，请检查 %s", path)
	}
	resolve := func(p string) string {
		if filepath.IsAbs(p) {
			return p
		}
		return filepath.Join(filepath.Dir(path), p)
	}
	c.Database.Path = resolve(c.Database.Path)
	c.Auth.File = resolve(c.Auth.File)
	var list struct{ Accounts []Seed }
	if err := decode(c.Auth.File, &list); err != nil {
		return c, nil, err
	}
	seen := map[string]bool{}
	for i := range list.Accounts {
		a := &list.Accounts[i]
		if a.Role == "" {
			a.Role = "operator"
			if a.Username == "super" {
				a.Role = "super"
			}
		}
		// V3 installations used admin for a read-only account with CSV export.
		if a.Role == "admin" {
			a.Role = "operator"
		}
		if (a.Username != "super" && strings.EqualFold(strings.TrimSpace(a.Username), "super")) || strings.TrimSpace(a.Username) == "" || strings.TrimSpace(a.Password) == "" || seen[a.Username] ||
			(a.Role != "operator" && a.Role != "viewer" && a.Role != "super") || (a.Role == "super") != (a.Username == "super") {
			return c, nil, fmt.Errorf("账号、密码或角色配置错误")
		}
		seen[a.Username] = true
	}
	if !seen["super"] {
		return c, nil, fmt.Errorf("初始化账号需要 super")
	}
	return c, list.Accounts, nil
}

type Seed struct{ Username, Password, Role string }

func (c Config) AuthPath() string { return c.Database.Path + ".auth.duckdb" }
