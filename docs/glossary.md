# Controller glossary

This glossary defines the terms for reservations, restarts and cleanup in `internal/controller` and the packages it uses: `internal/hosts`, `internal/scheduler` and `internal/config`. Each entry names the file and the symbol that define the term. [Restart during simulated provisioning and cleanup](../PLAN.md#restart-during-simulated-provisioning-and-cleanup) in the delivery plan shows how the pieces work together.

## Allocation

A `hosts.Allocation` records the worker ID and the workspace ID that one host issued for an [attempt](#attempt). The workspace is the worker's disk. The allocation stays tied to its attempt after cleanup removes both resources. A confirmed [reservation](#reservation) stores the allocation.

Source: [`internal/hosts/host.go`](../internal/hosts/host.go), `Allocation`.

## Attempt

An attempt is one job's request for a worker and a workspace. The controller uses the scheduler's job ID as the `hosts.AttemptID`. A retry reuses the attempt ID, and `ProvisionAt` returns the original [allocation](#allocation) without creating new resources. `AttemptID.Valid` rejects an empty ID, invalid UTF-8, whitespace and control characters. A host labels each worker and workspace with the attempt ID that [owns](#owner) it.

Source: [`internal/hosts/host.go`](../internal/hosts/host.go), `AttemptID` and `Host.ProvisionAt`. [`internal/controller/controller.go`](../internal/controller/controller.go), `Controller.Provision`.

## Bound and unbound host

A host is unbound until a controller saves its first [revision](#revision) through it. `hosts.Fake` starts unbound. Only an unbound host accepts an empty revision, so a standalone `Provision` call works only there. A bound host accepts `CheckHistory`, `IssuedAllocations` and `ProvisionAt` only at its latest revision. It returns `hosts.ErrOwnership` for any other revision, which rejects a different controller [history](#history) or a stale copy of the same file. Use one fake host for each controller history.

`Create` binds a new file only to an unbound host that has never issued an allocation. A legacy file has no revision. The caller must pass it to `Open` with its original host, and that host must still be unbound. Before it binds, `Open` compares the file with the host's [issued allocations](#issued-allocation). Each confirmed reservation must match an issued allocation. Each completed job, except a job cancelled before dispatch, must have one. The host may hold one other allocation, the lost reply for the first [pending](#pending-reply) attempt. Matching records do not prove that the host is the original one. For example, a legacy file in which no job was ever dispatched matches any fresh host.

Source: [`internal/hosts/host.go`](../internal/hosts/host.go), `Host.CheckHistory` and `Host.Provision`. [`internal/hosts/fake.go`](../internal/hosts/fake.go), `Fake.CheckHistory`. [`internal/controller/controller.go`](../internal/controller/controller.go), `Create`, `Open` and `history.bind`.

## Global block on ambiguous ownership

When the controller cannot prove which attempt owns a resource, it blocks every new event, new start and slot release instead of holding one slot. Workers that are already running keep running. The check covers only resources tied to a job in the history, which are resources whose label names such a job and resources in such a job's allocation. Other resources, such as an unowned disk that no job's allocation names, do not block the controller. `Controller.inventory` returns an error in each of these cases:

- A waiting or completed job's attempt ID labels a present worker or workspace.
- The host has an issued allocation for a waiting job or for a job cancelled before dispatch.
- A worker or workspace that the host issued to a completed job is still present, whatever its label.
- The host's issued allocation for a dispatched job that completed is missing or differs from the one in the history. For a job completed before the history kept allocations, the controller can only check that the host's record names that job and both IDs, and that no other job has those IDs.
- A confirmed reservation differs from the host's issued allocation.
- A pending attempt has a labeled resource but no host reply.
- The host's reply for a pending attempt lacks an ID, names another attempt or repeats an ID from another reservation or a completed job.
- A pending attempt after the first one has a labeled resource or a host reply.
- An attempt labels a resource outside its allocation, or a resource in its allocation has another label or no label.

The same block applies when the host reports unavailable or stale [inventory](#inventory). When the check fails in `Reconcile`, the controller stays unreconciled, and `Apply` and `Provision` return `ErrUnreconciled`. `Provision` repeats the check before each worker request. When the check fails there, `Provision` returns the error and the reservation stays [pending](#pending-reply). In both cases, the controller releases no slot and requests no further worker until the check passes. Resolve the discrepancy on the host, then retry the call that failed. During [quarantine](#quarantine), the controller can still release slots after verified cleanup.

Source: [`internal/controller/reconcile.go`](../internal/controller/reconcile.go), `Controller.inventory`, `inventory.check` and `conflict`. [`internal/controller/controller.go`](../internal/controller/controller.go), `Controller.Apply` and `Controller.Provision`.

## History

The history is the content of the controller's state file. It records the initial configuration, every applied event, one [reservation](#reservation) for each active job, the allocation of each completed job and the latest [revision](#revision). The controller rebuilds the scheduler state by replaying the events. `history.save` writes a `spore-controller-v1` header with a SHA-256 checksum. `load` rejects a file whose checksum or encoding differs. The file is separate from the CLI's `spore-v1` checkpoints. Use one writer per file. The file has no writer lock. The host's [revision](#revision) check rejects a writer with an outdated copy, but `hosts.Fake` does not guard against two saves that overlap. The event list only grows. [The delivery plan](../PLAN.md#restart-during-simulated-provisioning-and-cleanup) lists the limits of the file.

Source: [`internal/controller/controller.go`](../internal/controller/controller.go), `history` and `history.replay`. [`internal/controller/file.go`](../internal/controller/file.go), `history.encode`, `history.save` and `load`.

## Inventory

A `hosts.Inventory` is a snapshot of the workers and workspaces present on a host. It maps each resource ID to the attempt ID on the resource's owner label. An empty attempt ID marks an unowned resource. `Host.Inventory` returns an error when it cannot give a current and complete view. `hosts.Fake` returns `ErrUnavailable` or `ErrStale` when its `Unavailable` or `Stale` field is set.

Source: [`internal/hosts/host.go`](../internal/hosts/host.go), `Inventory` and `Host.Inventory`. [`internal/hosts/fake.go`](../internal/hosts/fake.go), `Fake.Inventory`.

## Issued allocation

An issued allocation is the host's own record of a reply to `Provision` or `ProvisionAt`. The host keeps the record after cleanup, so a retry gets the original reply. The controller blocks every slot release if the record of a completed job is gone, unless the job was cancelled before dispatch. `IssuedAllocations` returns a copy of every record, and a bound host returns it only at the current revision. The controller treats a present resource as an attempt's only when the host issued it to that attempt and its owner label names that attempt. A label alone is not enough. The controller also uses issued allocations to confirm a new reply and to check the resources of a pending attempt whose reply was lost. It also uses them to check that the resources of completed jobs are gone.

Source: [`internal/hosts/host.go`](../internal/hosts/host.go), `Host.IssuedAllocations` and `Host.ProvisionAt`. [`internal/hosts/fake.go`](../internal/hosts/fake.go), `Fake.IssuedAllocations` and `Fake.ProvisionAt`. [`internal/controller/controller.go`](../internal/controller/controller.go), `Controller.Provision`. [`internal/controller/reconcile.go`](../internal/controller/reconcile.go), `Controller.inventory`.

## Owner

Owner has two meanings in the code.

- In `internal/scheduler`, an owner is the person whose repositories submit jobs, stored in `scheduler.Job.Owner`. Dispatch rotates by owner, then by repository, and skips offline owners.
- In `internal/hosts`, the owner of a worker or workspace is the attempt ID on its owner label, as reported in an [inventory](#inventory). A matching label alone does not prove ownership. The controller also requires a matching [issued allocation](#issued-allocation).

The delivery plan also uses "NAS owner" for the operator who sets the capacity budget.

Source: [`internal/scheduler/scheduler.go`](../internal/scheduler/scheduler.go), `Job` and `State.next`. [`internal/hosts/host.go`](../internal/hosts/host.go), `Inventory` and `Host.ProvisionAt`.

## Pending reply

A reservation has a pending reply when the controller has reserved the slot but has not saved the host's allocation. The history stores the allocation as `null`. Only a job in the `booting` phase can have a pending reply. While a reply is pending, `Apply` normally returns `ErrPending`. It still accepts a failed cleanup report for a confirmed reservation so it can pause before requesting the next worker.

While a [quarantine](#quarantine) pause or a lower slot limit prevents provisioning, confirmed workers can finish and the queue can accept demand and capacity changes. The controller rejects attempts to boot or cancel an unconfirmed worker. Once all quarantines clear, the operator can resume even with replies pending. `Provision` then requests pending reservations in dispatch order with their original attempt IDs. It saves each reply before the next request. Only new workers need room under the current limit. A retry recovers an existing allocation.

After an interruption, only the first pending attempt can already have a worker or workspace from a lost reply. A resource or reply for a later pending attempt causes the [global block](#global-block-on-ambiguous-ownership). A reservation with a saved allocation is confirmed.

Source: [`internal/controller/controller.go`](../internal/controller/controller.go), `history.Reservations`, `Open`, `Controller.Apply` and `Controller.Provision`. [`internal/controller/reconcile.go`](../internal/controller/reconcile.go), `Controller.inventory`.

## Quarantine

A failed cleanup puts the job in the `quarantined` phase. The job keeps its slot. The controller records `cleanup <id> failed` when the caller reports a failure or when `Reconcile` finds only the worker or only its disk during cleanup.

The first quarantine pauses new starts across all slots, including worker requests for [pending reservations](#pending-reply). The controller saves the pause before any slot release in the same reconciliation. When an older history contains an active quarantine without a pause, `Reconcile` applies the pause after replay.

Only `Reconcile` can release the slot, once fresh inventory shows that both resources are gone. The controller returns `ErrQuarantined` on `resume` while any job remains quarantined. After the last release, starts still require an explicit `resume`. The CLI simulator holds only the affected slot unless the scenario includes `pause`.

Source: [`internal/scheduler/scheduler.go`](../internal/scheduler/scheduler.go), `quarantined` and `State.Cleanup`. [`internal/controller/controller.go`](../internal/controller/controller.go), `Controller.Apply` and `Controller.record`. [`internal/controller/reconcile.go`](../internal/controller/reconcile.go), `Controller.Reconcile`.

## Reconcile

`Controller.Reconcile` compares the saved reservations with the host's current inventory and issued allocations, then records the cleanup results. It never deletes or provisions a resource. After `Open`, `Apply` and `Provision` return `ErrUnreconciled` until `Reconcile` succeeds. A failed check or a failed save keeps them blocked. Only `Reconcile` can record a successful cleanup, and `Apply` rejects `cleanup <id> ok`. After an interruption, call `Open`, then `Reconcile`, then `Provision`.

Source: [`internal/controller/reconcile.go`](../internal/controller/reconcile.go), `Controller.Reconcile`. [`internal/controller/controller.go`](../internal/controller/controller.go), `Open` and `Controller.Apply`.

## Reservation

A reservation is the controller's record that an active job holds a [slot](#slot). `history.Reservations` maps each active job's attempt ID to its [allocation](#allocation). The allocation is `nil` while the [reply is pending](#pending-reply). `Apply` saves each event and every reservation that the event creates before `Provision` requests any worker. A reservation lasts until `Reconcile` records a successful cleanup.

Source: [`internal/controller/controller.go`](../internal/controller/controller.go), `history`, `Controller.Apply` and `Controller.record`.

## Revision

A `hosts.Revision` is a token that the host issues each time the controller saves its [history](#history). `CheckHistory` compares the controller's revision with the host's record and passes the next revision to the save function. The host advances its record only after the save succeeds. `hosts.Fake` uses random text. A host rejects every revision except its latest with `hosts.ErrOwnership`, so a stale copy or another history cannot provision. The file stores its revision, so a renamed file stays valid.

Source: [`internal/hosts/host.go`](../internal/hosts/host.go), `Revision` and `Host.CheckHistory`. [`internal/hosts/fake.go`](../internal/hosts/fake.go), `Fake.CheckHistory`. [`internal/controller/file.go`](../internal/controller/file.go), `history.save`.

## Slot

A slot is capacity for one job at a time. `config.Config.Capacity` computes the number of slots from the budget, the per-job cost and the job ceiling, as the [configuration contract](../PLAN.md#configuration-contract) describes. The scheduler starts a waiting job only while it is not paused and fewer jobs are active than there are slots. Each active job holds its slot from dispatch until a successful cleanup, through the `booting`, `running`, `exporting`, `cleaning` and `quarantined` phases. Lowering the slot count releases no held slot.

Source: [`internal/config/config.go`](../internal/config/config.go), `Config.Capacity`. [`internal/scheduler/scheduler.go`](../internal/scheduler/scheduler.go), `State.Dispatch` and `State.Cleanup`.
