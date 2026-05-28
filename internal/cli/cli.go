package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"vramhound/internal/attrib"
	"vramhound/internal/config"
	"vramhound/internal/model"
	"vramhound/internal/predict"
	"vramhound/internal/probe"
	"vramhound/internal/render"
	"vramhound/internal/server"
	"vramhound/internal/store"
	"vramhound/internal/transport"
	"vramhound/internal/tui"
)

func Main(args []string) int {
	if len(args) == 0 {
		printUsage(os.Stderr)
		return 2
	}
	if err := run(args); err != nil {
		fmt.Fprintf(os.Stderr, "vramhound: %v\n", err)
		return 1
	}
	return 0
}

func run(args []string) error {
	switch args[0] {
	case "init":
		return runInit(args[1:])
	case "scan":
		return runScan(args[1:])
	case "watch":
		return runWatch(args[1:])
	case "daemon":
		return runDaemonCommand("daemon", args[1:])
	case "serve":
		return runDaemonCommand("serve", args[1:])
	case "stale":
		return runStale(args[1:])
	case "explain":
		return runExplain(args[1:])
	case "forecast":
		return runForecast(args[1:])
	case "model":
		return runModel(args[1:])
	case "doctor":
		return runDoctor(args[1:])
	case "-h", "--help", "help":
		printUsage(os.Stdout)
		return nil
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func runInit(args []string) error {
	fs := flag.NewFlagSet("init", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	output := fs.String("output", "vramhound.yaml", "config path to create")
	force := fs.Bool("force", false, "overwrite an existing config")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if _, err := os.Stat(*output); err == nil && !*force {
		return fmt.Errorf("%s already exists; pass --force to overwrite", *output)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat %s: %w", *output, err)
	}
	if err := os.WriteFile(*output, []byte(config.ExampleYAML), 0o600); err != nil {
		return fmt.Errorf("write %s: %w", *output, err)
	}
	fmt.Fprintf(os.Stdout, "wrote %s\n", *output)
	return nil
}

func runScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("config", "", "config path")
	jsonOut := fs.Bool("json", false, "print JSON")
	stateDir := fs.String("state-dir", "", "state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx := context.Background()
	cfg, snapshot, claims, err := scanOnce(ctx, *cfgPath, *stateDir)
	if err != nil {
		return err
	}
	_ = cfg
	if *jsonOut || !render.IsTTY(os.Stdout) {
		return render.WriteJSON(os.Stdout, map[string]any{"snapshot": snapshot, "claims": claims})
	}
	fmt.Fprint(os.Stdout, render.ClaimsTable(claims))
	fmt.Fprint(os.Stdout, render.Warnings(snapshot.Warnings))
	return nil
}

func runWatch(args []string) error {
	fs := flag.NewFlagSet("watch", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("config", "", "config path")
	intervalFlag := fs.String("interval", "", "scan interval")
	jsonOut := fs.Bool("json", false, "print JSON records")
	stateDir := fs.String("state-dir", "", "state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	interval := cfg.Polling.Interval.Duration
	if *intervalFlag != "" {
		parsed, err := time.ParseDuration(*intervalFlag)
		if err != nil {
			return fmt.Errorf("parse --interval: %w", err)
		}
		interval = parsed
	}
	ctx, stop := signalContext()
	defer stop()
	headless := *jsonOut || !render.IsTTY(os.Stdout)
	if !headless {
		return tui.Run(ctx, *cfgPath, *stateDir, interval, func(ctx context.Context, cfgPath, stateDir string) (probe.Snapshot, []attrib.ResourceClaim, error) {
			_, snapshot, claims, err := scanOnce(ctx, cfgPath, stateDir)
			return snapshot, claims, err
		})
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		_, snapshot, claims, err := scanOnce(ctx, *cfgPath, *stateDir)
		if err != nil {
			fmt.Fprintf(os.Stderr, "scan failed: %v\n", err)
		} else {
			if err := render.WriteJSONLine(os.Stdout, map[string]any{"snapshot": snapshot, "claims": claims}); err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

func runDaemonCommand(name string, args []string) error {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("config", "", "config path")
	stateDir := fs.String("state-dir", "", "state directory")
	addr := fs.String("addr", "", "override web bind address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signalContext()
	defer stop()
	return runDaemon(ctx, *cfgPath, *stateDir, *addr)
}

func runStale(args []string) error {
	fs := flag.NewFlagSet("stale", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("config", "", "config path")
	jsonOut := fs.Bool("json", false, "print JSON")
	stateDir := fs.String("state-dir", "", "state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	_, snapshot, claims, err := scanOnce(context.Background(), *cfgPath, *stateDir)
	if err != nil {
		return err
	}
	suspicious := make([]attrib.ResourceClaim, 0)
	for _, claim := range claims {
		if attrib.Suspicious(claim.Status) {
			suspicious = append(suspicious, claim)
		}
	}
	if *jsonOut || !render.IsTTY(os.Stdout) {
		return render.WriteJSON(os.Stdout, map[string]any{"snapshot": snapshot, "claims": suspicious})
	}
	fmt.Fprint(os.Stdout, render.ClaimsTable(suspicious))
	fmt.Fprint(os.Stdout, render.Warnings(snapshot.Warnings))
	return nil
}

func runExplain(args []string) error {
	fs := flag.NewFlagSet("explain", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("config", "", "config path")
	node := fs.String("node", "", "node name")
	pid := fs.Int("pid", 0, "process ID")
	jsonOut := fs.Bool("json", false, "print JSON")
	stateDir := fs.String("state-dir", "", "state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *node == "" || *pid <= 0 {
		return errors.New("explain requires --node and --pid")
	}
	_, snapshot, claims, err := scanOnce(context.Background(), *cfgPath, *stateDir)
	if err != nil {
		return err
	}
	for _, claim := range claims {
		if claim.Node == *node && claim.PID == *pid {
			if *jsonOut || !render.IsTTY(os.Stdout) {
				return render.WriteJSON(os.Stdout, claim)
			}
			fmt.Fprint(os.Stdout, render.Explain(snapshot, claim))
			return nil
		}
	}
	return fmt.Errorf("no GPU claim found for node=%s pid=%d", *node, *pid)
}

func runForecast(args []string) error {
	fs := flag.NewFlagSet("forecast", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	user := fs.String("user", "", "user name")
	hours := fs.Int("hours", 24, "forecast horizon in hours")
	stateDir := fs.String("state-dir", "", "state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *user == "" {
		return errors.New("forecast requires --user")
	}
	st, err := store.Open(*stateDir)
	if err != nil {
		return err
	}
	models, err := st.LoadModels()
	if err != nil {
		return err
	}
	userModel := models[*user]
	if userModel == nil {
		return fmt.Errorf("no model found for user %q", *user)
	}
	return render.WriteJSON(os.Stdout, predict.ForUser(*userModel, time.Now(), *hours))
}

func runModel(args []string) error {
	if len(args) == 0 {
		return errors.New("model requires subcommand show or delete")
	}
	switch args[0] {
	case "show":
		fs := flag.NewFlagSet("model show", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		user := fs.String("user", "", "user name")
		stateDir := fs.String("state-dir", "", "state directory")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		st, err := store.Open(*stateDir)
		if err != nil {
			return err
		}
		models, err := st.LoadModels()
		if err != nil {
			return err
		}
		if *user != "" {
			userModel := models[*user]
			if userModel == nil {
				return fmt.Errorf("no model found for user %q", *user)
			}
			return render.WriteJSON(os.Stdout, userModel)
		}
		return render.WriteJSON(os.Stdout, models)
	case "delete":
		fs := flag.NewFlagSet("model delete", flag.ContinueOnError)
		fs.SetOutput(os.Stderr)
		user := fs.String("user", "", "user name")
		stateDir := fs.String("state-dir", "", "state directory")
		if err := fs.Parse(args[1:]); err != nil {
			return err
		}
		if *user == "" {
			return errors.New("model delete requires --user")
		}
		st, err := store.Open(*stateDir)
		if err != nil {
			return err
		}
		if err := st.DeleteModel(*user); err != nil {
			return err
		}
		fmt.Fprintf(os.Stdout, "deleted model for %s\n", *user)
		return nil
	default:
		return fmt.Errorf("unknown model subcommand %q", args[0])
	}
}

func runDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	cfgPath := fs.String("config", "", "config path")
	stateDir := fs.String("state-dir", "", "state directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	fmt.Fprintln(os.Stdout, "config: ok")
	st, err := store.Open(*stateDir)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(st.Dir, ".doctor-*")
	if err != nil {
		return fmt.Errorf("state dir not writable: %w", err)
	}
	tmp.Close()
	os.Remove(tmp.Name())
	fmt.Fprintf(os.Stdout, "store: ok (%s)\n", st.Dir)
	if cfg.Web.Addr != "" {
		listener, err := net.Listen("tcp", cfg.Web.Addr)
		if err != nil {
			fmt.Fprintf(os.Stdout, "web: bind failed (%v)\n", err)
		} else {
			listener.Close()
			fmt.Fprintf(os.Stdout, "web: bind ok (%s)\n", cfg.Web.Addr)
		}
	}
	for _, node := range cfg.Nodes {
		checkNode(cfg, node)
	}
	return nil
}

func scanOnce(ctx context.Context, cfgPath, stateDir string) (config.Config, probe.Snapshot, []attrib.ResourceClaim, error) {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return cfg, probe.Snapshot{}, nil, err
	}
	st, err := store.Open(stateDir)
	models := map[string]*model.UserModel{}
	if err == nil {
		models, _ = st.LoadModels()
	}
	snapshot := probe.Scan(ctx, cfg)
	claims := attrib.BuildClaims(snapshot, cfg, models)
	return cfg, snapshot, claims, nil
}

func runDaemon(ctx context.Context, cfgPath, stateDir, addrOverride string) error {
	cfg, err := config.Load(cfgPath)
	if err != nil {
		return err
	}
	if addrOverride != "" {
		cfg.Web.Addr = addrOverride
	}
	st, err := store.Open(stateDir)
	if err != nil {
		return err
	}
	models, err := st.LoadModels()
	if err != nil {
		return err
	}
	webState := server.NewState()
	serverErr := make(chan error, 1)
	if cfg.Web.Addr != "" {
		go func() {
			fmt.Fprintf(os.Stdout, "web dashboard listening on http://%s\n", cfg.Web.Addr)
			serverErr <- server.Run(ctx, cfg.Web.Addr, webState)
		}()
	}
	ticker := time.NewTicker(cfg.Polling.Interval.Duration)
	defer ticker.Stop()
	var lastPrune time.Time
	for {
		snapshot := probe.Scan(ctx, cfg)
		claims := attrib.BuildClaims(snapshot, cfg, models)
		updateModels(models, snapshot.Timestamp, claims, cfg)
		if err := st.AppendActivity(store.RecordsFromClaims(snapshot.Timestamp, claims)); err != nil {
			fmt.Fprintf(os.Stderr, "activity write failed: %v\n", err)
		}
		if err := st.SaveModels(models); err != nil {
			fmt.Fprintf(os.Stderr, "model write failed: %v\n", err)
		}
		if err := st.SaveSnapshot(snapshot); err != nil {
			fmt.Fprintf(os.Stderr, "snapshot write failed: %v\n", err)
		}
		if lastPrune.IsZero() || time.Since(lastPrune) > 24*time.Hour {
			if err := st.PruneActivity(cfg.Privacy.RetentionDays, snapshot.Timestamp); err != nil {
				fmt.Fprintf(os.Stderr, "activity prune failed: %v\n", err)
			}
			lastPrune = time.Now()
		}
		webState.Set(snapshot, claims, models)
		fmt.Fprintf(os.Stdout, "%s scanned %d nodes, %d claims, %d warnings\n", snapshot.Timestamp.Format(time.RFC3339), len(snapshot.Nodes), len(claims), len(snapshot.Warnings))
		select {
		case <-ctx.Done():
			select {
			case err := <-serverErr:
				return err
			default:
				return nil
			}
		case err := <-serverErr:
			return err
		case <-ticker.C:
		}
	}
}

func updateModels(models map[string]*model.UserModel, timestamp time.Time, claims []attrib.ResourceClaim, cfg config.Config) {
	type aggregate struct {
		used   int
		total  int
		status string
		gpus   map[string]bool
	}
	aggregates := map[string]*aggregate{}
	for _, claim := range claims {
		if claim.User == "" || claim.User == "unknown" {
			continue
		}
		agg := aggregates[claim.User]
		if agg == nil {
			agg = &aggregate{status: attrib.StatusIdle, gpus: map[string]bool{}}
			aggregates[claim.User] = agg
		}
		agg.used += claim.UsedVRAMMiB
		key := claim.Node + "/" + strconv.Itoa(claim.GPUIndex)
		if !agg.gpus[key] {
			agg.total += claim.GPUTotalMiB
			agg.gpus[key] = true
		}
		if attrib.Suspicious(claim.Status) || claim.Status == attrib.StatusActive {
			agg.status = claim.Status
		}
	}
	if cfg.Privacy.TrackedUsers.Mode == "allow" {
		for _, user := range cfg.Privacy.TrackedUsers.Allow {
			if _, ok := aggregates[user]; !ok {
				aggregates[user] = &aggregate{status: attrib.StatusIdle, gpus: map[string]bool{}}
			}
		}
	}
	for user, agg := range aggregates {
		if models[user] == nil {
			models[user] = model.NewUserModel(user)
		}
		models[user].Update(model.UserSample{
			User:         user,
			Timestamp:    timestamp,
			UsedVRAMMiB:  agg.used,
			TotalVRAMMiB: agg.total,
			Status:       agg.status,
		})
	}
}

func checkNode(cfg config.Config, node config.Node) {
	ctx, cancel := context.WithTimeout(context.Background(), cfg.Polling.Timeout.Duration)
	defer cancel()
	tr, err := transport.New(node.Transport)
	if err != nil {
		fmt.Fprintf(os.Stdout, "node %s: transport failed (%v)\n", node.Name, err)
		return
	}
	result, err := tr.Run(ctx, node, []string{"sh", "-lc", `printf reachable`})
	if err != nil {
		fmt.Fprintf(os.Stdout, "node %s: unreachable (%v)\n", node.Name, err)
		return
	}
	_ = result
	fmt.Fprintf(os.Stdout, "node %s: reachable\n", node.Name)
	checks := []string{}
	if cfg.Probes.NvidiaSMI {
		checks = append(checks, "nvidia-smi")
	}
	if cfg.Probes.PS || cfg.Probes.Procfs {
		checks = append(checks, "ps")
	}
	if cfg.Probes.Tmux {
		checks = append(checks, "tmux")
	}
	for _, command := range checks {
		res, err := tr.Run(ctx, node, []string{"sh", "-lc", "command -v " + shellWord(command) + " >/dev/null 2>&1"})
		if err != nil {
			fmt.Fprintf(os.Stdout, "node %s: %s unavailable (%s)\n", node.Name, command, strings.TrimSpace(res.Stderr))
		} else {
			fmt.Fprintf(os.Stdout, "node %s: %s ok\n", node.Name, command)
		}
	}
	if cfg.Probes.AMDGPU {
		res, err := tr.Run(ctx, node, probe.AMDGPUCommand())
		if err != nil {
			fmt.Fprintf(os.Stdout, "node %s: amdgpu probe failed (%v)\n", node.Name, err)
		} else if gpus, processes, err := probe.ParseAMDGPUOutput(res.Stdout); err != nil {
			fmt.Fprintf(os.Stdout, "node %s: amdgpu parse failed (%v)\n", node.Name, err)
		} else {
			fmt.Fprintf(os.Stdout, "node %s: amdgpu ok (%d GPUs, %d processes)\n", node.Name, len(gpus), len(processes))
		}
	}
	if cfg.Probes.AppleSilicon {
		res, err := tr.Run(ctx, node, probe.AppleSiliconCommand())
		if err != nil {
			fmt.Fprintf(os.Stdout, "node %s: apple_silicon probe failed (%v)\n", node.Name, err)
		} else if gpus, err := probe.ParseAppleSiliconOutput(res.Stdout); err != nil {
			fmt.Fprintf(os.Stdout, "node %s: apple_silicon parse failed (%v)\n", node.Name, err)
		} else {
			fmt.Fprintf(os.Stdout, "node %s: apple_silicon ok (%d GPUs)\n", node.Name, len(gpus))
		}
	}
}

func signalContext() (context.Context, context.CancelFunc) {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	return ctx, cancel
}

func shellWord(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'"
}

func printUsage(w *os.File) {
	fmt.Fprintln(w, `VRAMHound GPU attribution and forecasting.

Usage:
  vramhound init
  vramhound scan [--config vramhound.yaml] [--json]
  vramhound watch [--config vramhound.yaml] [--interval 10s]
  vramhound daemon [--config vramhound.yaml] [--addr 127.0.0.1:8765]
  vramhound serve [--config vramhound.yaml] [--addr 127.0.0.1:8765]
  vramhound stale [--config vramhound.yaml]
  vramhound explain --config vramhound.yaml --node NODE --pid PID
  vramhound forecast --user USER [--hours 24]
  vramhound model show [--user USER]
  vramhound model delete --user USER
  vramhound doctor [--config vramhound.yaml]`)
}
