# Spore

Spore plans capacity for self-hosted GitHub Actions runners. Set a Linux host budget, then replay a queue to see how projects take turns. The **offline prototype** runs locally, with synthetic data. It makes no GitHub requests, starts no VMs and uses no Actions minutes.

The eventual service will use spare hardware for private repositories selected by each owner. GitHub permissions stay with the owner. Enrolling a project means trusting the host administrator to inspect its code and build output. The [delivery plan](PLAN.md) separates the working prototype from the steps still needed for a live pilot.

## Run the offline pilot

Use Go 1.24 or newer. The CLI uses only the Go standard library. Run these commands from the repository root on Linux, macOS or Windows.

```sh
go test ./...
go run ./cmd/spore plan
go run ./cmd/spore simulate examples/pilot.events
```

The sample allows **one job**. Look for `cleanup A1 failed` in the output. A1 still holds the slot. After `cleanup A1 ok`, Bob's B1 starts ahead of Alice's A2. Later, `held=2/1` shows two existing jobs finishing after the budget shrinks to one.

If Make is installed, `make check` checks formatting, runs vet and tests the project. `make demo` builds the CLI and runs the pilot. See the [command guide](docs/spore.md) for the configuration fields, JSON output and scenario format.

To try a restart, [save the queue after a failed cleanup and resume it in a second process](docs/spore.md#resume-after-a-simulated-restart). Spore checks that the simulated host still accounts for every occupied slot before processing the next event.

## Follow a worker from boot to cleanup

```sh
go run ./cmd/spore simulate -lifecycle examples/worker.events
```

In this [worker scenario](examples/worker.events), Alice's build fails and its cleanup needs a retry. Watch `held=1/1` while Bob waits. Once Alice's worker is gone, Bob's build succeeds but its diagnostics export fails. Spore reports the two results separately. The remaining jobs cover a failed boot, cancellation and a successful run.

Run `make lifecycle` for the same demo or see the [event guide](docs/spore.md#simulate-the-worker-lifecycle) to write your own. The simulation creates no machines and stores no build logs.

## Change the host budget

Copy [capacity.example.json](capacity.example.json) to `local/capacity.json` in a new `local` directory. Edit the copy when capacity changes. Git ignores that directory. Set the CPU, RAM and disk space available to CI after other NAS services have their share. Choose a ceiling with `max_jobs`. The lowest limit wins.

```sh
go run ./cmd/spore plan -config local/capacity.json -current capacity.example.json -reserved 1
```

The preview shows how many additional jobs fit. A zero budget pauses starts. A change to the resources required per job calls for a full drain before testing the new worker size. These checks use the values in the files. A live pilot will also need to verify actual host resources.

## Explore without installing Go

Open [examples/capacity.html](examples/capacity.html) in a browser. It works offline. The numbers are illustrative. No part of the demo talks to GitHub or controls a machine.

1. Select **Try a RAM cut**. Two simulated jobs start with 8 GiB allocated to CI. The budget drops to 4 GiB. Both running jobs keep their reservations.
2. Select **Finish one job**. One job still occupies all available memory. The next one waits.
3. Switch to **Fixed limit only**. The second job now starts too early. This comparison shows why we check resource limits before every start.
4. Reset the example. Set the workspace to zero, finish the active job and verify that nothing starts. Restore the workspace and watch the next owner take a turn.
5. Open **View draft configuration** and save the JSON under `local/capacity.json`. Check it with the preview command above.

The browser demo combines completion and successful cleanup into one click. The CLI models them separately, including failures. Both simulate a planned budget reduction. A machine that physically loses RAM or storage mid-job can still fail.

## Continuous integration

The [CI workflow](.github/workflows/ci.yml) checks pull requests and pushes to `main`. You can also start it manually from the Actions tab. The jobs run only in a public repository, so a private copy spends none of its owner's included Actions minutes.

GitHub hosts every job, and `check` passes only when all the others did. The Linux job with stable Go runs `make verify`. Run the same command locally to check formatting, run vet, test with and without the race detector, and run both demos.

A second Linux job runs vet and the race tests with the Go version in `go.mod`, the oldest version Spore supports. Windows and macOS each run the tests and build the CLI. Keep public contributions on these hosted runners, away from the NAS and private build credentials.

## Contribute

You can help without a NAS or a GitHub runner. Try the [browser demo](examples/capacity.html), improve a walkthrough, or add a scheduler test. The [contributing guide](CONTRIBUTING.md) walks through a first change.

Use synthetic examples in public issues and pull requests. Follow the [security policy](SECURITY.md) for suspected vulnerabilities and the [code of conduct](CODE_OF_CONDUCT.md) in project discussions.

### Pilot responsibilities

| Responsibility | Suggested owner | First contribution |
| --- | --- | --- |
| Runner service | Project maintainer | Show that owners keep taking turns through a disconnect and reconnect, using synthetic queues ([#13](https://github.com/flwrenn/spore/issues/13)). |
| Hosting | NAS owner | Confirm how much CPU, RAM, and disk space CI can use. Test recovery on disposable storage. |
| Repository access | Each repository owner | Select a private test repository and verify their own registration service can run with their laptop asleep. |

## What a successful pilot demonstrates

- A deliberately failing check produces a useful report. A fresh worker reruns the same commit.
- Another owner's waiting job gets a turn while the first owner still has work.
- A capacity reduction stops new starts until they fit. A failed cleanup pauses all new starts until the operator verifies cleanup and resumes.
- Removing a repository blocks new registrations. The administrator can pause all work and restore the last working configuration.
- No worker has NAS management rights, signing keys or production access. The service never requests a paid runner.

## Portfolio evidence

Publish only synthetic examples or material every owner approved. Start with a short recording of the capacity change and a diagram of who holds each credential. Later add one real pilot report with the baseline, the workload, job count, queue wait, startup time, cleanup failures and the impact on normal NAS use. Label simulations separately from live results. A documented failed cleanup and recovery is more persuasive than an unverified claim about savings.

Before a release, a second person should be able to install the pinned version, run a test, reduce capacity, diagnose a failure and roll back using only the supplied guide. [The delivery plan](PLAN.md) defines those checks.

## License

Spore is available under the [MIT License](LICENSE).
