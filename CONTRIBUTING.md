# Contributing to Spore

Spore simulates GitHub Actions runner capacity and job scheduling. You can reproduce a queue decision without access to a NAS, a private repository, or a GitHub token.

## Choose a change

- **Try the demo.** Open [the capacity example](examples/capacity.html) locally. Select **Try a RAM cut** and follow the [walkthrough](README.md#explore-without-installing-go). Report any step where the result differs.
- **Improve a guide.** Try a command on your platform and explain which step was unclear.
- **Test a queue decision.** Add a short scenario using the instructions below.

Search [open issues](https://github.com/flwrenn/spore/issues) before proposing a change. For a new host platform or a change to scheduling policy, describe the use case first so we can agree on the expected behavior. Small fixes can go straight to a pull request.

Keep examples fictional. Remove credentials, private repository names, host addresses, and raw logs from reports, screenshots, and commits. Follow the [security policy](SECURITY.md) for vulnerabilities and the [code of conduct](CODE_OF_CONDUCT.md) in discussions.

## Run the CLI

Fork Spore, clone your fork, and create a branch from the latest `main`. Run these commands from the repository root with Go 1.24 or newer. They work without Make on Linux, macOS, and Windows.

```sh
go test ./...
go run ./cmd/spore simulate examples/pilot.events
```

Look for `cleanup A1 failed`. Alice's first worker still holds the slot. After `cleanup A1 ok`, Bob's B1 starts ahead of Alice's A2. The last line should show an empty queue and no active jobs.

## Add a scheduling scenario

For example, what happens if the host runs out of workspace while A1 still holds a slot?

1. Copy [pilot.events](examples/pilot.events) to a new file under `examples/`. Give it a name that describes the behavior.
2. Keep the three enqueue events. Use `capacity 1 4 8 0` to set the workspace budget to zero. Finish A1, fail cleanup once, then retry it.
3. Restore the budget with `capacity 1 4 8 48`. Finish and clean up B1 and A2. The [event reference](docs/spore.md#scenario-format) lists the available commands.
4. Run the simulator with your file. No job should start while workspace is zero. B1 should start when capacity returns, followed by A2 after B1's cleanup.
5. Add a test beside [TestPilotTrace](cmd/spore/simulate_test.go). Use `checkTrace` to assert which event starts each job. It also checks that the queue drains and the replay is deterministic.

## Submit a pull request

For Go changes, format the files you touched with `gofmt`. Run `make verify` to repeat the Linux CI checks for stable Go. It checks formatting, runs vet, tests with and without the race detector, and runs both demos.

Without Make, you can still run vet and the regular tests.

```sh
go vet ./...
go test -count=1 ./...
```

If you changed `.github/review/`, also run `python3 -B -m unittest discover -s .github/review`. For documentation changes, try the relevant steps and check the links.

Write each commit subject as `type(scope): summary`, such as `fix(controller): keep a slot until its disk is gone`. Start the summary in lowercase and keep the subject within 72 characters. Say why in the body, after a blank line. Use `feat`, `fix`, `test`, `docs`, `refactor`, `perf`, `style`, `build`, `ci` or `chore` for the type. Use the package or area for the scope, such as `controller`, `hosts`, `scheduler`, `cli` or `scripts`. Leave out the scope for a change that spans the repository, such as `docs: …`. For a bug fix, commit a failing test first as `test(scope): reproduce …`, then the fix that makes it pass. CI checks the format. To check it yourself, run `git fetch https://github.com/flwrenn/spore main`, then `scripts/commit-lint.sh FETCH_HEAD..HEAD`. In a fork, `origin/main` can be out of date.

Pull requests merge by rebase, so each commit lands on `main` as you wrote it. Never merge `main` into your branch. Rebase onto it when you need a change from it or have a conflict. Your branch doesn't have to be up to date with `main` otherwise.

Push your branch to your fork and open a pull request against `flwrenn/spore` on `main`. Write its title in the commit format, and fill in the template. Name any checks you couldn't run. GitHub hosts the [CI jobs](.github/workflows/ci.yml). Keep public pull requests off private runners.

A pull request into `main` needs an approval from CodeRabbit or the project owner. When yours is ready to merge, follow the [review routine](.github/review/README.md#if-you-are-not-the-owner).

Submit only work you have the right to contribute under the MIT license.
