# Use Spore offline

Run the following examples from the root of the repository. Spore reads local files and writes a checkpoint only when you request one. It makes no GitHub requests and has no NAS credentials.

## Plan a capacity change

```sh
go build -trimpath -o bin/spore ./cmd/spore
./bin/spore plan
./bin/spore plan -config examples/two-slots.json -current capacity.example.json -reserved 1 -json
```

The example budget is for CI alone. Keep memory for the NAS and disk space for diagnostics outside this budget. Use your own capacity file under `local/`, which Git ignores. The command defaults to `capacity.example.json` in the current directory. It never loads site settings automatically.

The number of slots is the lowest of the job ceiling and each budget divided by its per-job cost, rounded down. The planner reports every tied limit. The calculation estimates the configured ceiling. It does not measure live free resources.

| Setting | Meaning |
| --- | --- |
| `schema_version` | Must be 1. |
| `linux.max_jobs` | Simultaneous jobs allowed by the host owner. Zero pauses admission. |
| `linux.budget` | Nonnegative `vcpu`, `ram_gib`, and `workspace_gib` available for CI. |
| `linux.per_job` | The same fields, all positive. Include VM overhead. |
| `diagnostics` | `retention_days` from 1 to 7, and positive `quota_gib`. Settings are validated only. |

Use whole numbers. Every field is required exactly once. Unknown keys and extra JSON documents fail validation. A valid zero-capacity plan succeeds and permits zero starts.

`-current` compares the proposed file with a previously applied file. `-reserved` counts all unreleased slots, including workers that are booting, cleaning up or quarantined. When a budget drops, let running jobs finish. If worker size changes, the plan requires a drain and a fresh validation run, even if the slot count stays the same.

## Replay a queue

```sh
./bin/spore simulate examples/pilot.events
./bin/spore simulate -json examples/offline.events
```

The first scenario assumes the supplied one-slot plan. An owner queues A2 while A1 runs. B1 arrives later. A failed cleanup holds the slot. Once cleanup succeeds, B1 goes first. Adding capacity starts A2. A later reduction leaves two reservations against a one-slot limit until the running jobs finish.

The second scenario demonstrates an offline owner, a reconnect and a cancellation. Each event triggers dispatch. The default output lists held slots, waiting count, new starts and active phases. With `-json` each line is an event and a complete observable snapshot. Waiting jobs appear in arrival order. The next grant can go to a different owner.

### Scenario format

Each line contains one command and space-separated arguments. Blank lines and lines beginning with `#` are ignored. Use simple case-sensitive IDs without spaces. The CLI reports invalid events with the file and line number and stops.

| Event | Effect |
| --- | --- |
| `enqueue ID OWNER REPO` | Queue a job. Identical repeats do nothing, even after cleanup. Give each new attempt a new ID. |
| `capacity MAX_JOBS VCPU RAM_GIB WORKSPACE_GIB` | Replace all budget limits. The per-job profile stays fixed. |
| `pause` or `resume` | Suspend or allow new starts. Active reservations stay intact. |
| `offline OWNER` or `online OWNER` | Change eligibility for new work. Owners start online. |
| `finish ID` | Move a running job to cleanup. |
| `cancel ID` | Remove waiting work or send a running job to cleanup. |
| `cleanup ID failed` | Quarantine the slot. A failure never releases capacity. |
| `cleanup ID ok` | Release a cleaning or quarantined slot after simulated successful cleanup. |

The scheduler chooses the least recently served eligible owner, then that owner's least recently served repository. Ties follow arrival order. Within a repository the oldest job starts first. No start preempts an active job.

## Simulate the worker lifecycle

```sh
./bin/spore simulate -lifecycle examples/worker.events
./bin/spore simulate -lifecycle -json examples/worker.events
```

Use `-lifecycle` to step through boot and diagnostics export explicitly. The default queue simulation still assumes an immediate boot and goes straight to cleanup after execution. Each ID identifies one attempt. In lifecycle mode, `started` marks the reservation for a new worker. The job starts executing when its boot succeeds.

| Event | Required phase | Effect |
| --- | --- | --- |
| `enqueue ID OWNER REPO` | New attempt | Wait until dispatch reserves a slot and enters `booting`. |
| `boot ID ok` | `booting` | Enter `running`. |
| `boot ID failed` | `booting` | Record `boot_failed` and enter `exporting` for startup diagnostics. |
| `finish ID` or `fail ID` | `running` | Record `succeeded` or `failed` and enter `exporting`. |
| `cancel ID` | Waiting, `booting` or `running` | A waiting job closes immediately with diagnostics skipped. A reserved job enters `exporting` with outcome `cancelled`. |
| `export ID ok` or `export ID failed` | `exporting` | Record diagnostics status independently of the job outcome. Both paths enter `cleaning`. |
| `cleanup ID failed` | `cleaning` or `quarantined` | Keep the worker and its slot in `quarantined` until cleanup succeeds. |
| `cleanup ID ok` | `cleaning` or `quarantined` | Release the reservation, record the result and dispatch eligible work. |

Pausing or lowering capacity affects new grants only. An out-of-order event stops the simulation at that line. A simulated failure such as `fail A1` is a valid event, so the scenario can continue through teardown.

The text trace prints each completed result once. The JSON snapshot includes `outcome` and `diagnostics` on active workers as they become known. Once any attempts close, `state.completed` lists their results in completion order. These events model whether diagnostics were saved. They never read or write real logs.

## Resume after a simulated restart

The first command pauses the scheduler after cleanup of A1 fails. The second starts a new process and compares the saved reservations with a simulated host inventory before accepting another event.

```sh
./bin/spore simulate -save pilot.spore examples/restart-before.events
./bin/spore simulate -resume pilot.spore -inventory examples/restart-inventory.json examples/restart-after.events
```

In the first line after restart, A1 still holds a quarantined slot. Repeating its enqueue has no effect. Successful cleanup releases the slot, but the queue stays paused until `resume`. B1 then starts before A2.

The inventory is a JSON array containing one job attempt ID for each occupied worker, including workers in cleanup or quarantine. Order is irrelevant. Use `[]` for an empty host. To try a mismatch, save `[]` to a separate file and pass it to the second command. Spore refuses to continue when a reservation is missing, duplicated or unexpected. It leaves the original checkpoint alone.

Each checkpoint includes the initial capacity, simulation mode and accepted events. Spore replays them silently to recover past job IDs, rotation order, capacity changes, offline owners, worker phases and results. Only events from the new input appear in the output. Use `-save` with a **new filename** to record the extended history. Omit `-config` and `-lifecycle` on resume. Older checkpoints use the original queue mode. Include booting and exporting workers in the inventory alongside the other reserved workers.

Spore writes the checkpoint after a successful scenario. Use a local filesystem that supports hard links. On Windows, a power cut can lose a checkpoint that Spore just saved, because Windows cannot sync a directory. If Spore reports that it could not sync the directory, the checkpoint exists but a power cut can lose it. Save again with another new filename. The checksum detects accidental damage. Keep the files private and use trusted inputs. Saving the full history costs space and replay time as the scenario grows. A real host will need durable reservations before boot, verified VM identities and recovery from an interruption between events.
