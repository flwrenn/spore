# Check a TrueNAS host for one Spore slot

Make a private copy outside the repository. Fill in the blanks with the NAS owner. Mark unknowns as `pending`. Defer the pilot while answers are pending. Get project owner approval before any live test.

Share only fictional examples in issues and pull requests. Keep addresses, hardware IDs, pool names, image IDs, and network settings in a private site file. Store credentials separately in protected storage. Never send them.

## Check the installed system

Use the equivalent screens for your release. Leave the host unchanged.

- [ ] Read **System Information** on the dashboard. Record the OS and edition `____` and full installed version `____`.
- [ ] Check the CPU specifications for hardware virtualization support `____`. Check the VM screen or existing firmware records for confirmation that virtualization is enabled `____`.
- [ ] After the NAS owner confirms the release, link the TrueNAS API documentation for that release here `____`. Leave this blank if you cannot find a match.
- [ ] Use that reference to check how to create a Linux VM with a fresh disk, start it, inspect its state, and stop it. Record the supported operations and required permissions `____`.
- [ ] Check how to list and remove the VM and its disk separately. Record the deletion defaults `____` and how to identify each resource by its own ID `____`. Flag any permission that would also allow changes to unrelated storage `____`.

## Budget for one worker

Read the CPU and memory figures on the dashboard. Check usage during normal service in **Reporting**. Use whole numbers for the [capacity settings](https://github.com/flwrenn/spore/blob/main/docs/spore.md#plan-a-capacity-change).

| What to record | Private answer | Fictional example |
| --- | --- | --- |
| Physical cores and logical CPUs | `____` | 4 cores, 8 logical CPUs |
| Installed RAM and RAM reserved for the NAS, services, and safety margin | `____` | 32 GiB total, 24 GiB reserved |
| Available workspace quota after other uses and reserves | `____` | 48 GiB |
| Separate diagnostics quota and retention in days | `____` | 2 GiB, 7 days |
| Approved `linux.budget` for builds only | `____` | 4 vCPUs, 8 GiB RAM, 48 GiB workspace |
| `linux.per_job` including VM overhead | `____` | 2 vCPUs, 4 GiB RAM, 24 GiB workspace |

- [ ] Check both quotas against free space and parent limits in the storage view. Count diagnostics outside the workspace budget.
- [ ] In a private copy of the [sample capacity file](https://github.com/flwrenn/spore/blob/main/capacity.example.json), set `linux.max_jobs` to `1`. Replace the sample `linux.budget` and `linux.per_job` values with the host's measured values from the table above. Replace the sample `diagnostics.quota_gib` and `diagnostics.retention_days` with the diagnostics quota and retention recorded there. Then check that each budget covers one worker under the [configuration contract](https://github.com/flwrenn/spore/blob/main/PLAN.md#configuration-contract).
- [ ] Keep starts paused if a resource falls short or live measurements are unavailable.

## Check storage and network isolation

- [ ] Identify a dedicated test pool or dataset for disposable disks `____`. Review snapshot, replication, and backup tasks. Include recursive tasks on parent datasets and backups managed outside TrueNAS. Confirm that none copy the disposable disks `____`.
- [ ] Identify a separate capped volume for sanitized diagnostics and reports `____`. Record the report size limit `____` and permitted readers `____`. Choose a retention period of 1 to 7 days in the table above. Exclude worktrees, tokens, and environment dumps.
- [ ] Review the guest network and firewall rules. Confirm that guests cannot reach home devices, NAS shares, management services, or other workers `____`. List the required outbound services `____`.
- [ ] Identify the scheduler's private path to the VM management API `____`. Confirm that no management port is public `____`. Keep management credentials and the GitHub App key out of guests.

## Agree on when to stop

1. With Spore idle and normal NAS services running, record managed storage use `____ GiB` and the disposable disk count `____`.
2. Choose a service the NAS owner relies on `____`. Record the normal workload `____`, metric and units `____`, measurement window `____`, and idle result `____`. For example, time a read of the same file from the same client.
3. Agree on a service impact threshold with both the project owner and the NAS owner before a live test. Record the comparison, limit, units, and duration `____`. Name who can pause `____` and how to reach them privately `____`.
4. During an approved pilot, repeat the measurement under the same workload across successful, failed, and cancelled jobs. Fail the check on a threshold breach, an extra disposable disk, or a diagnostics quota breach.

## Pause and drain the pilot

Spore currently runs offline. The CLI cannot change a live host. Agree on how the NAS owner will pause new jobs during the pilot `____`.

During the pilot, the first quarantined slot pauses every new start, as the [leaked resource design choice](https://github.com/flwrenn/spore/blob/main/PLAN.md#design-choices) requires. Spore cannot pause on its own yet. [P4](https://github.com/flwrenn/spore/blob/main/PLAN.md#p4--prove-the-worker-disappears) adds that pause. Until then, the NAS owner pauses by hand.

1. On a failed check or before maintenance, stop new starts with a pause. Confirm that the pause took effect.
2. Let the active job finish, including diagnostics export and cleanup. Leave queued jobs waiting.
3. Check fresh inventory for the recorded VM and disk IDs. If either remains after cleanup, keep the slot held and pause every new start, not just that slot, until the operator inspects the host and resumes. If inventory is stale or ownership is uncertain, keep starts paused. Leave those resources untouched.
4. When a slot is quarantined, tell the NAS owner and the job's owner what inventory shows of the worker and its disk. Say whether the worker, its disk, both or neither remain. If inventory is unavailable or stale, say so. Leave host addresses and build output out of the message.
5. Resume only with an explicit operator `resume`, after fresh inventory shows that the worker and disk of every quarantined slot are gone. The NAS owner must also verify the service metric and available capacity first.
6. Confirm that no reservations remain before taking the host offline.

## Rehearse offline

Run these commands from the repository root in a Linux or macOS shell. They use fictional values and simulated cleanup results.

```sh
go run ./cmd/spore plan -config capacity.example.json
go run ./cmd/spore simulate -lifecycle /dev/stdin <<'EOF'
enqueue A1 alice web
boot A1 ok
enqueue B1 bob tooling
finish A1
export A1 ok
cleanup A1 failed
pause
cleanup A1 ok
resume
EOF
```

Check for `Linux slots: 1`. After failed cleanup, expect `held=1/1` and `A1(quarantined)`. After successful cleanup, expect `held=0/1` and `waiting=1`. After `resume`, expect `started=[B1]`.

The `pause` line stands in for the automatic pause that P4 will add. Today's simulator [quarantines only the failed slot](https://github.com/flwrenn/spore/blob/main/docs/glossary.md#quarantine) and keeps the other slots usable. It does not pause the queue on its own. During the pilot, a quarantine pauses every new start. Without the `pause` line, B1 would start as soon as A1's cleanup succeeds. With it, B1 waits for the operator's `resume`.
