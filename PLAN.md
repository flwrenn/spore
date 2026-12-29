# Spore delivery plan

Build a Linux pilot that accepts selected GitHub repositories, gives each clean VM at most one job, and frees its resources after verified cleanup. Each owner controls registration. The NAS owner controls capacity. The developer’s Mac can stay off.

**Status** · The [offline CLI](docs/spore.md) validates configuration, simulates workers from boot through diagnostics and cleanup, and resumes saved queues against a supplied inventory. The [offline controller](internal/controller/controller.go) reserves slots on a fake host, recovers after an interruption and holds a slot until the fake host confirms that its worker and disk are gone. The remaining work includes a real VM provider, diagnostic storage, recovery after host power loss, GitHub registration and deployment.

## Delivery order

P1 through P6 are phases. The table links each phase to its [GitHub milestone](https://github.com/flwrenn/spore/milestones), which lists the open issues. The [v0.2](https://github.com/flwrenn/spore/milestone/2) milestone tracks contributor setup outside the phases. P2 and P3 can proceed independently once P1 is ready. P4 depends on P2. P5 joins P3 and P4. P6 packages the result. Ask the operator to review changes to their workflow. Obtain a fresh security review of authentication, access control and destructive cleanup before use.

| ID | Depends on | Files owned | Result | Milestone |
| --- | --- | --- | --- | --- |
| P1 | Initial design | `capacity.example.json`, `cmd/spore/`, `internal/config/` | Offline configuration check | [v0.1](https://github.com/flwrenn/spore/milestone/1) |
| P2 | P1 | `internal/scheduler/`, `internal/scenario/`, `internal/controller/`, `internal/hosts/` (interface and fake host), `examples/` | Fair scheduling and durable reservations | [v0.1](https://github.com/flwrenn/spore/milestone/1), [v0.3](https://github.com/flwrenn/spore/milestone/3) |
| P3 | P1 | `cmd/owner-agent/`, `internal/github/`, `examples/workflows/` | One owner's registration service | [v0.4](https://github.com/flwrenn/spore/milestone/4) |
| P4 | P2 | VM provider in `internal/hosts/`, `images/linux/`, `internal/diagnostics/` | Disposable VM and verified cleanup | [v0.5](https://github.com/flwrenn/spore/milestone/5) |
| P5 | P3, P4 | `cmd/scheduler/`, `integration/`, `docs/pilot.md` | Two owners sharing one Linux slot | [v0.6](https://github.com/flwrenn/spore/milestone/6) |
| P6 | P5 | `deploy/`, `docs/operations.md`, `docs/releases.md`, `docs/evidence/` | Installable release, recovery drill and portfolio report | [v1.0](https://github.com/flwrenn/spore/milestone/7) |

## Design choices

Keep two programs. A small owner agent runs outside the NAS on an existing, approved, reachable host. One scheduler manages capacity on the NAS side. Keep the GitHub App key in the owner agent. Keep VM management on a trusted management network. Neither credential enters a build VM.

| Decision | Choice | Tradeoff |
| --- | --- | --- |
| Capacity | Operator budget and an explicit ceiling | The operator updates the budget after a hardware or workload change. Installing RAM does not silently increase load. |
| Registration | Each owner's agent requests [one-job configurations](https://docs.github.com/en/rest/actions/self-hosted-runners#create-configuration-for-a-just-in-time-runner-for-a-repository) for selected repositories | Each agent must be reachable for new jobs. The API requires repository administration write access. |
| Assignment | Start with polling for eligible queued jobs and a repository-specific registration | Polling adds delay and consumes API requests. A registration permits a matching job in that repository. It cannot reserve a particular GitHub job ID. |
| Isolation | One disposable Linux VM per job, with Docker inside the guest | VM startup takes time. Reusing the NAS Docker socket would give job code control over the host. |
| Leaked resource | During the pilot, the first quarantined slot pauses every new start until the operator inspects the host and resumes. Tell the NAS owner and the job's owner what inventory shows of the worker and its disk. | One flaky delete stops the whole queue. Revisit after the P4 performance check shows no extra disposable disks. |
| Portability | One host interface with a simulated implementation and a version-specific VM provider | Support the actual NAS version first. Revisit native Windows and Mac hosts only when existing machines and licenses are confirmed. |
| Review | The same [review routine](.github/review/README.md) as [Rally](https://github.com/flwrenn/rally). A panel of AI reviewers reviews the version to merge of each of the owner's pull requests, unless CodeRabbit approves it. The owner decides when CodeRabbit rates the merge risk above low. CodeRabbit or the owner approves everyone else's. Pull requests merge by rebase, behind one `check`, and don't have to be up to date with `main`. The owner chose this on 2026-12-22 and the panel rule on 2026-12-28. | CodeRabbit can miss a file without saying so. Two pull requests that pass alone can break `main` together, so `check` runs again on `main`. When CodeRabbit has no review available, the panel is the only review of the owner's pull request. |

### Configuration contract

Use [capacity.example.json](capacity.example.json) as the version 1 format. These are sample values for the simulation. The NAS owner sets the production values after measuring available resources. Keep host addresses, template identifiers, pool identifiers and the private network configuration in a separate site file. Each owner stores their repository selection with their agent. Keep credentials in protected storage outside all three files.

For a single uniform worker profile, compute the planned number of simultaneous jobs as follows.

```text
slots = min(max_jobs,
            floor(budget.vcpu          / per_job.vcpu),
            floor(budget.ram_gib       / per_job.ram_gib),
            floor(budget.workspace_gib / per_job.workspace_gib))
```

The budget is the share available for CI after the NAS, other services, diagnostics and an agreed safety reserve. Per-job values include VM overhead. A zero budget or zero ceiling stops starts. The host can veto a start if actual free resources are insufficient. Unavailable telemetry pauses provisioning. Prevent two workers from spending the same free space by reserving resources before boot.

| Change | Operator action | Expected behavior |
| --- | --- | --- |
| Less RAM or smaller parallel limit | Validate, preview and apply a lower budget before reducing hardware | Stop replacing jobs until commitments fit. Drain fully before a physical outage. |
| Extra capacity | Raise the approved budget after a one-job load check | Only future starts use the new allowance. |
| New per-job size, VM template, disk pool or network | Pause, drain, validate the new target and run a canary | Keep previous settings available for rollback. Never move a live workspace. |
| New repository or owner | Approve the owner connection and explicitly select the repository | Existing GitHub visibility is unchanged. Unknown repositories stay disabled. |
| Revoke access | Stop new grants and invalidate pending registrations | Verify no idle runner remains. Handle already-running jobs explicitly. |
| Invalid file or stale configuration | Reject the change, report the reason and require a fresh preview | No partial update. Preserve a safe pause across restarts. |

## P1 · Make capacity changes reviewable

- [x] Use the same versioned capacity model for the read-only preview and the simulator.
- [x] Reject unknown fields, unsupported versions, fractional capacities, negative budgets, missing units and zero worker costs. Show current and proposed limits, the limiting resource, active commitments and whether the change requires draining.
- [x] Unit check. The supplied example yields one slot. Raising the ceiling to two permits two. Reducing RAM to 4 GiB permits one. No workspace permits zero.
- [x] CLI check. Run `spore plan` against the saved configuration, then a malformed copy. The first explains the limit. The second exits unsuccessfully and changes no state.
- [x] Check the first compiled version against the one-second target. All ten local previews on macOS ARM64 returned the expected one-slot plan within the target. Repeat with the same input when the preview changes.

## P2 · Share slots fairly

- [x] Rotate by owner, then repository. Allow spare capacity to go to an owner with work. Replay examples for both a late arrival and a disconnected owner.
- [x] Simulate duplicate demand, cancellation, offline owners, a two-to-one budget cut and failed cleanup.
- [x] Save a simulation at an event boundary. Recover the queue in another process and block new work if the simulated inventory disagrees with the reservations.
- [x] Recover offline reservations against a fake host. Restore owner and repository rotation and retain the worker and workspace IDs for each held slot.
- [x] Simulate slot reservations through boot, running, log export and cleanup. Return a slot only after a successful cleanup event.
- [x] Unit check. Resume the worker scenario at every event boundary and compare the continuation to the uninterrupted trace.
- [x] Reconcile a fake host after restart. Hold the slot while either the worker or its workspace remains. Verify that B1 starts once ahead of A2.
- [x] On restart, reconcile the fake host's inventory before accepting work. Block every new start while ownership is ambiguous or the inventory is stale. Do not retry destructive operations against unknown disks. P4 repeats this check on the real host.
- [x] Live check. `TestReconnectWhilePaused` runs two owners against the fake VM provider. The next eligible owner gets the next free slot. Pausing and resuming loses no queued demand.
- [x] Performance check. `TestReconnectTrace` records the trunk dispatch order for [the reconnect backlog](examples/reconnect.events). With both owners ready, new grants must alternate. B1 and B2 were already running when Alice returned.

### Restart during simulated provisioning and cleanup

The [controller glossary](docs/glossary.md) defines the terms in this section. The [offline controller](internal/controller/controller.go) uses a separate state file from the CLI's `spore-v1` checkpoints. Use one writer per file and one controller history per fake host. Each successful save gives the file a new revision. The fake remembers the latest revision and rejects a different history or a stale copy, even if both use the same job ID. You can rename the current file.

`Create` needs a fake that has never issued an allocation. Cleanup removes the resources but keeps the original reply for retries. Once the fake has a controller history, it accepts provisioning requests only at the current revision.

To resume an older file without a revision, copy the file first, then call `Open` on its original, unbound fake. The controller checks confirmed allocations against the fake's records and rejects unrelated allocations before writing the first revision. Only the first pending attempt may already have a pair from a lost reply. Matching records alone cannot prove which host issued them.

`Apply` saves the event and every slot it reserves before `Provision` requests any workers. `Provision` saves each worker and workspace ID before requesting the next pair.

After a controller interruption, call `Open` with the same fake host, then `Reconcile`, then `Provision`. Reconciliation checks the saved reservations against current inventory before the controller accepts events. Provisioning checks again before each worker request. It skips confirmed reservations and retries the others with their original job IDs. A separate boot event moves the worker to running.

If A1's VM disappears during cleanup and its disk remains, `Reconcile` quarantines A1 and pauses all new starts. Reporting `cleanup A1 failed` has the same effect. The pause survives a restart and a budget increase. Running jobs can finish. Reserved jobs keep their slots, but `Provision` requests no worker while paused.

Once both resources are gone, `Reconcile` releases A1's slot. The queue stays paused. After the operator inspects the host and reconciliation clears every quarantine, `Apply("resume")` allows starts again, even with a pending reservation. If the budget fell during the pause, new worker requests wait for room under the new limit. A retry can recover a lost reply even at zero capacity because the host never creates a second worker. On a one-slot host, B1 gets the slot ahead of A2.

The CLI simulator still requires an explicit `pause` to stop other slots and accepts `cleanup A1 ok` as a simulated outcome.

Reconciliation never deletes resources. Stale inventory or conflicting ownership blocks new starts. Before releasing any slot, the controller checks pending claims against the fake's issued IDs. It also checks those IDs for completed jobs, even if a leftover disk's owner label changed or disappeared. The state file keeps the worker and disk IDs of each completed job. If the host's issued record for that job is missing or differs, no slot is released. A job cancelled before dispatch has no record. Verify ownership and resolve the discrepancy on the host before retrying reconciliation.

Run `go test -v ./internal/controller` to exercise both interruptions. The fake stays in memory across controller restarts. These checks cover controller interruption. Recovery after host power loss remains open.

The state file has these limits.

- **Power loss.** Each save syncs the new file, publishes it under its final name, then syncs the directory. Windows cannot sync a directory, so a power cut there can lose the latest save.
- **Interrupted save.** The host records a new revision only after the save succeeds. If the directory sync fails or power is lost between those two steps, the file is one revision ahead of the host and `Open` refuses it.
  - If the controller is still running, retry the call that failed. Its next successful save repairs the file. A `Reconcile` that finds nothing new to record does not save.
  - If `Create` failed, delete the new file and create it again.
  - If `Open` failed while upgrading an older file without a revision, restore the original from a copy and open it again.
  - After any other restart, there is no recovery step yet. P4 has to choose one.
- **Second writer.** The file has no lock. The host's revision check rejects a controller with an outdated copy at its next save or worker request. The fake does not guard against two saves that overlap. P4 requires that of the real host.
- **Downgrade.** An older build that does not store the IDs of completed jobs refuses a file that contains them.
- **Growth.** The file keeps every event, and the IDs of each completed job, at about 220 bytes per job. The pilot does not compact it. In a local test on macOS ARM64, a save took about 11 ms after 100 jobs and 16 ms after 4,000. Revisit this with the job counts from the shared pilot.

## P3 · Keep repository access under each owner's control

- [ ] After P1, implement the P3 owner agent and sample opt-in workflow. Confirm an existing off-NAS service that can run with the owner's laptop off and communicate over an authenticated private connection. If none exists, flag that owner as unavailable.
- [ ] Limit the GitHub App installation to [selected repositories](https://docs.github.com/en/apps/using-github-apps/reviewing-and-modifying-installed-github-apps). Match approved immutable repository IDs. Examine queued jobs in queued and in-progress runs. Respect API backoff and reject unauthorized scope. Treat runner labels as routing hints only.
- [ ] Request a one-job configuration after the scheduler reserves capacity. Confirm eligibility again. Keep the configuration out of logs, images and diagnostics. Do not send the App key or installation token to the NAS.
- [ ] Show when an owner service goes offline. Stop granting its requests. Warn owners that jobs already queued on GitHub can [time out after 24 hours](https://docs.github.com/en/actions/reference/limits). Keep automatic paid fallback disabled.
- [ ] Unit check. Reject unapproved repositories, replayed grants and expired leases. No new runner may start for an unavailable owner.
- [ ] Live check. With permission, run a harmless workflow in one selected private test repository. Verify that a second unselected repository cannot obtain registration. Inspect the worker and logs for reusable credentials.
- [ ] Performance check. Record trunk requests per polling cycle. Replay identical demand and fail if one live reservation generates a second usable registration. Verify rate-limit responses slow polling.

## P4 · Prove the worker disappears

- [ ] After P2, confirm the OS and version, CPU virtualization support, available memory, storage, network isolation and backup exclusions. Use only a dedicated test pool or dataset. Verify the actual host's supported VM lifecycle and permission model.
- [ ] Build an approved Linux image without credentials. Block guest access to home devices, NAS shares, the management API and other workers. Allow the required outbound services. Never expose a NAS management port publicly.
- [ ] Record the exact VM and newly created storage IDs for each attempt. Forward only sanitized diagnostics and test reports to a capped volume. Keep them for at most seven days. Limit report sizes, restrict readers and exclude raw worktrees, tokens and environment dumps.
- [ ] Unit check. Simulate missing disks, stale responses, log export failure and restart during teardown. Verify the service preserves unrelated resources and quarantines unverified slots.
- [ ] Live check. Run a failing job with a unique marker. Prove that the next worker cannot read it. Check VM inventory, disposable volumes, snapshots and backups. [TrueNAS 25.10 VM deletion](https://api.truenas.com/v25.10/api_methods_vm.delete.html) leaves disks by default. Check the installed version before using its API.
- [ ] Performance check. Record idle managed storage and the NAS owner's normal service metric first. After repeated success, failure and cancellation, fail on any extra disposable disk, any diagnostic quota breach or any violation of the owner's service threshold.
- [ ] Keep the controller's revision and every issued allocation on the real host across power loss. Never reuse a worker or workspace ID, even after cleanup. Verify that only one of two controllers can save from the same revision. Choose how the operator recovers a state file that is one revision ahead of the host.
- [x] Pause every new start in the offline controller when a slot is quarantined. Resume only on an explicit operator `resume` after fresh inventory shows that the worker and disk of every quarantined slot are gone.

## P5 · Test two owners on one real slot

- [ ] After P3 and P4, connect the scheduler, two approved owner agents and two disposable test repositories. Begin with one Linux slot. Keep the test workflow optional until recovery is proven.
- [ ] Unit check. Cover overlapping job requests, rollback, disconnect and retry. A missing platform must be reported before a workflow targets it. No paid fallback.
- [ ] Live check. Run with the developers' laptops asleep. Start an A job, queue another A job and one B job. Confirm B runs next. Disconnect A's registration service and verify B can continue. Reconnect and rerun a failed check on the [original commit](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/re-run-workflows-and-jobs). Pin the image and dependencies for reproducibility.
- [ ] Performance check. Compare the same NAS service metric at idle and under the same test workload. Record queue, boot, build and cleanup times separately. Keep the ceiling at one if service headroom is unproven. Fail on any extra active slot or breach of the agreed service threshold.
- [ ] Notify the NAS owner and the job's owner when a slot is quarantined. Say whether the worker, its disk, both or neither remain. If inventory is unavailable or stale, say so. Keep the message free of host addresses and build output.

## P6 · Deliver a version the NAS owner can operate

- [ ] After P5, publish only with authorization. Package pinned components, checksums, sanitized examples, a preflight command, a dry run, a status view and an operations guide for installation, pause, upgrades, rollback, and removal.
- [ ] Keep release signing and production deployment separate. Each owner approves the exact artifact digest in their trusted release service. Block changed artifacts. Never put release keys on build workers. [GitHub Pro limits environment reviewers](https://docs.github.com/en/actions/reference/workflows-and-actions/deployments-and-environments) on private repositories.
- [ ] Unit check. Cover invalid updates, downgrade compatibility, duplicate installation and changed artifact digests.
- [ ] Live check. Have the NAS owner install without the author present, run the smoke test, reduce capacity, recover a failed worker and restore the previous release. Run the installer twice and confirm there is only one scheduler. Confirm existing shares and unrelated workloads are untouched.
- [ ] Performance check. Use the P5 workload as the baseline. Fail on any additional unowned storage, paid usage, capacity breach or failure of the owner's service threshold. Check [GitHub storage usage](https://docs.github.com/en/billing/concepts/product-billing/github-actions) separately from self-hosted compute.

## Release evidence

Keep a redacted record of the tested versions, topology, hardware budget, configuration changes, queue trace, cleanup results, NAS service impact and rollback. Record failed trials as well as successful ones. Never publish host details or private build material without permission.

No release is ready until the live checks pass. Windows and macOS remain conditional on compatible, existing, approved hosts. A Linux VM cannot replace native Xcode testing.
