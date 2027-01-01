# Contributing to iPerf3 Exporter

## Report a problem or suggest a change

Search [existing issues](https://github.com/edgard/iperf3_exporter/issues) first. Use the
[bug report or feature request form](https://github.com/edgard/iperf3_exporter/issues/new/choose)
for public feedback. For a suspected vulnerability, follow the
[security policy](SECURITY.md) and report it privately.

Follow the [code of conduct](CODE_OF_CONDUCT.md) in project discussions.

## Open a pull request

Use a [Conventional Commit](https://www.conventionalcommits.org/) title such as
`fix(api): handle missing inputs` or `docs: explain setup`. The title becomes the
squash commit subject. Choose `build`, `chore`, `ci`, `docs`, `feat`, `fix`, `perf`,
`refactor`, `revert`, `style` or `test`. A scope is optional. Put `!` before
the colon for a breaking change. CI checks the title again after edits.

Work on a branch based on `master`. Keep the change focused, explain why
it helps and link any related issue. Open the PR against `master`. In the PR
template, record what you tested and any checks you could not run.

Before merging, bring the branch up to date, resolve review conversations
and wait for the [required `Quality Gate`](.github/workflows/ci.yml) to pass.

Use the same convention for commits. Release Please reads the squash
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

## Check workflows

Run `actionlint -shellcheck shellcheck` and
`zizmor --offline --min-severity medium .github` from the repository root.
Quality Gate requires both checks. The [PR workflow](.github/workflows/ci.yml)
pins the tool images by digest.
