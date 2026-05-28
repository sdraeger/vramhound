package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"vramhound/internal/attrib"
	"vramhound/internal/model"
	"vramhound/internal/predict"
	"vramhound/internal/probe"
)

type State struct {
	mu       sync.RWMutex
	snapshot probe.Snapshot
	claims   []attrib.ResourceClaim
	models   map[string]*model.UserModel
	started  time.Time
}

func NewState() *State {
	return &State{models: map[string]*model.UserModel{}, started: time.Now()}
}

func (s *State) Set(snapshot probe.Snapshot, claims []attrib.ResourceClaim, models map[string]*model.UserModel) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snapshot = snapshot
	s.claims = append([]attrib.ResourceClaim(nil), claims...)
	s.models = cloneModels(models)
}

func (s *State) Snapshot() probe.Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.snapshot
}

func (s *State) Claims() []attrib.ResourceClaim {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return append([]attrib.ResourceClaim(nil), s.claims...)
}

func (s *State) UserSummaries() []model.Summary {
	s.mu.RLock()
	defer s.mu.RUnlock()
	summaries := make([]model.Summary, 0, len(s.models))
	for _, userModel := range s.models {
		if userModel != nil {
			summaries = append(summaries, userModel.Summary())
		}
	}
	sort.Slice(summaries, func(i, j int) bool { return summaries[i].User < summaries[j].User })
	return summaries
}

func (s *State) Forecast(user string, hours int) (predict.Forecast, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	userModel := s.models[user]
	if userModel == nil {
		return predict.Forecast{}, false
	}
	return predict.ForUser(*userModel, time.Now(), hours), true
}

func Handler(state *State) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, dashboardHTML)
	})
	mux.HandleFunc("/api/snapshot", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, state.Snapshot())
	})
	mux.HandleFunc("/api/claims", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, state.Claims())
	})
	mux.HandleFunc("/api/users", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, state.UserSummaries())
	})
	mux.HandleFunc("/api/forecast", func(w http.ResponseWriter, r *http.Request) {
		user := r.URL.Query().Get("user")
		hours, _ := strconv.Atoi(r.URL.Query().Get("hours"))
		if hours <= 0 {
			hours = 24
		}
		forecast, ok := state.Forecast(user, hours)
		if !ok {
			http.Error(w, "unknown user", http.StatusNotFound)
			return
		}
		writeJSON(w, forecast)
	})
	mux.HandleFunc("/api/healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, map[string]any{"ok": true, "uptime_seconds": int(time.Since(state.started).Seconds())})
	})
	return mux
}

func Run(ctx context.Context, addr string, state *State) error {
	if addr == "" {
		return nil
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("bind web server %s: %w", addr, err)
	}
	server := &http.Server{Handler: Handler(state)}
	errc := make(chan error, 1)
	go func() {
		err := server.Serve(listener)
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errc <- err
	}()
	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return err
		}
		return <-errc
	case err := <-errc:
		return err
	}
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	encoder := json.NewEncoder(w)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func cloneModels(models map[string]*model.UserModel) map[string]*model.UserModel {
	cloned := make(map[string]*model.UserModel, len(models))
	for user, userModel := range models {
		if userModel == nil {
			continue
		}
		copyModel := *userModel
		copyModel.TransitionCounts = map[string]map[string]int{}
		for from, counts := range userModel.TransitionCounts {
			copyCounts := map[string]int{}
			for to, count := range counts {
				copyCounts[to] = count
			}
			copyModel.TransitionCounts[from] = copyCounts
		}
		cloned[user] = &copyModel
	}
	return cloned
}

const dashboardHTML = `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>VRAMHound</title>
  <style>
    body { margin: 0; font-family: system-ui, -apple-system, Segoe UI, sans-serif; background: #f7f8fa; color: #15171a; }
    header { padding: 18px 24px; background: #111827; color: white; }
    main { padding: 20px 24px; }
    table { width: 100%; border-collapse: collapse; background: white; border: 1px solid #d8dde6; }
    th, td { padding: 8px 10px; border-bottom: 1px solid #e5e8ee; text-align: left; font-size: 14px; }
    th { background: #eef1f5; font-weight: 650; }
    .grid { display: grid; gap: 18px; }
    .badge { display: inline-block; padding: 2px 7px; border-radius: 6px; font-size: 12px; font-weight: 650; background: #e5e7eb; }
    .active { background: #dcfce7; color: #166534; }
    .idle { background: #e0f2fe; color: #075985; }
    .probably_stale, .orphan_candidate, .probably_using_gpu_unknowingly { background: #fee2e2; color: #991b1b; }
    .unknown { background: #fef3c7; color: #92400e; }
    .muted { color: #626b7a; }
  </style>
</head>
<body>
  <header><h1>VRAMHound</h1><div class="muted" id="stamp"></div></header>
  <main class="grid">
    <section>
      <h2>Resource claims</h2>
      <table><thead><tr><th>Node</th><th>GPU</th><th>User</th><th>PID</th><th>VRAM MiB</th><th>Status</th><th>Command/session</th></tr></thead><tbody id="claims"></tbody></table>
    </section>
    <section>
      <h2>Users</h2>
      <table><thead><tr><th>User</th><th>Samples</th><th>Last state</th><th>Average VRAM MiB</th><th>Average intensity</th></tr></thead><tbody id="users"></tbody></table>
    </section>
    <section>
      <h2>Warnings</h2>
      <ul id="warnings"></ul>
    </section>
  </main>
<script>
function esc(value) {
  return String(value ?? '').replace(/[&<>"']/g, ch => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[ch]));
}
async function refresh() {
  const [snapshot, claims, users] = await Promise.all([
    fetch('/api/snapshot').then(r => r.json()),
    fetch('/api/claims').then(r => r.json()),
    fetch('/api/users').then(r => r.json())
  ]);
  document.getElementById('stamp').textContent = snapshot.timestamp ? 'Last scan ' + snapshot.timestamp : 'Waiting for first scan';
  document.getElementById('claims').innerHTML = (claims || []).map(c => '<tr><td>'+esc(c.node)+'</td><td>'+c.gpu_index+'</td><td>'+esc(c.user)+'</td><td>'+c.pid+'</td><td>'+c.used_vram_mib+'</td><td><span class="badge '+esc(c.status)+'">'+esc(c.status)+'</span></td><td>'+esc(c.process_command)+(c.session_type ? ' / '+esc(c.session_type)+':'+esc(c.session_name || '') : '')+'</td></tr>').join('');
  document.getElementById('users').innerHTML = (users || []).map(u => '<tr><td>'+esc(u.user)+'</td><td>'+u.samples+'</td><td>'+esc(u.last_state)+'</td><td>'+Math.round(u.avg_vram_mib)+'</td><td>'+Number(u.avg_intensity || 0).toFixed(3)+'</td></tr>').join('');
  const warnings = [];
  (snapshot.warnings || []).forEach(w => warnings.push((w.node || '') + ' ' + (w.probe || '') + ': ' + w.message));
  document.getElementById('warnings').innerHTML = warnings.map(w => '<li>'+esc(w)+'</li>').join('');
}
refresh();
setInterval(refresh, 5000);
</script>
</body>
</html>`
