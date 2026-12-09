# Execution Playbook: Running the Roadmap with Claude Code

How to work through [modernization-roadmap.md](modernization-roadmap.md) one item at a time with Claude Code. Item IDs (`SEC-1`, `DB-1`, …) refer to that document.

**In short:** one work item per session. Plan first, then implement. Track everything in GitHub issues. How much you hand to the agent should grow as the verification tooling grows.

---

## 1. Autonomy grows with the tooling

The early items build the tools that let Claude verify its own work:

| Item | What it provides |
|---|---|
| AGT-1 | `CLAUDE.md`: how to build, test, and generate; the invariants |
| DX-1 | `make dev` / `make check` with seed data |
| CI-1 | Required checks on every PR |
| TST-1 | Tests against a real Postgres |
| INF-3 | A preview environment per PR |
| TST-2 | E2E tests against previews |
| CD-1 / AGT-3 | Automatic deploys with rollback; merge policy by path |

How closely to supervise:

- **Phases 0–1 (no harness yet):** watch closely. Read every diff. The agent can't verify much by itself.
- **Phases 2–3 (checks and tests exist):** let `make check`, CI, and `/code-review` catch the routine problems. You review the plans and the risky paths.
- **Phases 4–5 (previews, E2E, canary rollback):** low-risk issues can run from issue to merge with no human action (see section 8). You review only the high-risk paths.

---

## 2. Turn the roadmap into GitHub issues first

Each Claude Code session starts with no memory of the others, so the issue is where context lives between sessions.

- Create **one issue per work item**, titled with its ID (for example `DB-1: Postgres on Kubernetes with tested backups`). Add **sub-issues** for anything bigger than about one PR. API-2, UI-2, DB-1, INF-2, and CD-1 each need several.
- Each issue should:
  - link to its roadmap section
  - copy over the "done when" criteria as an acceptance checklist
  - list the items it depends on
- Put the issues on a GitHub Project board, with a column per phase. The board replaces `TODOs.yaml`.
- Use labels for phase (`phase-0` … `phase-5`), risk (`risk:high` for scoring, migrations, authz, infra, prod deploy config), and `needs-human` (see section 5).
- Claude can draft all of these from the roadmap; you edit and approve them before they're created.

---

## 3. The loop for each item

1. **Start a fresh session in plan mode.** Point it at the issue, the roadmap section, and any ADRs it depends on. Don't carry one long session across items.
2. **Review the plan carefully.** This is where your attention pays off most. Check:
   - how the PRs are split
   - how each "done when" criterion will be verified
   - the decisions it wants from you
   - any scope creep
3. **Save the approved plan** in the issue, or in `docs/plans/<ID>.md` if it's long.
4. **Implement** on a branch or worktree, **one PR per sub-issue**.
5. **Run `/code-review` before reading the diff yourself.** Then review it, more or less closely depending on risk (section 6).
6. **Merge**, then close the loop:
   - if the plan changed, update the roadmap item or add an ADR in `docs/adr/`
   - update `CLAUDE.md` if a convention or command changed
   - tick the acceptance checklist on the issue

### Starting prompt template

> Read docs/roadmap.md item `<ID>` and GitHub issue #`<N>`. Explore the repo, then produce a plan: the PR breakdown, the files involved, how each "done when" criterion will be verified, and any decisions you need from me. Don't write code yet.

After you approve the plan:

> Implement PR 1 of the approved plan for `<ID>`. Run `make check` before opening the PR. In the PR description, list the acceptance criteria it covers and how you verified each.

---

## 4. Run independent tracks in parallel, but not shared files

After phase 1, these tracks barely overlap and can run as separate sessions in separate git worktrees:

- **Platform:** INF-*, DB-1, OBS-*
- **Domain:** DOM-2 (scoring engine and golden fixtures)
- **Design:** UI-1 (prototypes; mostly human review)

**Do one at a time** for anything that touches `api/openapi.yaml` or `db/migrations/`. Parallel edits there lead to painful conflicts in generated code and migration ordering.

---

## 5. Work only you can do (label it `needs-human`)

Plan for these early. They're what will block the agents.

| Category | Items |
|---|---|
| Accounts and money | Linode, Apple Developer ($99/yr), Google Play ($25), Grafana Cloud, the OIDC provider, Expo/EAS, the new GitHub repo |
| Secrets | Linode API token, SOPS age private key, Grafana write/read tokens, IdP client secrets. Keep them out of agent sessions. |
| Judgment calls | PRD-1 scope sign-off, UI-1 design review (with a couple of trip regulars), the OIDC vendor choice, store listing content |
| First runs of destructive operations | The first `tofu apply`, the DNS cutover (INF-6), restore drills (DB-1), and the v1 archive (HYG-2). Claude writes the code and runbooks; you run them until CI does. |

---

## 6. Review high-risk items closely, even late in the project

Read these diffs carefully no matter how mature the tooling is:

- **DOM-2 and anything in `scoring/`.** Wrong results here are invisible until someone disputes a match on the course.
- **API-3 and `db/migrations/`.** Check the expand/contract rule: migrations are never rolled back.
- **DB-1 and CNPG configuration.** Backups, retention, and roles.
- **SEC-2, API-5, and the authorization policy layer.**
- **`infra/` and the `deploy/` prod overlays.**

These are the same paths AGT-3 puts behind CODEOWNERS review, so reviewing them now is practice for the policy that will be enforced later.

---

## 7. Turn repeated steps into skills

When a procedure has been done about twice, have Claude write it up as a project skill (`.claude/skills/`) so later sessions follow the same steps. Likely candidates:

- **Add an endpoint:** spec → `make gen` → sqlc query → handler → authz matrix test → E2E test
- **Add a match format:** format file plus golden fixtures (DOM-2)
- **Add a migration:** expand/contract checklist, Atlas lint
- **Add a platform app:** Argo CD Application, SOPS secret, Grafana dashboard/alert as code
- **Trip prep:** switch to the season profile (INF-5), arm the freeze (CD-2), run the load test (TST-4)

---

## 8. End state: issue-driven autonomy

Once CD-1 and AGT-3 are done:

1. You (or a scheduled agent) write an issue using the agent task template: problem, acceptance criteria, how to verify.
2. Labeling it triggers the **Claude Code GitHub Action**, which plans, implements, and opens a PR.
3. CI, the preview environment, and E2E tests validate it. `/code-review` comments on it.
4. If it only touches low-risk paths, it merges automatically. CD-1 then ships it through staging to a prod canary, with automatic rollback.
5. High-risk paths wait for your review. During a freeze window (CD-2), everything stops at staging.

At that point most of your work is writing good issues and reviewing the risky PRs.

---

## Suggested first steps

1. **SEC-1 and SEC-2 in the current repo.** They're small, they matter even if v2 slips, and they're a low-stakes way to try the plan → PR → review loop.
2. **Draft the GitHub issues** from the roadmap (section 2), in the new repo once HYG-1 creates it.
3. **Create the `needs-human` accounts** (section 5) early, so they don't block phase 1.
