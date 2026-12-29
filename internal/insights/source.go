package insights

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Source struct {
	CLI          string
	PortablePort int
	Reveal       bool
}

func Detect() Source {
	// Never run a command from the open project or the browser.
	for _, base := range []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs"), os.Getenv("ProgramFiles")} {
		if !filepath.IsAbs(base) {
			continue
		}
		p := filepath.Join(base, "magpie", "magpie.com")
		if st, e := os.Stat(p); e == nil && st.Mode().IsRegular() {
			return Source{CLI: p}
		}
	}
	// The separately downloaded CLI may already be serving without a desktop
	// install. Only probe a configured loopback, never run a downloaded binary.
	if addr := os.Getenv("MAGPIE_ADDR"); addr != "" {
		u, err := url.Parse("http://" + addr)
		if err == nil && u.User == nil && (u.Hostname() == "127.0.0.1" || u.Hostname() == "localhost") {
			n, _ := strconv.Atoi(u.Port())
			if n > 0 && n < 65536 {
				return Source{PortablePort: n}
			}
		}
		return Source{}
	}
	dir := os.Getenv("MAGPIE_CONFIG_DIR")
	if dir == "" {
		dir = os.Getenv("XDG_CONFIG_HOME")
		if dir == "" {
			home, _ := os.UserHomeDir()
			dir = filepath.Join(home, ".config")
		}
		dir = filepath.Join(dir, "magpie")
	}
	if filepath.IsAbs(dir) {
		var settings struct{ Port int }
		f, e := os.Open(filepath.Join(dir, "settings.json"))
		if e == nil {
			defer f.Close()
			if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&settings) == nil {
				if settings.Port == 0 {
					settings.Port = 3425
				}
				if settings.Port > 0 && settings.Port <= 65535 {
					return Source{PortablePort: settings.Port}
				}
			}
		}
	}
	return Source{}
}

func endpoint(status []byte) string {
	var st struct {
		Running bool
		URL     string
	}
	if json.Unmarshal(status, &st) != nil || !st.Running {
		return ""
	}
	u, e := url.Parse(st.URL)
	if e != nil || u.Scheme != "http" || u.User != nil || (u.Hostname() != "localhost" && u.Hostname() != "127.0.0.1") {
		return ""
	}
	port, e := strconv.Atoi(u.Port())
	if e != nil || port < 1 || port > 65535 {
		return ""
	}
	return fmt.Sprintf("http://127.0.0.1:%d/v1/magpie/", port)
}
func (s Source) Base(ctx context.Context) string {
	if s.CLI == "" {
		if s.PortablePort > 0 && s.PortablePort <= 65535 {
			return fmt.Sprintf("http://127.0.0.1:%d/v1/magpie/", s.PortablePort)
		}
		return ""
	}
	cmd := exec.CommandContext(ctx, s.CLI, "status", "--json")
	cmd.Dir = filepath.Dir(s.CLI)
	hideWindow(cmd)
	status, err := cmd.Output()
	if err != nil {
		return ""
	}
	return endpoint(status)
}

// UsageReader is owned by the server's single usage reader. It retains
// only a recently verified loopback address, never a report or credentials.
// Each query must still pass /api/hello. Routing never uses this shortcut.
type UsageReader struct {
	cli, base string
	until     time.Time
}

func (s Source) Read(ctx context.Context, period string) Report {
	return new(UsageReader).Read(ctx, s, period)
}

func (u *UsageReader) Read(ctx context.Context, s Source, period string) Report {
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	if s.CLI != "" && u.cli == s.CLI && time.Now().Before(u.until) && !s.Reveal {
		r := query(ctx, u.base, period, false)
		if r.Gateway == "online" || ctx.Err() != nil {
			return r
		}
	}
	*u = UsageReader{}
	base := s.Base(ctx)
	if base == "" {
		if s.CLI == "" {
			return Report{}
		}
		return Report{Source: "Magpie", Gateway: "offline"}
	}
	report := query(ctx, base, period, s.Reveal)
	if s.CLI != "" && report.Gateway == "online" && !s.Reveal {
		*u = UsageReader{s.CLI, base, time.Now().Add(time.Minute)}
	}
	return report
}

func query(ctx context.Context, base, period string, reveal bool) Report {
	get, closeClient := reader(ctx, base)
	defer closeClient()
	r := Report{Source: "Magpie", Gateway: "online"}
	if period != "today" && period != "7d" && period != "30d" {
		return r
	}
	var reads sync.WaitGroup
	start := func(read func()) {
		reads.Add(1)
		go func() { defer reads.Done(); read() }()
	}
	if strings.HasSuffix(base, "/v1/magpie/") {
		var hello struct{ Name string }
		if !get("/api/hello", &hello) || hello.Name != "magpie" {
			return Report{Source: "Magpie", Gateway: "offline"}
		}
		start(func() {
			var catalog struct{ Data []struct{ ID string } }
			if get("/v1/models", &catalog) && catalog.Data != nil {
				n := len(catalog.Data)
				r.Catalog = &n
				for _, item := range catalog.Data {
					if strings.HasPrefix(item.ID, "group/") {
						r.Groups++
					}
				}
			}
		})
	}
	var acc struct{ Data []profile }
	var quota struct{ Data []allowance }
	var usage struct {
		Period   string
		Accounts []subscription
		Totals
	}
	var all struct {
		Period string
		Totals
	}
	// These reads are independent after the gateway identity check.
	// Keep each response private to its worker until all have finished.
	start(func() {
		if !get("accounts", &acc) {
			acc.Data = nil
		}
	})
	start(func() {
		r.Quota = get("quotas", &quota) && quota.Data != nil
		if !r.Quota {
			quota.Data = nil
		}
	})
	start(func() {
		r.Usage = get("usage?period="+period, &usage) && usage.Period == period && usage.Totals.valid()
		if !r.Usage {
			usage.Accounts = nil
		}
	})
	// One row is sufficient for the complete summary, including locally recorded sessions.
	// Only the aggregate fields are decoded. Account rows belong to the gateway summary.
	start(func() {
		if get("usage/requests?period="+period+"&limit=1", &all) && all.Period == period && all.Totals.valid() {
			r.Total = &all.Totals
			r.Complete = true
		}
	})
	reads.Wait()
	if !r.Complete && r.Usage {
		r.Total = &usage.Totals
	}
	r.Accounts = merge(acc.Data, quota.Data, usage.Accounts, reveal)
	return r
}

func reader(ctx context.Context, base string) (func(string, any) bool, func()) {
	transport := &http.Transport{Proxy: nil}

	client := &http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	get := func(path string, dst any) bool {
		target := base + path
		if strings.HasPrefix(path, "/") {
			target = strings.TrimSuffix(base, "/v1/magpie/") + path
		}
		req, e := http.NewRequestWithContext(ctx, "GET", target, nil)
		if e != nil {
			return false
		}
		res, e := client.Do(req)
		if e != nil {
			return false
		}
		defer res.Body.Close()
		if res.StatusCode != 200 {
			return false
		}
		const limit = 4 << 20
		b, e := io.ReadAll(io.LimitReader(res.Body, limit+1))
		return e == nil && len(b) <= limit && json.Unmarshal(b, dst) == nil
	}
	return get, transport.CloseIdleConnections
}
