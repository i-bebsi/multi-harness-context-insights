// Command auditd runs the local Harness Insights server.
//
// It reads Hermes/OpenCode/Claude Code data read-only, normalizes it into a
// single SQLite database, and serves an embedded dashboard plus REST/SSE API.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata" // embed IANA tzdata so local-time output works without host TZ

	"agent-context-insights/internal/adapters"
	"agent-context-insights/internal/api"
	"agent-context-insights/internal/config"
	"agent-context-insights/internal/db"
	"agent-context-insights/internal/pricing"
	"agent-context-insights/internal/watcher"
)

var version = api.Version

func main() {
	var (
		configPath  = flag.String("config", "", "path to config.json (default: ~/.agent-context-insights/config.json or env)")
		port        = flag.Int("port", 0, "HTTP port (overrides config)")
		dbPath      = flag.String("db-path", "", "unified SQLite path (overrides config)")
		pricingPath = flag.String("pricing", "", "pricing.json path (overrides config)")
		publicDir   = flag.String("public-dir", "public", "directory served at /public/ (e.g. built macOS .dmg); default: public")
		host        = flag.String("host", "127.0.0.1", "bind address (use 0.0.0.0 only on a trusted LAN)")
		once        = flag.Bool("once", false, "run one sync, print a summary, and exit")
		noWatch     = flag.Bool("no-watch", false, "sync once at startup but do not watch for changes")
		showVersion = flag.Bool("version", false, "print version and exit")
	)
	flag.Parse()

	if *showVersion {
		fmt.Printf("agent-context-insights %s\n", version)
		return
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if *port != 0 {
		cfg.Port = *port
	}
	if *dbPath != "" {
		cfg.DBPath = expandPath(*dbPath)
	}
	if *pricingPath != "" {
		cfg.PricingPath = expandPath(*pricingPath)
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		log.Fatalf("invalid port: %d", cfg.Port)
	}

	pricing.EnsureDefault(cfg.PricingPath)
	p, err := pricing.Load(cfg.PricingPath)
	if err != nil {
		log.Fatalf("pricing: %v", err)
	}
	database, err := db.Open(cfg.DBPath)
	if err != nil {
		log.Fatalf("open database: %v", err)
	}
	defer database.Close()

	reg := adapters.NewRegistry(cfg, p, database)
	coord := watcher.New(database, reg, cfg.DebounceMS)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if *once {
		res := coord.SyncAll(ctx)
		printSummary(cfg, reg, res)
		return
	}

	if *noWatch {
		coord.SyncAll(ctx)
	} else {
		coord.Start(ctx)
	}

	muxHandler := api.NewAPI(database, reg, coord.Hub(), p, cfg.PricingPath, *publicDir)
	srv := &http.Server{
		Addr:              net.JoinHostPort(*host, strconv.Itoa(cfg.Port)),
		Handler:           muxHandler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server: %v", err)
		}
	}()

	fmt.Printf("agent-context-insights %s\n", version)
	fmt.Printf("  dashboard:  http://%s/\n", net.JoinHostPort(*host, strconv.Itoa(cfg.Port)))
	fmt.Printf("  db:         %s\n", cfg.DBPath)
	fmt.Printf("  pricing:    %s\n", cfg.PricingPath)
	fmt.Printf("  public:     %s (/public/)\n", *publicDir)
	if *host == "0.0.0.0" || *host == "::" {
		fmt.Printf("  warning:    bound to all interfaces; expose only via SSH tunnel/firewall\n")
	}
	printStatus(reg)
	fmt.Printf("\nPress Ctrl+C to stop.\n")

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func printSummary(cfg *config.Config, reg *adapters.Registry, res map[string]adapters.Result) {
	fmt.Printf("agent-context-insights %s (--once)\n", version)
	fmt.Printf("  db:      %s\n", cfg.DBPath)
	for _, name := range reg.Order() {
		r, ok := res[name]
		st := findStatus(reg, name)
		if !ok {
			if st != nil {
				fmt.Printf("  %-12s not synced: %s\n", name, st.Detail)
			} else {
				fmt.Printf("  %-12s not synced\n", name)
			}
			continue
		}
		fmt.Printf("  %-12s %d sessions, %d events, %d file(s)", name, r.Sessions, r.Events, r.Files)
		if r.Detail != "" {
			fmt.Printf(" (%s)", r.Detail)
		}
		fmt.Println()
	}
}

func findStatus(reg *adapters.Registry, name string) *adapters.AdapterStatus {
	statuses := reg.Status(context.Background())
	for i := range statuses {
		if statuses[i].Name == name {
			return &statuses[i]
		}
	}
	return nil
}

func printStatus(reg *adapters.Registry) {
	for _, st := range reg.Status(context.Background()) {
		state := "offline"
		if st.Found {
			state = "ready"
		}
		fmt.Printf("  %-12s %-8s sessions=%d events=%d last_sync=%s", st.Name, state, st.Sessions, st.Events, formatTime(st.LastSync))
		if st.LastError != "" {
			fmt.Printf(" error=%q", st.LastError)
		}
		fmt.Println()
	}
}

func formatTime(ts float64) string {
	if ts <= 0 {
		return "never"
	}
	return time.Unix(int64(ts), 0).Format("2006-01-02 15:04:05")
}

func expandPath(p string) string {
	if p == "~" || len(p) > 1 && p[:2] == "~/" {
		if home, err := os.UserHomeDir(); err == nil {
			if p == "~" {
				return home
			}
			return filepath.Join(home, p[2:])
		}
	}
	return p
}
