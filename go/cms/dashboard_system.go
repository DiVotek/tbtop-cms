package cms

import (
	"bufio"
	"context"
	"fmt"
	"log/slog"
	"math"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/DiVotek/tbtop/packages/go/admin"
	"go.laravel.com/cache"
	"go.laravel.com/config"
)

/* The dashboard's System section: CPU, memory and disk tiles polled every
10 seconds with a short history, and the versions and infrastructure
cards. A port of PHP SystemMetrics / SystemMemory / SystemEnvironment; the
versions are Go's (the runtime and the modules built in), not PHP's. */

// metricsPoll is how often the system tiles refresh, in seconds.
const metricsPoll = 10

// metricsHistory is how many samples a tile's sparkline keeps.
const metricsHistory = 30

// infraInfo is the part of the app config the dashboard names: never a
// password, only drivers and the SQLite file.
type infraInfo struct {
	dbDriver, sqliteFile, cache, queue string
}

func newInfraInfo(cfg *config.Config) infraInfo {
	url := cfg.Database.URL
	if conn, ok := cfg.Database.Connections[cfg.Database.Default]; ok && cfg.Database.Default != "" {
		url = conn.URL
	}
	info := infraInfo{cache: cfg.Cache.Store, queue: cfg.Queue.Default}
	if scheme, rest, ok := strings.Cut(url, ":"); ok {
		info.dbDriver = scheme
		if scheme == "sqlite" || scheme == "sqlite3" {
			file, _, _ := strings.Cut(strings.TrimPrefix(rest, "//"), "?")
			info.sqliteFile = file
		}
	}

	return info
}

// metricKey is a tile's sample history in the application's cache, so
// every process of the app draws the same sparkline (PHP
// SystemMetricsHistory).
func metricKey(metric string) string { return "tbtop-cms:dashboard:system-metric:" + metric }

// metricKeep is how long a history outlives its last sample.
const metricKeep = time.Hour

// sample appends value to metric's history and answers the history. A cache
// that fails leaves the sparkline at this one sample.
func sample(ctx context.Context, metric string, value float64) []float64 {
	series, _, err := cache.Get[[]float64](ctx, metricKey(metric))
	if err != nil {
		slog.WarnContext(ctx, "tbtop-cms: the system metric history is unreadable", "metric", metric, "error", err)
	}
	series = append(series, value)
	if len(series) > metricsHistory {
		series = series[len(series)-metricsHistory:]
	}
	if err := cache.Put(ctx, metricKey(metric), series, metricKeep); err != nil {
		slog.WarnContext(ctx, "tbtop-cms: the system metric history was not saved", "metric", metric, "error", err)
	}

	return series
}

// recentTrend is a metric's trend from the samples so far: "down" when the
// last went down, else "up".
func recentTrend(ctx context.Context, metric string) string {
	series, _, _ := cache.Get[[]float64](ctx, metricKey(metric))
	if n := len(series); n > 1 && series[n-1] < series[n-2] {
		return "down"
	}

	return "up"
}

// liveMetric is a tile's value: each render and poll takes one sample and
// answers the history with it, so the sparkline moves (PHP re-renders the
// tile from its cached history).
func liveMetric(metric string, read func() (float64, string)) admin.StatValue {
	return func(ctx *admin.Ctx, _ map[string]any) (any, error) {
		v, text := read()
		series := sample(ctx, metric, v)

		return admin.StatResult{Value: text, Sparkline: series}, nil
	}
}

func (c *CMS) systemMetrics(s *admin.S, ctx *admin.Ctx) []admin.Node {
	used, total, host := memoryMB()
	percent := 0.0
	if total > 0 {
		percent = math.Round(used / total * 100)
	}
	memoryKey := "dashboard.system.memory_description"
	if !host {
		memoryKey = "dashboard.port.memory_description_go_process"
	}

	return []admin.Node{
		s.Stat(tr(ctx, "dashboard.system.cpu_title")).Icon("cpu").Trend(recentTrend(ctx, "cpu-load")).Sparkline(nil, "bottom").SparklineColor(admin.ColorSuccess).
			Description(tr(ctx, "dashboard.system.cpu_description")).Poll(metricsPoll).
			Value(liveMetric("cpu-load", func() (float64, string) {
				v := cpuLoadPercent()

				return v, fmt.Sprintf("%.0f %%", v)
			})),
		s.Stat(tr(ctx, "dashboard.system.memory_title")).Icon("memory-stick").Trend(recentTrend(ctx, "memory-used")).Sparkline(nil, "bottom").SparklineColor(admin.ColorSuccess).
			Description(tr(ctx, memoryKey, "percent", strconv.FormatFloat(percent, 'f', 0, 64))).Poll(metricsPoll).
			Value(liveMetric("memory-used", func() (float64, string) {
				used, total, _ := memoryMB()

				return used, fmt.Sprintf("%.0f MB / %.0f MB", used, total)
			})),
		s.Stat(tr(ctx, "dashboard.system.disk_title")).Icon("hard-drive").Trend(recentTrend(ctx, "disk-used")).Sparkline(nil, "bottom").SparklineColor(admin.ColorSuccess).
			Description(tr(ctx, "dashboard.system.disk_description")).Poll(metricsPoll).
			Value(liveMetric("disk-used", func() (float64, string) {
				used, total := diskGB()

				return used, fmt.Sprintf("%.1f / %.1f GB", used, total)
			})),
	}
}

