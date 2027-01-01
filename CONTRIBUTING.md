# Contributing to iPerf3 Exporter

## Report a problem or suggest a change

Search [existing issues](https://github.com/edgard/iperf3_exporter/issues) first. Use the
[bug report or feature request form](https://github.com/edgard/iperf3_exporter/issues/new/choose)
for public feedback. For a suspected vulnerability, follow the
[security policy](SECURITY.md) and report it privately.

Follow the [code of conduct](https://github.com/edgard/.github/blob/master/CODE_OF_CONDUCT.md) in project discussions.

## Open a pull request

Follow the [shared PR and title guidelines](https://github.com/edgard/.github/blob/master/CONTRIBUTING.md#open-a-pull-request).
The PR title becomes the squash commit subject. CI checks it again after edits.

Before merging, bring the branch up to date, resolve review conversations
and wait for the [required `Quality Gate`](.github/workflows/ci.yml) to pass.

Use the same convention for commits. Release Please reads the squash
commit to decide which version to publish. See the [title examples](README.md#contributing).

## Get started

Install the [development prerequisites](README.md#development-prerequisites).
Use a local iPerf3 server for probe tests. If a change affects metrics,
include an example of the previous and proposed output using sample labels.

## Developer commands

Install [Task](https://taskfile.dev/installation/) (`brew install go-task` on macOS).
Run `task setup` and `task check` for Go, lint and offline release tests. CI also runs vulnerability, fuzz, cross-build and container checks. The existing Make targets remain available.
Use `task --list` for the available commands.

## Check your change

Run these commands from the repository root for Go changes.

```sh
make test
make vet
make lint
```

See [Building and testing](README.md#building-and-testing) for the container
and Prometheus checks. For release tooling, run
`python3 -B -m unittest discover -s .github/scripts`.

## Check workflows

Follow the [shared workflow checks](https://github.com/edgard/.github/blob/master/CONTRIBUTING.md#check-workflows).
The [PR workflow](.github/workflows/ci.yml) pins the shared checks and keeps
this project’s tests and Quality Gate local.
