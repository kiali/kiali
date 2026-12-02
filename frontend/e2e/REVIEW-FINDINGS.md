# Playwright Migration — Branch Review Findings

Post-rebase adversarial review of **PR #10629** (`epic/playwright-migration-rebased`, head
`a4d1f1b6d`, 5 commits on top of current `master` `41f03945e`; real delta 228 files,
+25,337/−77 — new `frontend/e2e/` Playwright tree, 16 GitHub workflow files, small `src`
hooks, `hack/run-integration-tests.sh` branches). Cypress suites remain in place for
coexistence.

This document supersedes the first-pass review of the pre-rebase `epic/playwright-migration`
branch. Four fresh-context review angles:

1. Recheck of the first-pass findings against the current head
2. Conventions and docs compliance (`frontend/e2e/AGENTS.md`, `MIGRATION-PLAN.md`, `README.md`)
3. Test correctness and port fidelity (against the Cypress originals in `frontend/cypress/`)
4. CI workflows, config structure, and maintainability

All four returned **OK with notes**. No P0 findings.

## Recheck of first-pass findings (13 items)

| # | First-pass finding | Verdict at `a4d1f1b6d` |
|---|--------------------|------------------------|
| 1 | Vacuous namespace-dropdown sort assertion | **VALID** — still present (see P1-1) |
| 2 | Dead make targets for perf suite | **FIXED** — `make/Makefile.ui.mk:33-46` now defines `perf-tests-run/gui` and `playwright-perf-tests-run/gui`; `frontend/package.json` has both `playwright:run:perf` and `playwright:perf`; docs match |
| 3 | `waitForTimeout(600)` vs flat AGENTS.md ban | **VALID** — `frontend/e2e/pages/GraphPage.ts:1152`, still not in the sanctioned-exceptions list |
| 4 | PF-class click in AiChatbotPage | **VALID** — `AiChatbotPage.ts:206-207` (`.pf-v6-c-switch`); note the source Switch already has `data-testid="chatbot-always-navigate-switch"` (`frontend/src/components/ChatBot/ChatBotFooter.tsx`), so a clean fix is now trivial |
| 5 | Fiber walks outside sanctioned list | **VALID** — `utils/meshTopology.ts:33,239`, `utils/tracingHelpers.ts:117-124`; sanctioned list still names only `graphTopology.ts` |
| 6 | Cypress-mention comments in e2e code | **VALID** — `utils/kialiUrl.ts:12-13`, `utils/suite-tags.ts:74,86` (`demoApps.ts:65,149` are functional script paths, not violations) |
| 7 | MIGRATION-PLAN offline-status contradiction | **VALID** — counts still disagree (13 vs 146 vs ~167); see P2-5 |
| 8 | Duplicated `expectTableHeadings` | **VALID** — `ServicesPage.ts:84-89`, `WorkloadsPage.ts:54-59` vs `utils/table.ts:181-186` |
| 9 | ~19 identical `use` blocks in playwright.config.ts | **VALID** — `playwright.config.ts:105-216` (19 blocks) + `playwright-perf.config.ts` |
| 10 | Over-exports / dead export | **VALID** — all 7 `waypointHelpers.ts` exports unused outside the file; `multiCluster.ts:13` `cluster2Context` dead |
| 11 | MeshPage monaco duplication | **FIXED** — `MeshPage.ts` now uses `utils/monacoEditor.ts` only; no new duplication introduced |
| 12 | `ListPage.filterBy` silent fall-through | **VALID** — `ListPage.ts:54-95`, no else-throw |
| 13 | Rebase debt | **RESOLVED** — branch is 5 commits on top of current master, 0 behind. Residual: `e2e/AGENTS.md` + `MIGRATION-PLAN.md` still merge to master with this PR; their deletion is a tracked cutover item |

New-instance scan (same issue classes): no new `waitForTimeout` uses, no new PF-class
interactions, no new Cypress-mention comments, no new dead exports. **No new P0/P1 defects
introduced by the rebase.**

---

## P1 — fix before cutover

