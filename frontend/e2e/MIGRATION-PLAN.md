# Cypress → Playwright migration plan

> **Temporary file.** Progress tracker for the Cypress→Playwright e2e migration, seeded from issue
> [#9712](https://github.com/kiali/kiali/issues/9712). Delete this file before merging the migration
> to `master`. Porting conventions live in `AGENTS.md` (also temporary); the permanent user guide is
> `README.md`.

## Landing strategy (updated 2026-11-27)

The migration lands on `master` via **`epic/playwright-migration-rebased`** — a branch created
from current `master` with the full migration as a single commit on top (real delta vs master:
227 files, no backend `.go` changes outside test hooks). Sequence:

1. PR into `epic/playwright-migration-rebased` — runs **Playwright CI**
   (`playwright-ci.yml`, base-branch filter on the rebased branch).
2. PR `epic/playwright-migration-rebased` → `master` — runs **Kiali CI** (`kiali-ci.yml`,
   unmodified: backend + all Cypress suites, coexistence validation) **and** Playwright CI
   (`playwright-ci.yml` also triggers on base `master`).
3. Cutover PR — remove Cypress + Cypress devDependencies, delete this file and `e2e/AGENTS.md`,
   consolidate CI.

Why a new branch: kiali/kiali only allows **squash** PR merges. The earlier rebase PRs
(#10435/#10497/#10575) were squash-merged into `epic/playwright-migration`, so the epic carried
master's content but never master's *ancestry* — an epic→master PR showed a 1194-file diff
crediting ~4 months of master's own work to the migration. A branch based directly on current
`master` needs no ancestry repair and squash is harmless there. `epic/playwright-migration`
remains as the historical record.

## Acceptance criteria (from #9712)

- [x] Decision made on Cucumber BDD vs native Playwright — **native Playwright Test** (PR #10174)
- [x] Playwright installed and configured with projects matching current test suites (PR #10174)
- [ ] All existing Cypress tests migrated to Playwright
- [x] JUnit reporting preserved for CI integration (PR #10174)
- [x] CI workflows updated (`hack/run-integration-tests.sh` and GitHub Actions) — all 13 Playwright
  suites have `hack/run-integration-tests.sh` branches and GitHub Actions workflows
- [x] AGENTS.md and developer documentation updated (root `AGENTS.md`, `e2e/AGENTS.md`, and
  `e2e/README.md` reviewed and brought current in the branch review; cutover-time doc updates
  remain, tracked under "Cutover & docs")
- [ ] Cypress and all Cypress-specific devDependencies removed
- [x] `@smoke` tests pass (~32 scenarios, PR #10174)
- [x] `@core-1` and `@core-2` tests pass — core-1 done (144 tests, PR #10195/#10220); core-2 done
  (PR #10269)
- [x] `@core-caching` tests pass — ported on epic branch (playwright-core-caching CI); green in the
  2026-11-25 all-gate runs
- [x] Multi-cluster and ambient test suites pass — all suites green in the 2026-11-25 all-gate runs
  (PR #10575, two consecutive all-green full runs)
- [ ] OSSMC plugin mode tested and working
- [ ] Equivalent-or-better failure investigation tooling is available versus Cypress
- [x] Failed Playwright tests automatically capture screenshots and preserve videos in CI artifacts
  (PR #10174/#10220)
- [x] Playwright traces are retained on failure (or first retry) and are viewable from archived
  artifacts (PR #10174/#10220)
- [x] CI archives actionable test reports/logs (`combined-report.xml` and test result artifacts)
- [x] CI continues to archive Kiali server and operator logs for cluster-side failure diagnosis
  (verified in branch review: all 13 Playwright integration workflows run `hack/ci-get-debug-info.sh`
  on failure)
- [ ] Environment snapshot capture remains available for downstream reporting/debugging workflows

## Decisions & tracking

- [x] Decision documented: GitHub Playwright smoke/core suites use **in-cluster** Kiali (MetalLB,
  `web_root=/kiali`, anonymous until token auth.setup), matching Cypress frontend fidelity and
  ambient. Offline stays on `kiali run offline`. The Cypress `local` suite is ported as
  **`playwright-local`** (local `kiali` binary + smoke suite; the "Local-kiali" mesh scenario runs
  and must pass there), replacing the interim use of in-cluster `playwright-smoke` in the
  local+offline job.
- [x] Decision documented: **Native Playwright Test** (not `playwright-bdd`) — self-contained
  `.spec.ts` + Page Object Models; no third-party Gherkin dependency. (PR #10174)
- [x] React fiber policy documented: prefer `data-test` / DOM assertions; no new `page.evaluate()`
  fiber walking without a TODO. `data-ready` DOM attribute demonstrated on MiniGraphCard.
  (PR #10217, PR #10220)
- [x] CI strategy documented: **coexistence on `master` first**; LTS/supported branches after master
  cutover (see "Landing strategy" above)
- [ ] Private pipelines (Jenkins) included in cutover acceptance — not GitHub Actions only
- [ ] Epic broken into sub-issues (Phase 0 spike, migration skill, smoke, core-1, core-2, specialized,
  OSSMC, Jenkins, Cypress removal)
- [x] Suite tags: use Playwright's native `tag` option via centralized exports in
  `e2e/utils/suite-tags.ts`, not title-only strings. Non-project conditions (e.g.
  `@prometheus-disabled`) are additional `tag` values combined with the suite tag (e.g.
  `smokeAndPrometheusDisabled`); such tests mock the condition themselves (e.g. `page.route` on
  `/api/config`) and run in the normal suite — no `annotation` API usage.
  (PR #10174 review, PR #10195, PR #10217)
- [x] Test-migration PR scope: only `data-test` attributes and `aria-label` additions in source code.
  No ESLint fixes, refactors, or production behavioral changes — those go to dedicated PRs targeting
  `master`. (PR #10217 — StatefulFilters revert)
- [x] Auth setup failure handling: write empty `storageState` then fail via `expect().toContain()`,
  not `throw`. Hard throws produce zero JUnit output; `expect` produces 1 FAILED + 18 SKIPPED.
  (PR #10217)
- [x] `playwright:run:last-failed` removed — `--last-failed` overwrites `playwright/blob-report/` and produces
  misleading Jenkins failure counts. CI reports reflect the full first pass only. (PR #10195)
- [x] Decision documented: **`@offline` uses Cypress-style dual tags** — `suite-tags.ts` exports
  (`core1AndOffline`, `core2AndOffline`, `coreCachingAndOffline`, `ambientAndOffline`) rerun live-cluster
  tests in the `offline` Playwright project (139 tests with `@offline` vs 146 Cypress `@offline` tag
  instances). Offline-only specs live under `e2e/tests/offline/`. Follow-up in
  [#9712](https://github.com/kiali/kiali/issues/9712): validate graph/metrics helpers against
  must-gather archives (not a separate Gherkin port).
- [x] Playwright offline **must-gather setup** matches Cypress **#10565** (2026-12-02, `95c0f0975`):
  when `SAIL=false`, `hack/run-integration-tests.sh` calls `hack/offline/supplement-must-gather.sh`
  after the maistra image so istioctl installs still archive bookinfo/peers (avoids empty offline UI
  and 90-minute CI timeouts).
- [x] OpenShift **code-exchange failure** ported in `kiali_login.spec.ts` (skipped when
  `getAuthStrategy` ≠ `openshift`).
- [x] **"Login to two different openshift clusters"** ported to `kiali_login.spec.ts`
  (`@multi-cluster`, skipped unless `getAuthStrategy` is `openshift`). Primary-remote KinD CI runs
  anonymous auth, so like the Cypress original it only executes against an openshift-auth
  multicluster (e.g. OCP east/west); west-cluster credentials come from `WEST_USERNAME` /
  `WEST_PASSWD` via `clusterCredentials()`.

## Phase 0 — Infrastructure

- [x] `@playwright/test` ≥1.48 installed in `frontend/` (pin documented, e.g. v1.61.x)
- [x] `playwright.config.ts` with projects matching CI suites via `grep` tags
- [x] `BasePage` with `getBySel()`, `waitForLoad` — **no** `robustClick` / `retryOnError` (PR #10174)
- [x] `auth.setup.ts` / `storageState` handles: `anonymous`, `openshift`, `openid` (Keycloak).
  Unimplemented `token` fails gracefully via `expect().toContain()`. (PR #10174, #10217)
- [ ] `cleanup` fixture established (replaces `@clean-istio-namespace-resources-after`-style hooks)
- [x] Shared utils ported: navigation, table, `linkSelector`, transition, namespace, suite-tags
  (PR #10174, #10195, #10217)
- [x] JUnit reporter configured (built-in Playwright reporter — no Cypress multi-reporter stack)
  (PR #10174)
- [x] `yarn playwright:run:smoke` passes headless (PR #10174)
- [ ] Playwright MCP (`@playwright/mcp`) produces a valid `browser_snapshot` of the Kiali UI
- [ ] Kiali-specific migration skill added (adapted from
  [openshift/console#16315](https://github.com/openshift/console/pull/16315)): auth strategies, graph
  WebSocket mocking, OSSMC proxy patterns, vendored-code boundary
- [ ] At least one smoke path verified OSSMC-safe: `linkSelector()` + `**/api/**` route patterns

## Migration completeness

- [ ] All existing Cypress Gherkin scenarios migrated to Playwright `.spec.ts` + Page Object Models
  under `frontend/e2e/`
- [ ] `page.routeWebSocket()` used alongside `page.route()` wherever graph/watch APIs are mocked
- [ ] React fiber usages (`getReact` / `waitForReact` / `getCurrentState` / `getProps`) replaced with
  `data-test` or DOM assertions (no residual Cypress React helpers). Graph topology fiber reads remain
  with TODO (PR #10220).
- [x] `@smoke` suite passes (~32 scenarios, PR #10174)
- [x] `@core-1` suite passes (144 tests, PR #10195 + #10220)
- [x] `@core-2` suite passes (PR #10269; colliding K8s Gateway wizard on `issue9712_missing_merged_e2e`)
- [x] `@core-caching` suite ported (playwright-core-caching CI; in-cluster Kiali with health/graph cache)
- [x] `@crd-validation` suite ported (28 tests; `playwright-core-optional` CI; run `yarn playwright:run:core-optional`; green in the 2026-11-25 gate runs)
- [x] `@perses` suite ported (2 tests; run `yarn playwright:run:perses` or `yarn playwright:run:core-optional`; green in the 2026-11-25 gate runs)
- [x] `@ambient` suite ported (`playwright-ambient` CI; in-cluster Kiali; Healthy filter + edge floors + ztunnel logs)
- [x] `@waypoint` suite ported (PR #10365; full `waypoint.feature` + waypoint logs;
  `playwright-ambient` CI runs ambient, then `yarn playwright:run:waypoint`)
- [x] `@waypoint-tracing` suite ported (PR #10388; `playwright-ambient` → `yarn playwright:run:waypoint`;
  heatmap hover scenarios deferred)
- [x] `@ambient-multi-primary` suite ported (`playwright-ambient-multi-primary` CI; KinD multi-primary ambient)
- [x] `@waypoint-multicluster` suite ported (PR #10390; 5 scenarios;
  `playwright-ambient-multi-primary` CI sets `--waypoint true`, then runs ambient-multi-primary + waypoint-multicluster)
- [x] `@multi-cluster` suite passes (Playwright specs + `playwright-primary-remote` CI; run `yarn playwright:run:multi-cluster`; green in the 2026-11-25 gate runs)
- [x] `@multi-primary` suite ported (PR #10389 + #10408; `playwright-multi-primary` CI on
  openid/Keycloak; mesh, west
  wizards incl. graph context menu / side panel, istio config list, `@authorization` limited-user
  RBAC and restricted remote-namespace graphs)
- [x] `@multi-mesh` suite ported (Playwright specs + `playwright-multi-mesh` CI; run `yarn playwright:run:multi-mesh`)
- [x] `@external-kiali` suite passes (Playwright + `playwright-external-kiali` CI; OpenID auth)
- [x] `@tracing` suite passes (Playwright specs + `playwright-tempo` CI; run `yarn playwright:run:tracing`)
- [x] `@offline` suite ported — dual-tagged reruns + offline specs (`yarn playwright:run:offline`);
  must-gather path aligned with Cypress #10565 (`95c0f0975`). Tag-instance counts: 146 Cypress vs
  139 Playwright — see **Coverage gap audit** (not every delta is a missing scenario).
- [x] `@ai-chatbot` suite ported (`playwright-ai-chatbot` / `yarn playwright:run:ai-chatbot`)
- [x] Perf suite ported (`playwright-perf.config.ts` / `yarn playwright:run:perf`; `e2e/perf/`,
  text report written by `e2e/perf/perfReporter.ts`)
- [x] Master-drift scenarios ported (2026-11-27): appearance suite (light/dark, contrast modes,
  project felt theme — `e2e/tests/appearance/`), AI chatbot not-allowed tooltip, workload Envoy
  memory overview, and the mesh "Kiali and observability hidden by default" check — Cypress
  scenarios added to master after the epic started that the port had missed
## Coverage gap audit (2026-12-02)

Recount after `95c0f0975` (offline must-gather / #10565 parity) and `a4d1f1b6d` (Playwright CI /
`SAIL_ARG`). Cypress counts are Gherkin scenario tag instances (feature-level tags included);
Playwright counts are `test('…', <suite-tags export>)` per `playwright.config.ts` project grep.

Recount 2026-12-08 (after the core-2 ports and the two-cluster login port): the earlier
Playwright columns were undercounted — several "audit optional" deltas had already closed.

| Suite / filter | Cypress tags | Playwright project tests | Notes |
|----------------|-------------|---------------------------|-------|
| `@smoke` | 33 | 34 | OK |
| `@core-1` | 122 | 147 | +25; Playwright splits some Gherkin scenarios into finer tests |
| `@core-2` | 41 | 41 | OK after porting "User enables kiali" and "K8s Gateway with an address" |
| `@core-caching` | 162 | 164 | OK |
| `@crd-validation` + `@perses` | 30 | 30 | OK |
| `@ambient` | 9 | 9 | OK |
| `@waypoint` | 38 | 38 | OK |
| `@waypoint-tracing` | 13 | 13 | OK |
| `@ambient-multi-primary` | 7 | 7 | OK |
| `@waypoint-multicluster` | 5 | 5 | OK |
| `@multi-cluster` not `@multi-primary` | ~85* | 82 + 2 mutations | OK; two-cluster login adds 1 (openshift-gated) |
| `@multi-primary` | 23 | 23 | OK |
| `@multi-mesh` | 4 | 4 | OK |
| `@external-kiali` | 2 | 2 | OK |
| `@tracing` | 9 | 9 | OK |
| `@offline` | 146 | 139 | Dual-tag model; not 1:1 instance count |
| `@ai-chatbot` | 43 | 41 | OK; Cypress feature file has an exact duplicated scenario pair (161/185) |

\*Cypress `cypress:run:multi-cluster` uses `@multi-cluster and not @multi-primary`.

### Gherkin scenarios not migrated (kiali repo)

- None. The last exclusive gap — `kiali_login.feature` **Login to two different openshift
  clusters** — was ported (skip-gated; runs only on openshift-auth multicluster). The core-2
  deltas closed too: **User enables kiali** (mesh) and **Create a K8s Gateway with an address**
  (IPAddress mode + validation + preview assertion) are ported.

### Port fidelity bugs (ported but wrong / vacuous — fix before cutover)

- [x] `GraphPage.expectNamespaceDropdownSorted` — opened the list and compared checkbox
  `value`s like Cypress (`GraphPage.ts`); stale checkbox, verified fixed.
- [x] `graph_toolbar.spec.ts` — "Graph alpha namespace with query params" uses `120` /
  "Last 2m" like Cypress; stale checkbox, verified fixed.

### Infra / cutover blockers (not missing `.feature` ports)

- [x] `demoApps.ts` still shells out to `hack/istio/cypress/*.sh` — relocate before Cypress removal.
  Done: scripts moved to `hack/istio/demos/`.
- [ ] `token` auth in `auth.setup.ts` (KinD/Jenkins token CI).
- [ ] OSSMC tranche (`sidebar_navigation`, `@skip-ossmc` run strategy under kiosk, plugin sync).
- [x] Playwright smoke GitHub workflow (`integration-tests-frontend-playwright.yml`) — no
  `combined-report.xml` artifact upload (other Playwright workflows have JUnit).
  Done: `junit-frontend-playwright-smoke-report` artifact added.
- [ ] React fiber reads in `graphTopology.ts` / `meshTopology.ts` (TODO #9712).
## CI / pipelines

- [x] During migration: Playwright runs **alongside** Cypress in GitHub Actions for migrated suites
  (coexistence) (PR #10195 — `integration-tests-frontend-playwright-core-1.yml`)
- [x] `hack/run-integration-tests.sh` updated for `playwright-smoke`, `playwright-core-1`,
  `playwright-core-2`, `playwright-core-caching`, `playwright-core-optional`,
  `playwright-ambient`, `playwright-ambient-multi-primary`, `playwright-external-kiali`, `playwright-primary-remote`,
  `playwright-multi-primary`, `playwright-offline`, `playwright-ai-chatbot`, `playwright-tempo`, and
  `playwright-multi-mesh` suites
  (PR #10174, #10195, #10220, #10269, #10292; ambient #10319; multi-mesh #10370; multi-primary #10389;
  AI chatbot + tempo on epic branch)
- [x] `hack/run-integration-tests.sh` updated for all remaining Playwright projects
  (`playwright-local` was the last one — the local-binary port of the Cypress `local` suite)
- [x] GitHub Actions workflows updated for Playwright (JUnit artifacts, screenshots/traces on failure)
  (PR #10174, #10220; core-caching, external-kiali, offline, AI chatbot, and tempo Playwright workflows)
- [ ] Jenkins / private nightly pipelines updated and green for Playwright suites before Cypress
  removal
- [x] Cutover gate: **2+ consecutive all-green** Playwright runs covering all suites before Cypress is
  removed — met 2026-11-25 (PR #10575, two consecutive all-green full runs)

## OSSMC

- [ ] `hack/copy-frontend-src-to-ossmc.sh` updated to sync Playwright e2e (and stop syncing Cypress
  once cut over)
- [ ] OSSMC-specific tests migrated (`sidebar_navigation`, any non-vendored support: visit/request
  rewriting, Console login, guided tour)
- [ ] OSSMC plugin mode verified: Console proxy API paths + `linkSelector` (kiosk `<button data-href>`)
  work under Playwright
- [ ] OSSMC Cypress test image / Dockerfile updated or replaced for Playwright

## Cutover & docs

- [ ] Cypress and all Cypress-specific `devDependencies` removed from `frontend/package.json` (and
  OSSMC `plugin/package.json`)
- [ ] Cypress configs, support, feature files, and Cucumber preprocessor config removed
- [ ] `.mcp.json` / `AGENTS.md`: Playwright MCP debugging guidance replaces
  `CYPRESS_REMOTE_DEBUGGING_PORT=9222` Cypress CDP section
- [ ] Zero Cypress e2e references remaining in Kiali and OSSMC codebases (perf suite migrated or
  explicitly deferred with follow-up issue)
- [ ] LTS/supported-branch backport strategy executed or explicitly deferred with a tracked follow-up
- [ ] Delete temporary `MIGRATION-PLAN.md` and `AGENTS.md`; fold any lasting guidance into `README.md`

## Open questions

- **Graph topology DOM hooks:** PR #10220 uses `page.evaluate()` to walk React's fiber tree for graph
  topology assertions. A TODO marks this for migration to DOM/`data-test`. What `data-test` attributes
  or DOM hooks should graph components expose? (raised by hhovsepy, acknowledged by jshaughn)

## Action items
- [x] Port or permanently defer **Login to two different openshift clusters** with tracked issue
  Ported, skip-gated on openshift auth.
- [x] Relocate `hack/istio/cypress/` demo hook scripts used by `e2e/utils/demoApps.ts`
- [x] Upload JUnit from Playwright smoke workflow (`integration-tests-frontend-playwright.yml`)
- [ ] Replace remaining React fiber reads in `graphTopology.ts` with `data-test` / DOM attributes
  (PR #10220 TODO)
- [x] Extract the duplicated React-fiber boilerplate (`getReactFiber` / `getComponentName` /
  `getStateFromFiber`, ~120 lines in `graphTopology.ts` and `meshTopology.ts`) into a shared
  `utils/reactFiber.ts`. Done via `ensureReactFiberHelpers()`: a self-contained `page.evaluate`
  callback installs `window.__kialiFiber` (idempotent, per-document — no `addInitScript` timing
  constraints), and the topology callbacks read it as a global. The fiber walk itself remains
  (TODO #9712 DOM hooks).
- [ ] Implement `token` auth strategy in `auth.setup.ts` (`openid` done for external-kiali)
- [ ] Create `cleanup` fixture (`cleanup.trackNamespace()`) for demo mutation teardown (PR #10195
  pattern)
- [ ] Create dedicated PR to `master` for StatefulFilters ESLint cleanup — 19 pre-existing violations
  deferred from PR #10217
- [ ] Port OSSMC-specific suites — all standalone suites are ported (core-2 #10269, ambient
  #10319, waypoint 37 tests on `issue9712_waypoint`, multi-cluster `0a19cbda5`); remaining: OSSMC
  `sidebar_navigation` and other non-vendored support (see "OSSMC")
- [ ] Add `page.routeWebSocket()` where graph live updates are mocked
- [ ] Verify TextInputGroupMain `data-test` scoping — PF renders `data-test` on outer `<div>`, not
  inner `<input>`; assess if PF should be patched or if `getByTestId().locator('input')` is sufficient
  (PR #10217)
- [ ] Add `data-test` on `StatefulFilters` overflow button area — verify `collapsedTextProps` in PF6
  LabelGroup (PR #10174 review)
- [ ] OSSMC Playwright sync and Cypress cutover ([#9712](https://github.com/kiali/kiali/issues/9712)
  later phases)

## Waypoint port plan (`@waypoint`)

**CI:** Reuse `playwright-ambient` (same KinD ambient Sail + demos as Cypress `frontend-ambient`).
Run ambient to completion, then `yarn playwright:run:waypoint` (`waypoint` + `waypoint-tracing`).
Project `waypoint` greps `@waypoint` (not `@waypoint-tracing`).

**Specs (`frontend/e2e/tests/waypoint/`):**
| File | Coverage |
|------|----------|
| `waypoint.spec.ts` | Setup/enrollment, bookinfo list/details/ztunnel/logs/graph/istio/namespaces |
| `waypoint_demo_graph.spec.ts` | `waypoint-*` demo-NS graph matrix |
| `waypoint_demo_details.spec.ts` | Demo-NS Waypoint tab / L7 links |
| `waypoint_sidecar_ambient.spec.ts` | Sidecar↔ambient graph, config issues, Add to Ambient |
| `waypoint_tracing_*.spec.ts` | `@waypoint-tracing` mesh/details/logs/graph/tooltip heat maps |
| `waypoint_multicluster.spec.ts` | `@waypoint-multicluster` on ambient multi-primary (`bookinfo-waypoints`) |

**Separate tags (not the single-cluster `@waypoint` port):** `@waypoint-tracing`, `@waypoint-multicluster`

## Waypoint-tracing port (`@waypoint-tracing`)

**CI:** Same `playwright-ambient` job; after ambient, `yarn playwright:run:waypoint` runs
`--project=waypoint` then `--project=waypoint-tracing` (depends on `waypoint-setup`).

**Ported:** mesh waypoints + ztunnel side panels; workload/service/app trace + span UI; workload logs
spans; graph side-panel Traces tab; tooltip heat-map hover scenarios (reviews app/service/workload,
`waypoint_tracing_heatmap.spec.ts`) via `hoverTraceScatterplotWithMinSpans`.

**Softened:** span-details tests assert `Duration` only (`expectSpanDetails({ expectMetricsLoaded: false })`):
ambient waypoint spans often keep the "Load statistics" button because Prometheus stats queries don't
match waypoint traffic (see `StatsComparison` gating in `SpanTable.tsx`). The strict metrics-loaded
assertion remains the default for the `@tracing` (Tempo) suite. Revisit if/when waypoint stats
queries match.

## Waypoint multicluster (`@waypoint-multicluster`)

**CI:** Same job as `@ambient-multi-primary` (`playwright-ambient-multi-primary`). Setup uses
`--waypoint true` so baseline `bookinfo` stays L4 and `bookinfo-waypoints` is enrolled for L7.
Run ambient-multi-primary, then `yarn playwright:run:waypoint-multicluster` with unique blob names.

**Divergence:** the traces scenario uses `reviews-v1` (east) instead of the ported cypress
scenario's `productpage-v1`: both are east-only workloads in the `bookinfo-waypoints` split, and
`reviews-v1` traces proved stable under waypoint L7 attribution in this environment.

### Learned lessons (converting ambient → waypoint)

1. **Same CI cluster as ambient** — no separate KinD job; enrollment is test-time (`istio.io/use-waypoint`).
2. **Traces Background ≠ Tempo** — poll gateway/workload traces on ambient (Jaeger-style); deep UI is `@waypoint-tracing`.
3. **Graph edge counts are floors** — use `expectTrafficEdgesAtLeast` / Prometheus-inclusive helper.
4. **Reuse ambient POM** — extend `GraphPage` / `WorkloadDetailsPage` / `NamespaceDetailPage`.
5. **Serial `beforeAll` is expensive** — one readiness wait per describe file; demo NSs share ambient install.
6. **No Cypress mentions in `frontend/e2e/`** — keep conversion notes here / in `README.md`.
