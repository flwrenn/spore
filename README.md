# Shared GitHub Actions runners

**Design proposal and offline demonstration.** No runner is installed. No credentials, real project names or NAS addresses belong in this folder.

The goal is to let several developers use spare hardware for selected private repositories without making the storage server unreliable. Each owner keeps their repositories and chooses which ones can use the service. Their development computers can be off during a build.

## Try a capacity change

Open [examples/capacity.html](examples/capacity.html) in a browser. It works offline. The numbers are illustrative. No part of the demo talks to GitHub or controls a machine.

1. Select **Try a RAM cut**. Two simulated jobs start with 8 GiB allocated to CI. The budget drops to 4 GiB. Both running jobs keep their reservations.
2. Select **Finish one job**. One job still occupies all available memory. The next one waits.
3. Switch to **Fixed limit only**. The second job now starts too early. This comparison shows why we check resource limits before every start.
4. Reset the example. Set the workspace to zero, finish the active job and verify that nothing starts. Restore the workspace and watch the next owner take a turn.
5. Open **View draft configuration** to save an example. This file is a proposal for a future configuration format. It cannot deploy anything.

The queue uses example owners A and B. The simulation treats job completion and cleanup as one successful event. A real scheduler must keep counting the slot until cleanup succeeds. This demo covers a planned budget reduction. A machine that physically loses RAM or storage mid-job can still fail.

## What to build together

| Responsibility | Suggested owner | First contribution |
| --- | --- | --- |
| Runner service | Project maintainer | Implement the offline planner and fair scheduling checks in [the delivery plan](PLAN.md). |
| Hosting | NAS owner | Confirm how much CPU, RAM, and disk space CI can use. Test recovery on disposable storage. |
| Repository access | Each repository owner | Select a private test repository and verify their own registration service can run with their laptop asleep. |

Start with a private collaboration repository. Use pull requests for examples, code and recovery procedures. Keep actual host configuration, enrollment records, private logs, credentials and generated state outside the checkout. The NAS owner should be able to change capacity without maintaining a fork. Review licensing and get contributors’ agreement before making anything public.

## What a successful pilot demonstrates

- A deliberately failing check produces a useful report. A fresh worker reruns the same commit.
- Another owner's waiting job gets a turn while the first owner still has work.
- A capacity reduction stops new starts until they fit. A failed cleanup takes the affected slot out of service.
- Removing a repository blocks new registrations. The administrator can pause all work and restore the last working configuration.
- No worker has NAS management rights, signing keys or production access. The service never requests a paid runner.

## Portfolio evidence

Publish only synthetic examples or material every owner approved. Start with a short recording of the capacity change and a diagram of who holds each credential. Later add one real pilot report with the baseline, the workload, job count, queue wait, startup time, cleanup failures and the impact on normal NAS use. Label simulations separately from live results. A documented failed cleanup and recovery is more persuasive than an unverified claim about savings.

Before a release, a second person should be able to install the pinned version, run a test, reduce capacity, diagnose a failure and roll back using only the supplied guide. [The delivery plan](PLAN.md) defines those checks.

## License

Spore is available under the [MIT License](LICENSE).