// cpuLoadPercent is the 1-minute load average over the cores, capped at 100.
func cpuLoadPercent() float64 {
	raw, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(raw))
	if len(fields) == 0 {
		return 0
	}
	load, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}

	return math.Min(100, load/float64(max(1, runtime.NumCPU()))*100)
}

// memoryMB is the host's used and total memory from /proc/meminfo; without
// it, this process's memory against what it took from the OS (host false).
func memoryMB() (used, total float64, host bool) {
	if info := procMeminfo(); info != nil {
		return float64(info["MemTotal"]-info["MemAvailable"]) / 1024, float64(info["MemTotal"]) / 1024, true
	}
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	return float64(m.HeapAlloc) / 1024 / 1024, float64(m.Sys) / 1024 / 1024, false
}

func procMeminfo() map[string]int64 {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return nil
	}
	defer f.Close()
	out := map[string]int64{}
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		key, rest, ok := strings.Cut(scan.Text(), ":")
		if !ok {
			continue
		}
		if fields := strings.Fields(rest); len(fields) > 0 {
			if n, err := strconv.ParseInt(fields[0], 10, 64); err == nil {
				out[key] = n
			}
		}
	}
	if out["MemTotal"] == 0 || out["MemAvailable"] == 0 {
		return nil
	}

	return out
}

func (c *CMS) versionsCard(s *admin.S, ctx *admin.Ctx) admin.Node {
	list := s.List("dashboardSystemVersions").Items(func(actx *admin.Ctx) ([]*admin.ListItem, error) {
		item := func(key, value string) *admin.ListItem {
			return s.ListItem(tr(actx, key)).Meta(value).Color(admin.ColorMuted)
		}

		return []*admin.ListItem{
			item("dashboard.port.go_version", runtime.Version()),
			item("dashboard.port.laravel_go_version", moduleVersion(actx, "go.laravel.com")),
			item("dashboard.port.admin_go_version", moduleVersion(actx, "github.com/DiVotek/tbtop/packages/go")),
			item("dashboard.port.cms_go_version", moduleVersion(actx, "github.com/DiVotek/tbtop-cms/go")),
		}, nil
	})

	return s.Section(list).Title(tr(ctx, "dashboard.system.versions_title")).Variant("card")
}

// moduleVersion is a module's version in this binary's build info, n/a when
// it is not there; "(devel)" for the main module built from source.
func moduleVersion(ctx *admin.Ctx, path string) string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return tr(ctx, "dashboard.system.not_available")
	}
	if info.Main.Path == path {
		return info.Main.Version
	}
	for _, dep := range info.Deps {
		if dep.Path == path {
			if dep.Replace != nil && dep.Replace.Version != "" {
				return dep.Replace.Version
			}

			return dep.Version
		}
	}

	return tr(ctx, "dashboard.system.not_available")
}

func (c *CMS) infrastructureCard(s *admin.S, ctx *admin.Ctx) admin.Node {
	list := s.List("dashboardSystemInfrastructure").Items(func(actx *admin.Ctx) ([]*admin.ListItem, error) {
		na := tr(actx, "dashboard.system.not_available")
		or := func(v string) string {
			if v == "" {
				return na
			}

			return v
		}
		size := na
		if c.infra.sqliteFile != "" {
			if st, err := os.Stat(c.infra.sqliteFile); err == nil {
				size = fileSize(st.Size())
			}
		}
		item := func(key, value string) *admin.ListItem {
			return s.ListItem(tr(actx, key)).Meta(value).Color(admin.ColorMuted)
		}

		return []*admin.ListItem{
			item("dashboard.system.db_driver", or(c.infra.dbDriver)),
			item("dashboard.system.db_size", size),
			item("dashboard.system.cache_driver", or(c.infra.cache)),
			item("dashboard.system.queue_driver", or(c.infra.queue)),
		}, nil
	})

	return s.Section(list).Title(tr(ctx, "dashboard.system.infrastructure_title")).Variant("card")
}
