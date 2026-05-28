# VRAMHound

VRAMHound is a small Go CLI for GPU resource attribution in research labs. It answers which users and processes are occupying GPUs, how those processes are likely connected to tmux sessions, Jupyter kernels, SSH sessions, jobs, or containers, and whether an allocation looks active, idle, stale, orphaned, unknown, or probably unknown to the user. The main motivation behind this program is that in shared-resource lab settings operating on a first-come, first-serve basis, it is sometimes not clear when a GPU is occupied and when it will be freed. Thus, `vramhound` is lightweight-first and contains statistical modeling able to forecast when a resource will be free.

VRAMHound does not require root, does not auto-kill processes, and does not require a central database or per-node agent.

## Install

```sh
go build -o bin/vramhound ./cmd/vramhound
```

## Quickstart

```sh
vramhound init
vramhound scan --config vramhound.yaml
vramhound scan --config vramhound.yaml --json
vramhound watch --config vramhound.yaml --interval 10s
vramhound daemon --config vramhound.yaml
```

The example config is also available as `vramhound.example.yaml`.

## Commands

```sh
vramhound init
vramhound scan --config vramhound.yaml
vramhound scan --json
vramhound watch --config vramhound.yaml --interval 10s
vramhound daemon --config vramhound.yaml
vramhound serve --config vramhound.yaml --addr 127.0.0.1:8765
vramhound stale --config vramhound.yaml
vramhound explain --config vramhound.yaml --node a40-01 --pid 12345
vramhound forecast --user alice --hours 24
vramhound model show --user alice
vramhound model delete --user alice
vramhound doctor --config vramhound.yaml
```

`scan` prints a compact table when stdout is an interactive terminal. If stdout is not a TTY, or if `--json` is passed, it writes JSON. `watch` opens a Bubble Tea terminal UI in an interactive terminal and writes JSON lines in headless mode.

Watch mode keys:

- `q`, `Esc`, or `Ctrl-C`: quit
- `r`: refresh immediately

## Configuration

Nodes are configured in YAML:

```yaml
nodes:
  - name: local
    transport: local
  - name: a40-01
    host: a40-01.example.edu
    transport: ssh
    user: simon
    port: 22
```

SSH probing uses the local system `ssh` binary and runs commands like:

```sh
ssh -p 22 simon@a40-01.example.edu -- 'nvidia-smi ...'
```

One failed node or missing probe does not fail the whole scan. VRAMHound reports capability warnings and continues with the data it can collect.

## Probes

The v1 probes are intentionally simple:

- `nvidia-smi` for NVIDIA GPU state plus compute and graphics process VRAM.
- Linux AMDGPU sysfs plus `fuser`, when available, for AMD GPU state and processes holding render nodes.
- macOS `system_profiler` for Apple Silicon GPU discovery.
- `ps` for process owner, age, CPU, RSS, TTY, command class, and ancestry.
- `tmux` for pane/session attribution when accessible.
- Jupyter runtime filename discovery for kernel hints, without reading notebook contents.
- Apple Silicon per-process GPU attribution is limited in v1 because macOS does not expose a simple unprivileged equivalent to `nvidia-smi` process VRAM tables.
- Docker and Slurm are capability-gated v1 probes and reported as unavailable unless extended.

## Statuses

VRAMHound assigns one of:

- `active`
- `idle`
- `probably_stale`
- `orphan_candidate`
- `probably_using_gpu_unknowingly`
- `unknown`

Each claim includes confidence and reasons. The heuristics use VRAM amount, process age, CPU, GPU utilization, TTY presence, detached ancestry, missing session attribution, generic commands such as `python` or `ipykernel`, and unusual hour-of-week usage according to the local user model.

The tool never claims certainty. Suspicious statuses are meant to support a human follow-up, not automatic enforcement.

## Daemon And Web UI

Daemon mode polls nodes, writes activity samples, updates per-user models, writes the last snapshot, and serves a local dashboard when `web.addr` is set.

```sh
vramhound daemon --config vramhound.yaml
open http://127.0.0.1:8765
```

API endpoints:

- `GET /`
- `GET /api/snapshot`
- `GET /api/claims`
- `GET /api/users`
- `GET /api/forecast?user=alice&hours=24`
- `GET /api/healthz`

The HTML dashboard uses plain `net/http`, CSS, and browser JavaScript. It does not use a JavaScript framework.

## Forecasting

VRAMHound maintains lightweight online per-user models in local JSON:

- 168 hour-of-week buckets.
- Active sample counts and average VRAM/intensity.
- Simple online averages.
- Markov transition counts over coarse states.

Forecasts are approximate and probabilistic:

```sh
vramhound forecast --user alice --hours 24
```

The model uses smoothing:

```text
p_active = (activeSamples + 1) / (samples + 2)
```

For users not listed in `privacy.tracked_users.allow`, idle samples are only observed after the user has appeared in GPU claims. This v1 limitation keeps the tool agentless and avoids requiring a central user directory.

## Storage

State is written under:

- `$XDG_STATE_HOME/vramhound`
- `~/.local/state/vramhound`
- `~/Library/Application Support/vramhound` on macOS
- `~/.vramhound` as a fallback

Files:

- `activity.jsonl`
- `models.json`
- `last_snapshot.json`

Model and snapshot writes are atomic. Activity logs are JSONL append writes.

## Privacy

VRAMHound collects GPU, process, session, and resource metadata. By default it does not store full command lines, environment variables, shell history, keystrokes, notebook contents, or file contents.

Historical activity stores user, node, GPU, VRAM amount, status, timestamp, and coarse process class. Set `privacy.log_full_commands: true` only if your lab has a clear operational reason and users have been informed.

Labs should inform users before enabling daemon tracking. VRAMHound is designed for transparent resource attribution and coordination, not hidden surveillance.

## Development

```sh
make fmt
make test
make vet
make build
```

The only non-standard dependency is `gopkg.in/yaml.v3`.
