# Contributing to iPerf3 Exporter

## Report a problem or suggest a change

Search [existing issues](https://github.com/edgard/iperf3_exporter/issues) first. Use the
[bug report or feature request form](https://github.com/edgard/iperf3_exporter/issues/new/choose)
for public feedback. For a suspected vulnerability, follow the
[security policy](SECURITY.md) and report it privately.

## Open a pull request

Work on a branch based on `master`. Keep the change focused, explain why
it helps and link any related issue. Open the PR against `master`. In the PR
template, record what you tested and any checks you could not run.

Before merging, bring the branch up to date, resolve review conversations
and wait for the [required `Quality Gate`](.github/workflows/ci.yml) to pass.

Use Conventional Commits for commits and PR titles. Release Please reads the squash
commit to decide which version to publish. See the [title examples](README.md#contributing).

## Get started

Install the [development prerequisites](README.md#development-prerequisites).
Use a local iPerf3 server for probe tests. If a change affects metrics,
include an example of the previous and proposed output using sample labels.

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