### 1. Vacuous test: namespace-dropdown sort assertion can never fail *(carried over from first pass, unchanged)*

- **File:** `frontend/e2e/pages/GraphPage.ts:742-747`, used by `tests/graph/graph_toolbar.spec.ts:5-8` (`core1AndOffline` — runs in core-1 and offline CI).
- **Issue:** The helper queries `[data-test="namespace-dropdown"] label`, but `data-test="namespace-dropdown"` is on the **MenuToggle** (`frontend/src/components/Dropdown/NamespaceDropdown.tsx:147`), which contains no `label` elements. The checkboxes/labels live in the sibling `DropdownList` (`namespace-dropdown-list`, line 159), mounted only when open — and the helper never opens the dropdown. `allTextContents()` always returns `[]`; `expect([]).toEqual(sorted [])` passes unconditionally. The sort behavior is not tested at all. The Cypress original (`cypress/integration/common/table.ts:140-148`) opened the dropdown and asserted `length > 1` checkboxes before comparing — the real assertion was dropped in port.
- **Fix:** open the toggle, read checkbox values from the open list, assert count > 1 and sorted order:
  ```ts
  async expectNamespaceDropdownSorted(): Promise<void> {
    await this.getBySel('namespace-dropdown').click(); // open the toggle
    const labels = await this.getBySel('namespace-dropdown-list')
      .locator('input[type="checkbox"]')
      .evaluateAll(inputs => inputs.map(i => i.value));
    expect(labels.length).toBeGreaterThan(1);
    const sorted = [...labels].sort((a, b) => a.localeCompare(b));
    expect(labels).toEqual(sorted);
    await this.page.keyboard.press('Escape'); // close
  }
  ```

### 2. Cutover breakage: Playwright `demoApps.ts` depends on scripts inside the Cypress tree *(new)*

- **Files:** `frontend/e2e/utils/demoApps.ts:65` (`hack/istio/cypress/get-node-architecture.sh`) and `:149` (`hack/istio/cypress/<app>-status.sh` — `bookinfo-status.sh`, `error-rates-status.sh`, `loggers-status.sh`, `sleep-status.sh`).
- **Issue:** `ensureDemoApp()` — the demo-app precondition layer for every Playwright suite — shells out to scripts under `hack/istio/cypress/`. `MIGRATION-PLAN.md` "Cutover & docs" removes Cypress configs/support/feature files and requires "Zero Cypress e2e references remaining", but has **no item to relocate `hack/istio/cypress/*.sh`**. Deleting the Cypress tree per the plan as written breaks every suite's demo-app hooks at cutover time.
- **Fix:** add a cutover action item to move these scripts to a Cypress-neutral path (e.g. `hack/istio/`) and update `demoApps.ts`, or explicitly list them as retained shared scripts.

### 3. Scope disclosure: production behavioral refactor in `src` beyond the declared PR scope *(new)*

