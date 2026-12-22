package config

import (
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

type Route struct {
	Path        string
	Rate, Burst int
	TTL         time.Duration
}

type Config struct {
	Listen, Redis string
	Upstreams     []string
	Failures      int
	Cooldown      time.Duration
	Routes        []Route
}

func Load() (Config, error) {
	var c Config
	path := os.Getenv("CONFIG_PATH")
	if path == "" {
		path = "config.yaml"
	}
	f, err := os.Open(path)
	if err != nil {
		return c, err
	}
	defer f.Close()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err = d.Decode(&c); err != nil {
		return c, err
	}
	if d.Decode(new(any)) != io.EOF {
		return c, fmt.Errorf("expected one YAML document")
	}
	if s := os.Getenv("LISTEN_ADDR"); s != "" {
		c.Listen = s
	}
	if s := os.Getenv("REDIS_ADDR"); s != "" {
		c.Redis = s
	}
	if s := os.Getenv("UPSTREAMS"); s != "" {
		c.Upstreams = strings.Split(s, ",")
	}
	if c.Listen == "" || c.Redis == "" || len(c.Routes) == 0 || len(c.Upstreams) == 0 || c.Failures < 1 || c.Cooldown <= 0 {
		return c, fmt.Errorf("invalid gateway settings")
	}
	seen := map[string]bool{"/health": true, "/metrics": true, "/dashboard": true}
	for _, s := range c.Upstreams {
		u, e := url.Parse(s)
		if e != nil || u.Hostname() == "" || u.User != nil || u.Scheme != "http" && u.Scheme != "https" || u.RequestURI() != "/" || u.Fragment != "" || seen[s] {
			return c, fmt.Errorf("invalid or repeated upstream origin")
		}
		seen[s] = true
	}
	for _, r := range c.Routes {
		if strings.HasPrefix(r.Path, "/dashboard/") || !strings.HasPrefix(r.Path, "/") || strings.ContainsAny(r.Path, " ?#{}") || seen[r.Path] || r.Rate < 1 || r.Burst < 1 || r.TTL < 0 {
			return c, fmt.Errorf("invalid or duplicate route %q", r.Path)
		}
		seen[r.Path] = true
	}
	return c, nil
}
