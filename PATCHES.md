# dkctl patches on top of K9s

This fork of [derailed/k9s](https://github.com/derailed/k9s) is embedded in
[dkctl](https://github.com/ideyedi/dkctl) as `dkctl tui`. dkctl imports
`github.com/derailed/k9s/cmd` through a `replace` directive, so the module path
stays `github.com/derailed/k9s`. Go's `internal/` rule cannot be bypassed by
`replace`, which is why everything dkctl needs is exposed from the public
`cmd` package.

- Base: upstream tag `v0.60.0` (commit `04f008ac9822ce10cac1483a45e372ae75a6208d`,
  annotated tag object `8ba95809922e8a15e0c85dd6137d7f8b2a7d175c`)
- Branch: `dkctl/v0.60.0`, one commit per patch
- Tags: `v0.60.0-dkctl.N`
- Every modified upstream file keeps its SPDX and `Copyright Authors of K9s`
  header and gains a `// Modified for dkctl: ...` line (Apache-2.0 §4(b)).
- The fork's `LICENSE` is upstream's and is unchanged.

P1–P4 make k9s embeddable. P5 onwards are display fixes for dkctl's
operators. Per-context skin loading needs no patch: v0.60.0 already reads
`k9s.skin` from `clusters/<cluster>/<context>/config.yaml`
(`internal/config/data/context.go`, `internal/ui/config.go` `activeSkin`).

## P1 — public entry points

- Files: `cmd/root.go` (`ExecuteArgs`, `ValidateConfig`), tests `cmd/dkctl_p1_test.go`
- API:
  - `func ExecuteArgs(use string, args []string) error` — sets `rootCmd.Use`,
    `rootCmd.SetArgs(args)` (nil becomes `[]string{}` so cobra never falls back
    to `os.Args[1:]`) and returns `rootCmd.Execute()`'s error. Never calls
    `os.Exit`. `Execute()` is unchanged.
  - `func ValidateConfig(kind string, data []byte) error` — validates against
    the embedded k9s JSON schemas (`internal/config/json`). Kinds: `config`,
    `hotkeys`, `aliases`, `plugins`, `views`, `skin`, `context`.
- Rebase notes: check that `rootCmd` is still a package variable and that
  `data.JSONValidator` and the schema constants (`K9sSchema`, `HotkeysSchema`,
  `AliasesSchema`, `ViewsSchema`, `SkinSchema`, `ContextSchema`,
  `ValidatePlugins`) still exist.

## P2 — lazy log location and SetupLogging

- Files: `cmd/root.go` (`init`, `ensureLogLoc`, `logFilePath`, `logFileFromArgs`,
  `SetupLogging`, `run`, `--logFile` flag), `cmd/info.go` (`printInfo`),
  tests `cmd/dkctl_p2_test.go`
- Why: upstream `init()` called `config.InitLogLoc()`, which creates the log
  directory (xdg state dir) as soon as the package is imported — before an
  embedding program can set `K9S_LOGS_DIR`/`K9S_CONFIG_DIR`.
- Change: `InitLogLoc` runs once through `sync.Once` (`ensureLogLoc`) from
  `run()`, `printInfo()` and `SetupLogging()`. The `--logFile` default is now
  `""`; an empty value means `config.AppLogFile`.
- API: `func SetupLogging(args []string) error` — the logic of upstream
  `main.go`'s `init()`: finds `--logFile X`/`--logFile=X` in `args` (default
  `config.AppLogFile`), registers klog flags on a **new private FlagSet**
  (never `flag.CommandLine`) and sets `log_file`, `logtostderr=false`,
  `alsologtostderr=false`, `stderrthreshold=fatal`, `v=-10`. Returns errors
  instead of panicking. Setting `log_file` also prevents klog from creating
  files in `os.TempDir()`.
- Rebase notes: re-check every `init()` in `cmd/` and `internal/` for
  filesystem side effects; check `config.InitLogLoc`/`AppLogFile` and the
  upstream `main.go` klog settings.

## P3 — injectable kubectl executable

- Files: `internal/view/kubectl.go` (new: `KubectlResolver`,
  `SetKubectlResolver`, `resolveKubectl`, `pluginCommand`),
  `internal/view/exec.go` (`prepKubectl`/`runK`, `prepKubectlOneShot`/`runKu`),
  `cmd/root.go` (`SetKubectl`), tests `internal/view/dkctl_kubectl_test.go`
- Why: k9s runs an external `kubectl` for edit, shell/attach, cp, node shell
  and apply/delete. dkctl embeds kubectl and must not require one in `PATH`.
- Change: `exec.LookPath("kubectl")` in `runK`/`runKu` is replaced by the
  resolver `(bin string, prefix []string, err error)`. The default resolver
  is the upstream `LookPath` (an `exec.ErrDot` result is still rejected).
  `prefix` is prepended to the assembled arguments. The argument assembly was
  moved into `prepKubectl`/`prepKubectlOneShot` (unchanged logic) so it can be
  unit-tested without suspending the TUI.
- API: `func SetKubectl(bin string, prefixArgs ...string)` in `cmd`
  (dkctl calls `SetKubectl("<dkctl path>", "kubectl")`).
- Call sites covered (v0.60.0): `runK` ← `editRes` (browser.go, workload.go,
  live_view.go), `(*Xray).editCmd`, `shellIn`, `attachIn`, `(*Pod).transferCmd`,
  `sshIn`; `runKu` ← `(*Dir).applyCmd`, `(*Dir).delCmd`. No other code looks up
  kubectl; node drain/cordon, logs and describe use client-go only.
- Rebase notes: `grep -rn 'runK(\|runKu(\|LookPath(' internal/ cmd/` and make
  sure every kubectl lookup goes through `resolveKubectl`.

## P4 — plugins with `command: kubectl`

- Files: `internal/view/actions.go` (`executePlugin`)
- Change: when `p.Command == "kubectl"` and a custom resolver was installed
  (P3), the binary becomes the resolver's `bin` and its `prefix` is prepended
  to the plugin args (`pluginCommand`). Any other command is untouched;
  without a custom resolver behaviour is upstream's.
- Rebase notes: check that `executePlugin` still builds a `shellOpts` from
  `p.Command`/`args`.

## P5 — version header with a pre-release suffix

- Files: `internal/model/semver.go` (`versionRX`), tests
  `internal/model/semver_test.go`
- Why: dkctl builds k9s with `cmd.version=v0.60.0-dkctl.N`. Upstream's
  `versionRX` only accepts `vX.Y.Z`, so the header showed `K9s Rev: v0.0.0`.
- Change: `versionRX` also accepts a semver pre-release or build suffix
  (`-…`, `+…`) and ignores it. The header shows the core version
  (`v0.60.0`); `dev` and other non-semver strings still parse as `v0.0.0`.
- Rebase notes: check `versionRX` and that `ClusterInfo.Refresh` still turns
  `K9sVer` into `NewSemVer(...).String()`.

## P6 — node requests and limits as a share of allocatable

- Files: `internal/dao/node.go` (`podStats`, `nodePodStats`, `addResources`,
  `List`, `Get`), `internal/render/node.go` (`defaultNOHeader`, `defaultRow`,
  `NodeAllocated`), `go.mod` (`k8s.io/component-helpers` becomes direct),
  tests `internal/dao/node_test.go`, `internal/render/node_test.go`
- Why: the node view showed usage against allocatable (metrics-server) but
  not how much of the node is already reserved, which is what scheduling and
  `kubectl describe node` "Allocated resources" report.
- Change: new columns after `PODS`: `%CPU-REQ`, `%MEM-REQ` and, in wide mode,
  `%CPU-LIM`, `%MEM-LIM`. The value is the sum of the effective requests
  (limits) of the pods on the node that are not `Succeeded` or `Failed`, from
  `resourcehelper.PodRequests`/`PodLimits` (init containers and overhead
  included, the same helpers `kubectl describe node` uses), divided by the
  node's allocatable and floored. The sums ride on the pod list that already
  feeds `PODS`, so they need no metrics-server and are `n/a` when
  `disablePodCounting` is set.
- Rebase notes: check that `podCounts`/`podStats` is still the only pod walk
  in `dao/node.go`, the column order in `defaultNOHeader` against
  `defaultRow`, and the `getPodsTotalRequestsAndLimits` helper in
  `k8s.io/kubectl/pkg/describe` for changes in how requests are summed.

## P7 — Kubernetes wording for two states

- Files: `internal/render/container.go` (`ToContainerState`, `ColorerFunc`),
  `internal/render/types.go` (`Terminated`), `internal/render/node.go`
  (`status`), tests `internal/render/dkctl_p7_test.go`
- Why:
  - a container whose state is `terminated` without a reason was shown as
    `Terminating`, which reads as "still stopping".
  - the node status fell back to `Unknown` only when `len(res) == 0`, but
    `res` is always a 10-slot slice, so a node without a `Ready` condition
    showed an empty STATUS where `kubectl get nodes` shows `Unknown`.
- Change: the container state reads `Terminated` (same row colour as before);
  the node fallback checks the number of statuses written.
- Rebase notes: check `ToContainerState` and `status` in `render/node.go`.

## P8 — Kubernetes wording in menu hints

- Files: `internal/view/owner_extender.go`, `internal/view/browser.go`,
  `internal/view/container.go`, `internal/view/pf_extender.go`,
  `internal/view/event.go` (labels only)
- Change:
  - `Jump Owner` → `Go To Owner` (follows `ownerReferences`)
  - `Warp To Namespace` → `Go To Namespace`
  - `PortForward` (containers) → `Port-Forward`, as the other views and
    `kubectl port-forward` spell it; `Show PortForward` → `Show Port-Forward`
    (kept singular: the plural is one column too wide for the pod view hints
    at 120 columns)
  - events view `Toggle Faults` → `Warnings Only` (it filters `type`
    Warning/Error; the list-wide `Toggle Faults` that filters on `VALID` keeps
    its name)
- Keys and behaviour are unchanged. The k9s docs still use the old labels.
- Rebase notes: `grep -rn 'Jump Owner\|Warp To\|"PortForward"\|Show PortForward' internal/view`
  must find nothing; re-check new upstream hints for the same terms.

## P9 — flash messages without emoji

- Files: `internal/ui/flash.go` (`SetMessage`; `flashEmoji` and the emoji
  constants removed), tests `internal/ui/flash_test.go`
- Why: every flash line started with 😎/😗/😡. `k9s.ui.noIcons` removes them
  but also removes the `[R]`/`[RW]` read-only marker next to the context,
  which dkctl relies on.
- Change: the flash shows the text only. The level still shows in the text
  colour (warn orange, error orangered). `noIcons` keeps its other effects.
- Rebase notes: check `Flash.SetMessage` and that no other caller formats a
  flash with an emoji prefix.

## Upgrading to a new upstream release

```bash
git fetch upstream --tags
git switch -c dkctl/vX.Y.Z dkctl/v0.60.0
git rebase --onto vX.Y.Z v0.60.0
# alternative: git switch -c dkctl/vX.Y.Z vX.Y.Z && git cherry-pick v0.60.0..dkctl/v0.60.0
go build ./... && go test -p 1 ./cmd/... ./internal/view/... ./internal/config/... ./internal/ui/... ./internal/render/... ./internal/model/... ./internal/dao/...
git tag vX.Y.Z-dkctl.1
```

Keep `dkctl/v0.60.0` and its tags. Upgrade dkctl's kubectl (k8s.io modules) to
the same k8s minor in the same change.