- **File:** `frontend/src/components/Tab/Tabs.tsx` (+66/−9 in this PR's delta; commit `0d0221756`, reviewed separately as PR #10634 against the migration branch).
- **Issue:** The change replaces the flex/absolute-overlay tab layout with CSS grid and adds a `ResizeObserver` + PF `Tabs` ref plumbing (`handleScrollButtons()` re-measure) and mount/unmount lifecycle. Two problems:
  - PR #10629's body describes the `src` delta as "16 `data-test`/`aria-label` hooks" — it does not disclose a production layout refactor.
  - `frontend/e2e/AGENTS.md` "PR scope" (its own contract, merged by this PR) states: *"only `data-test` attributes and `aria-label` additions. No ESLint fixes, refactors, React key changes, or production behavioral changes — those go to dedicated PRs targeting `master`."*
- **Fix:** either disclose the Tabs fix in the PR body and sanction it in the e2e docs (it was separately reviewed as #10634), or land it via a dedicated PR to `master` and drop it from this branch. The current state — rule text, PR body, and actual delta all disagree — is the revert-risk pattern the AGENTS.md "StatefulFilters lesson" warns about.

---

## P2 — report-only

### 4. `waitForTimeout(600)` in GraphPage contradicts the flat AGENTS.md ban

- **File:** `frontend/e2e/pages/GraphPage.ts:1152` (`refreshGraphTimes`), with a debounce-justifying comment.
- Only `waitForTimeout` in the tree; still not in the *Sanctioned exceptions* section of `frontend/e2e/AGENTS.md`. Fix: add it to the list with the debounce rationale, or replace with a deterministic signal (e.g. `expect.poll` on graph edge count / spinner disappearance, which `waitForLoadingComplete` already awaits).

### 5. MIGRATION-PLAN.md internal inconsistencies

- Offline status still told three ways: "Decisions & tracking" (subset of 13, re-runs follow-up) vs "Migration completeness" (all 146: 139 dual-tagged + offline-specific) vs `README.md` (~167 tests). 139+13=152≠146.
- Landing strategy says "real delta: 227 files" — actual is 228.
- Checked CI item says "all **13** Playwright suites have branches/workflows"; the same file and README enumerate **14**.
- Stale unchecked box "[ ] `hack/run-integration-tests.sh` updated for all remaining Playwright projects" directly below the checked all-suites box.
- Fix: reconcile to one true number each; delete the stale checkbox.

### 6. PF internal classes used for *interaction* in AiChatbotPage

- **Files:** `AiChatbotPage.ts:206-207` (`.pf-v6-c-switch` click) and `:324` (`button.pf-m-clickable` for YAML attachment). Sanctioned exception 1 covers only reads/hovers.
- Fix is now cheap for the switch: the source already has `data-testid="chatbot-always-navigate-switch"` (`frontend/src/components/ChatBot/ChatBotFooter.tsx`). Add `data-test` to the attachment button too.

### 7. New React fiber walks outside the sanctioned-exceptions list

- **Files:** `utils/meshTopology.ts:33,239`, `utils/tracingHelpers.ts:117-124` (Victory scatter-point walk). Both carry `TODO(#9712)` markers, satisfying the MIGRATION-PLAN "no new fiber walks without a TODO" policy — but the sanctioned list in `frontend/e2e/AGENTS.md` still names only `graphTopology.ts`. Fix: extend the list or land DOM hooks.

### 8. Cypress-mention comments inside `frontend/e2e` code

- **Files:** `utils/kialiUrl.ts:12-13`, `utils/suite-tags.ts:74,86`. Reword to describe behavior standalone (e.g. "translates OSSMC kiosk route prefixes").

### 9. Copy-pasted `expectTableHeadings` (3 copies)

- `ServicesPage.ts:84-89`, `WorkloadsPage.ts:54-59` — byte-identical private copies; `utils/table.ts:181-186` already exports the same helper. Delete the privates, delegate.

### 10. ~19 identical `use: { ...devices['Desktop Chrome'], storageState: AUTH_FILE }` blocks

- `frontend/playwright.config.ts:105-216`, plus `playwright-perf.config.ts` duplicating the main config's `use` fragment (baseURL/ignoreHTTPSErrors/testIdAttribute/viewport/timeouts). Hoist a shared `const chromeAuth = ...` (and optionally a shared `use` fragment module).

### 11. Over-exported internals and dead export

- `utils/waypointHelpers.ts`: all 7 exports used only inside the file — drop the `export` keyword.
- `utils/multiCluster.ts:13`: `cluster2Context` dead (single repo-wide occurrence = its definition). Delete.

### 12. `ListPage.filterBy` hardcoded filter-name lists with silent fall-through

- `ListPage.ts:54-95` — a typo'd filter name silently applies no filter. Minimum fix: `else throw`. Better: typed map of filter name → kind.

### 13. Workflow duplication: 14 near-identical suite workflows (~2,100 lines copy-paste)

- 14 per-suite `.github/workflows/integration-tests-frontend-playwright-*.yml` × ~152 lines; siblings differ only in suite names, paths, and timeouts (~10–20 lines). A single reusable workflow with a `strategy.matrix: suite` (the `workflow_call` pattern `test_backend`/`build_*` already use) plus per-suite inputs would collapse this to one ~160-line file. The drift below proves the maintenance risk is real. Consider consolidating in a follow-up PR after landing.

### 14. Smoke workflow drifted from its siblings

- `integration-tests-frontend-playwright.yml` (113 lines vs 152): missing `stern_logs` input, `BUILD_BRANCH` env, resource sampler start/stop, resource-telemetry artifact, and — most notably — **no junit `combined-report.xml` artifact upload** (only debug-info + playwright-report). Every other suite uploads `junit-…-report`.
- Report-upload condition split: `core-1`, `core-2`, and `playwright.yml` use `if: failure()` for the Playwright HTML report; the other 11 use `if: always()`. Pick one convention.

### 15. Smoke suite runs twice per full CI run

- `playwright-ci.yml` wave-1 runs the smoke workflow (full KinD setup + `playwright-smoke`), and wave-2's `local_offline` job re-runs `--test-suite playwright-smoke` (full setup again) before `--tests-only` offline (`integration-tests-frontend-playwright-local-offline.yml:98-101`). The offline step needs a live cluster on the same runner, but the duplicated smoke run costs ~20-30 min per `ci-full` run. Consider `--setup-only` reuse or offline-only setup.

### 16. Negative-count race in `waitForLoadingComplete`

- `utils/transition.ts:9-12` — `toHaveCount(0)` on `loading-screen`/`login-form`/spinner resolves immediately if checked before React mounts the initializing screen (right after `page.goto`). Currently mitigated by later auto-waiting assertions, but a render-delayed login form could let a test proceed unauthenticated. Consider asserting a positively-rendered app landmark first.

---

## Fixed since first pass

- **Make targets:** `perf-tests-run/gui` and `playwright-perf-tests-run/gui` now exist (`make/Makefile.ui.mk:33-46`); docs match.
- **MeshPage monaco duplication:** `MeshPage.ts` now imports from `utils/monacoEditor.ts` only.
- **Rebase debt:** branch is based directly on current master (0 commits behind); the doc-deletion contract is a tracked cutover item.

## Verified clean (no findings)

- All documented `yarn playwright:run:*` scripts exist and map to real projects; all 14 `playwright-*` hack suites wired in `hack/run-integration-tests.sh` and in workflows; no suite-name typos; env vars passed are all read.
- No `nth-child` / `li[role="none"]` / `placeholder=` selectors; no Cypress retry patterns (`robustClick`, `retryOnError`, manual click loops); no title-embedded `@tags` (suite tags via `utils/suite-tags.ts`); no `process.env` auth reliance; no `--last-failed` usage.
- Logout spec uses empty `storageState` and does not invalidate the shared `AUTH_FILE`; `auth.setup.ts` writes empty state before failing for JUnit output.
- All `data-test`/`getByTestId` values resolve in `src/` (template-literal matches verified); port fidelity of the sampled suites (services, workloads, wizard_istio_config, waypoint, overview, graph toolbar) is otherwise full-strength.
- Workflows: action SHAs pinned and identical across all 15 files; `permissions: read-all`; no `pull_request_target`; no secrets; `PLAYWRIGHT_BLOB_NAME` unique per suite; ambient suites' inline blob-name + stash handling correct; `ci-full` wave gating matches its documented design.
- `.gitignore` covers `frontend/playwright/`; perf baselines deliberately tracked at `frontend/e2e/perf/fixtures/baselines.json`.

## How to verify

All findings were derived from the PR branch head, not from review prose. To reproduce:

```bash
git remote add upstream https://github.com/kiali/kiali.git 2>/dev/null || true
git fetch upstream master pull/10629/head
git checkout a4d1f1b6d            # PR #10629 head, 5 commits on top of master 41f03945e
git diff --stat upstream/master...HEAD | tail -1   # 228 files, +25337/-77
```

**P1-1 (vacuous namespace-sort test):**

```bash
sed -n '740,748p' frontend/e2e/pages/GraphPage.ts        # helper never opens the dropdown
rg -n 'namespace-dropdown' frontend/src/components/Dropdown/NamespaceDropdown.tsx
# 147: data-test="namespace-dropdown" is on the MenuToggle (no <label> inside)
# 159: DropdownList (namespace-dropdown-list) is a sibling, mounted only when open
sed -n '140,148p' frontend/cypress/integration/common/table.ts  # Cypress original opens + asserts length > 1
```

**P1-2 (demoApps.ts depends on Cypress-tree scripts):**

```bash
rg -n "cypress" frontend/e2e/utils/demoApps.ts            # :65 get-node-architecture.sh, :149 <app>-status.sh
ls hack/istio/cypress/                                    # bookinfo-status.sh, error-rates-status.sh, ...
sed -n '/^## Cutover & docs/,/^## Open questions/p' frontend/e2e/MIGRATION-PLAN.md
# no item relocates hack/istio/cypress/*.sh; "zero Cypress e2e references" box would force a blind move
```

**P1-3 (Tabs.tsx beyond declared PR scope):**

```bash
git diff upstream/master...HEAD --stat -- frontend/src/components/Tab/Tabs.tsx   # +66/-9
git show 0d0221756 --stat                                # the layout fix commit (PR #10634)
rg -n -A3 '^## PR scope' frontend/e2e/AGENTS.md          # "only data-test/aria-label additions"
```

**P2 spot-checks:**

```bash
rg -n 'waitForTimeout' frontend/e2e/                                     # only code use: GraphPage.ts:1152 (other hits are docs)
rg -n 'pf-v6-' frontend/e2e/pages/AiChatbotPage.ts                       # :206-207, :324 interactions
rg -n '__reactFiber' frontend/e2e/utils/                                 # meshTopology, tracingHelpers, graphTopology
rg -ni 'cypress' frontend/e2e/utils/kialiUrl.ts frontend/e2e/utils/suite-tags.ts
rg -n 'expectTableHeadings' frontend/e2e/pages/ frontend/e2e/utils/table.ts
rg -c "storageState: AUTH_FILE" frontend/playwright.config.ts             # 20 matches = 19 use blocks + auth setup
rg -n 'export (const|function|async function)' frontend/e2e/utils/waypointHelpers.ts  # 7 exports, all file-local
rg -n 'cluster2Context' frontend/e2e/  # single e2e occurrence = definition
sed -n '54,95p' frontend/e2e/pages/ListPage.ts                           # filterBy fall-through, no else-throw
# workflow duplication/drift:
for f in .github/workflows/integration-tests-frontend-playwright-*.yml; do wc -l "$f"; done
rg -n 'combined-report.xml' .github/workflows/integration-tests-frontend-playwright.yml   # no match (smoke)
rg -n 'if: failure\(\)' .github/workflows/integration-tests-frontend-playwright-*.yml    # 3 of 14 differ
rg -n 'playwright-smoke' .github/workflows/integration-tests-frontend-playwright-local-offline.yml  # double run
sed -n '9,12p' frontend/e2e/utils/transition.ts                          # toHaveCount(0) mount race
# MIGRATION-PLAN counts:
rg -n '13 tests|146|~167|227 files|all 13 Playwright' frontend/e2e/MIGRATION-PLAN.md frontend/e2e/README.md
```

**Fixed-since-first-pass claims:**

```bash
rg -n 'perf-tests-(run|gui)|playwright-perf-tests' make/Makefile.ui.mk   # targets now exist
rg -n 'monacoEditor' frontend/e2e/pages/MeshPage.ts                      # imports the shared util
git log --oneline upstream/master..HEAD                                  # 5 commits ahead, 0 behind
```

## Verdict

**OK with notes** (all four reviewers). No P0. Recommended before cutover: fix the vacuous
namespace-sort test (P1-1) — either in the landing PR or an immediate follow-up; add the
`hack/istio/cypress` script-relocation item to the cutover plan (P1-2); and reconcile the
Tabs.tsx scope story across PR body, AGENTS.md, and the actual diff (P1-3). All P2 items are
safe to defer to follow-up PRs.

Related: #9712, #10629, #10628
