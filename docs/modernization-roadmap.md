# May Ham Scoreboard: Modernization Roadmap

Written December 2026, after the May 2026 trip. This document has three parts:

1. A short assessment of where the project stands today.
2. The target architecture.
3. A list of work items, grouped into workstreams and roughly ordered.

Each work item is meant to be pasted into an agent session as the starting point for a detailed plan. Items have IDs like `INF-3` so they can refer to each other.

**How to run this roadmap with Claude Code** (issue setup, the per-item loop, prompt templates, what needs a human, review priorities) is in [execution-playbook.md](execution-playbook.md).

Existing data does not need to be migrated. The plan assumes a clean break: archive the current production database once, then start fresh.

**Decisions made (December 2026).** These are written into the items below. In the new repo, record each one as an ADR under `docs/adr/` (part of AGT-1).

| # | Decision | Choice | Affects |
|---|---|---|---|
| 1 | Product scope | Multi-tournament, not self-serve multi-tenant. Groups are dropped in favor of tournament membership plus invite links | PRD-1, DOM-1 |
| 2 | Cloud provider | **Linode (Akamai)**: LKE, Object Storage, Block Storage, NodeBalancers, DNS Manager | INF-1, INF-2, DB-1, INF-5 |
| 3 | Database | **CloudNativePG** in-cluster | DB-1 |
| 4 | Identity | **Hosted OIDC provider** (vendor chosen during API-5 planning) | API-5 |
| 5 | Observability | **Grafana Cloud free tier** | OBS-1, OBS-2, CD-1 |
| 6 | Repository | **Fresh repo** for v2; the current repo goes into maintenance, then gets archived | HYG-1, DX-1 |
| 7 | Prod promotion | **Fully automatic** outside freeze windows | CD-1, CD-2, AGT-3, API-3 |

---

## Part 1: Current state assessment

### What works and should be kept

- **The scoring engine.** [scoring/service.go](../mayhamapi/scoring/service.go) has real domain knowledge in it: match play, best ball, scramble, high-low, combined scores, Stableford, and partial-hole matches. It has unit tests. Port the logic and the test cases. Rewriting it from scratch would be a mistake.
- **Go on the backend.** It's a good fit: small static binaries, cheap containers, low memory, and agents write it well.
- **Postgres.** The data is relational, so Postgres remains the right store.
- **The product itself.** The group used it live for a whole trip. The feature set (formats, live leaderboard, scorecards, team logos) is a good spec for v2.

### Problems found (with evidence)

**Repository hygiene**
- About 6,500 `node_modules` files are committed (`git ls-files | grep -c node_modules` returns 6528). The compiled binary `mayhamapi/mayhamapi` is committed too.
- Built frontend assets are committed under `mayhamapi/static/`. [scripts/deploy.sh](../mayhamapi/scripts/deploy.sh) commits and pushes them during each deploy.
- Several deployment documents overlap and contradict each other: `DEPLOYMENT_PLAN.md`, `DEPLOYMENT_CHECKLIST.md`, `QUICK_START_DEPLOYMENT.md`, `mayhamapi/DEPLOYMENT_QUICKSTART.md`, `DEPLOYMENT_SUCCESS.md`, plus three `useful-commands`/`setup-guide` text files.
- opencode session logs are committed at the repo root (`2026-05-02T*.log`).
- [system-service/docker-compose.yaml](../mayhamapi/system-service/docker-compose.yaml) and its Dockerfiles are stale. They reference a `./backend` directory that doesn't exist, Go 1.21, and a CRA-style frontend on port 3000. [nginx-proxy-config/upstream.conf](../mayhamapi/nginx-proxy-config/upstream.conf) describes HA backends that don't exist.

**Security** (fix these before anything else)
- [db/connection.go](../mayhamapi/db/connection.go) runs `log.Print(dsn)`, which writes the database password to the journal on every startup.
- **No authorization on mutations.** Any logged-in user can delete any tournament, team, round, or match, and can submit scores for any match. For example, `DeleteTournament` in [tournament_handler.go](../mayhamapi/handlers/tournament_handler.go) calls the repository directly with no ownership check. `GET /users` returns every user to any logged-in user.
- If `JWT_SECRET` is unset, it falls back to `"your-secret-key"`. JWTs last 7 days, live in `localStorage`, and can't be revoked.
- The CORS middleware reflects any `Origin` back with `Allow-Credentials: true`. The WebSocket endpoint is unauthenticated, and `CheckOrigin` always returns true.
- A debug endpoint (`/debug/team-logos`) is exposed in production. The server panics at startup if `GOLF_COURSE_API_KEY` is missing.

**Architecture**
- The WebSocket hub is created and served but **never sent any messages**. No handler publishes to it. The leaderboard polls every 30 seconds instead. An in-memory hub also wouldn't work across multiple replicas.
- About 85 REST endpoints, many of them chatty: the client walks tournament → rounds → pairings → matches → players → scores one request at a time. The TypeScript types are kept in sync with the Go structs by hand.
- `repository.go` is 2,556 lines with 89 methods of hand-written SQL.
- Startup runs a home-grown migration runner. A base schema plus numbered migrations leaves two files numbered `008_*`.

**Schema**
- Pairings, pairing_players, matches, and match_players overlap. `matches.round_id` duplicates `pairing.round_id`.
- Derived state is stored and has to be kept consistent by hand: `hole_results`, `matches.team*_points`, `player_stats`, `hole_scores.stableford_points`, and `hole_scores.par`. Bugs like "fix half points in team score totals" and "fix match scores in scorecards" come from that.
- Match formats live in a database table, but their behavior is keyed on a `scoring_type` string in Go, so adding a format needs both a migration and a code change.
- Groups add a lot of surface area for a single annual trip: public/private groups, group passwords, invitations, join requests, and owner/admin/member roles.
- Courses are split across three normalized tables, even though they're read-only snapshots from golfcourseapi.com.

**Frontend**
- Very large components: `ScoreInterface.tsx` (2,313 lines), `TournamentSetup.tsx` (2,280), and `Leaderboard.tsx` (1,242). There's no data-fetching or cache layer.
- Frontend tests exist (`__tests__/Leaderboard.*.test.tsx`) but **can't run**. They use `jest`, which isn't installed, and `package.json` has no `test` script.
- Vite 4 and React 18. Nothing is offline-capable, though spotty course coverage is a real problem (see TODOs).

**Delivery**
- Deploys run `deploy.sh` by hand on the server with `sudo`. The script runs tests against the local Postgres, builds on the production host, commits build output, and **stops the service before copying the new binary**, which means downtime on every deploy.
- There is no CI and no automated end-to-end tests. Integration tests need a local Postgres with `postgres/password`.
- Dev and prod share one VM, separated by `.env.*` files. The server also holds `.bkp` copies of those env files.

**Agent tooling**
- [.github/copilot-instructions.md](../.github/copilot-instructions.md) is partly out of date (for example, it says tests use testcontainers, but they don't). There's no `CLAUDE.md` or `AGENTS.md`.
- Agents can't verify their changes end-to-end without someone running servers by hand and pasting tokens from `scripts/get_dev_token.py` into the browser.

---

## Part 2: Target architecture

```
                   ┌────────────────────────────────────────────┐
  iOS / Android ──►│ Linode NodeBalancer                        │
  (Expo app)       │  → Gateway API (Envoy Gateway) + cert-manager│
  Web (Expo web) ─►│                    Linode LKE cluster      │
                   └──────────────┬─────────────────────────────┘
                                  │ HTTPS: REST (OpenAPI 3.1) + SSE
                    ┌─────────────▼──────────────┐
                    │ api (Go, stateless, 2+ pods)│──► Linode Object Storage (logos, archive)
                    │ scoring engine = pure pkg  │──► Hosted OIDC provider
                    └─────────────┬──────────────┘──► Push (Expo/APNs/FCM)
                                  │ pgx / sqlc, LISTEN/NOTIFY
                    ┌─────────────▼──────────────┐
                    │ Postgres: CloudNativePG    │──► WAL archive + PITR in Linode Object Storage
                    │ on Linode Block Storage    │
                    └────────────────────────────┘

  Git (new monorepo) ──► GitHub Actions ──► GHCR (signed images) ──► Argo CD (GitOps) ──► LKE
                                       └─► EAS Build/Submit ──► TestFlight / Play internal
  OpenTofu ──► Linode: LKE, firewall, DNS, Object Storage buckets/keys; IdP config where supported
  Observability: OpenTelemetry → Grafana Alloy (in-cluster) → Grafana Cloud (free tier)
```

**Guiding principles**

1. **Store scores, compute everything else.** The only facts are who played which hole in how many strokes, plus the tournament configuration. Match status, points, standings, and stats are pure functions of those facts. At this scale (about 24 players, about 500 scores per round) computing them on read is cheap.
2. **One contract, generated clients.** An OpenAPI spec is the single source of truth. The Go server stubs and the TypeScript client come from it, and so could Swift or Kotlin clients if you ever need them.
3. **One UI codebase for web, iOS, and Android.**
4. **Git is the only way to change production.** That rule applies to infrastructure (OpenTofu), cluster state (Argo CD), and app versions (image tags).
5. **Every change is verifiable without a human.** An agent should be able to run `make check`, open a PR, get a preview URL, run E2E tests against it, and read logs and metrics.
6. **Tournament week is sacred.** The system has a "live event" mode that freezes risky changes.

---

## Part 3: Work items

### Workstream 0: Immediate hygiene and security

Do these first. They're small and worth doing even if nothing else in this plan happens.

#### SEC-1. Stop leaking secrets and rotate them
- **Goal:** No credentials in logs, in the repo, or in stray files on the server.
- **Scope:** Remove `log.Print(dsn)`. Rotate the DB password, `JWT_SECRET`, the SMTP app password, and `GOLF_COURSE_API_KEY`. Delete the `.env.*.bkp` files from the server. Add gitleaks (pre-commit hook and CI) and turn on GitHub secret scanning and push protection.
- **Done when:** gitleaks passes on the full history, or any findings are confirmed already rotated, and the journal has no credentials in it.

#### SEC-2. Add authorization to the current API (stopgap)
- **Goal:** Close the "any user can delete anything" hole before the v2 rewrite lands. If v2 isn't ready by the next trip, v1 is what runs.
- **Scope:** Add middleware that checks whether the caller is a tournament admin or is playing in the pairing being scored. Apply it to every mutating route. Restrict `GET /users`. Remove `/debug/*`. Lock CORS and WebSocket `CheckOrigin` to known origins. Make startup fail if `JWT_SECRET` is unset.
- **Done when:** Table-driven tests prove that a non-member gets 403 on every mutating route.
- **Note:** Keep it minimal. The real model comes in API-2.

#### HYG-1. Fresh v2 repo; put the v1 repo into maintenance mode
- **Decision:** v2 starts in a **new GitHub repo**. The current repo is not rewritten. It stays as the v1 fallback until v2 has run a trip, and then it is archived.
- **New repo:**
  - Create it (private to start) with the DX-1 layout, branch protection on `main`, secret scanning and push protection, and Renovate.
  - Commit `.gitignore` before any code, covering `node_modules`, build output, binaries, `.env*`, and logs.
  - **Port, don't move:** copy over only the scoring logic and its tests (DOM-2), the course JSON fixture, and the useful parts of `docs/API_SCORING.md` and `docs/USER_GUIDE_SCORING.md`. Note the source commit SHA in the first commit message. Nothing else comes across: no deploy scripts, nginx/systemd configs, or old docs.
  - The roadmap itself moves to `docs/roadmap.md` in the new repo.
- **v1 repo (maintenance mode):**
  - Allow only SEC-1 and SEC-2 fixes, and anything needed to run one more trip if the go/no-go check (see "Suggested sequencing") says so.
  - Do the minimum cleanup so it's still workable: untrack `node_modules`, the binary, and the log files.
  - Add a README banner pointing to the new repo.
  - After v2's first successful trip: make it private if it isn't already, run GitHub "Archive", and delete the v1 server (INF-6).
- **Done when:** The new repo exists with protections on, and the v1 README points to it.

#### HYG-2. Archive v1 data
- **Scope:** Take a final `pg_dump` of production (custom format plus a plain SQL copy). Upload both, along with the team logos, to an `archive` bucket in Linode Object Storage with versioning turned on. If INF-1 isn't done yet, create the bucket by hand and import it into OpenTofu later. Write down how to restore it locally into a throwaway container in case you ever want stats from 2026.
- **Done when:** You've restored the archive locally once and spot-checked it.

---

### Workstream 1: Product and domain redesign

#### PRD-1. Define v2 scope and a tournament-week runbook
- **Goal:** Decide what the product is before rebuilding it.
- **Decision:** Build it multi-tournament (one admin can run many events across years) but not self-serve multi-tenant. "Groups" are dropped as a separate concept: a tournament has members, and people join with an invite link. That removes group passwords, join requests, and the group roles. **Out of scope:** public sign-up for new organizers, billing, per-tenant isolation. A useful extra: "clone last year's tournament" (teams, members, round templates) so the annual setup takes minutes.
- **Scope:** List v1 features and mark each keep, change, or drop. Cover the TODO items: offline scoring, individual stats, live matches, a hole-by-hole scoring page, auto-selecting the current tournament, and per-match status for six-hole and singles matches. Write user journeys for three personas: admin setting up the trip, player scoring on the course, and a spectator or teammate following along.
- **Deliverable:** `docs/product/v2-scope.md`, which the UI design (UI-1) and domain model (DOM-1) items build on.

#### DOM-1. New domain model and schema
- **Goal:** A minimal schema where only facts are stored.
- **Proposed shape** (refine during planning):
  ```
  users(id, email, display_name, idp_subject, created_at)
  tournaments(id, name, starts_on, ends_on, timezone, scoring_basis[gross|net|stableford], status, settings jsonb)
  tournament_members(tournament_id, user_id, role[admin|player|viewer], team_id NULL, handicap_index)
  teams(id, tournament_id, name, color, logo_object_key)
  courses(id, source, external_id, name, data jsonb)   -- tees, par, stroke index, yardage: immutable snapshot
  rounds(id, tournament_id, seq, course_id, tee_name, date, holes_to_play)
  round_groups(id, round_id, seq, tee_time)            -- formerly "pairings"
  round_group_players(round_group_id, user_id)
  matches(id, round_id, round_group_id, format, config jsonb, start_hole, end_hole, points)
  match_sides(match_id, side[A|B], team_id, user_id)   -- replaces team1/team2 columns and match_players
  scores(round_id, user_id, hole, strokes, updated_by, client_ts, server_ts, PRIMARY KEY(round_id,user_id,hole))
  score_audit(...)                                     -- append-only history, written by trigger
  ```
- **Notes:**
  - Formats become a Go enum plus a typed `config` (for example, high-low point split or allowance %), not a table.
  - Remove `hole_results`, `player_stats`, `stableford_points`, cached `par`, and the stored points columns. All of them are computed.
  - Team-input formats (scramble, alt shot) store one score row per side. Use a nullable `side` key or a synthetic user; settle this during planning.
- **Done when:** The ERD, the migration files, and an ADR explaining the decisions are merged.

#### DOM-2. Extract the scoring engine into a pure, heavily tested package
- **Goal:** `scoring.Evaluate(tournamentConfig, matches, scores) → results` with no database access.
- **Scope:** Port the existing format logic. Turn the current tests and the real 2026 rounds (from the HYG-2 archive) into golden fixtures (YAML input, expected output). Add property tests, for example "swapping sides mirrors the result" and "a match is decided when its lead exceeds the holes remaining". Cover net strokes from handicap index, slope, and stroke index, and cover partial-hole matches.
- **Done when:** 90%+ coverage on the package, the 2026 tournament replays to its known final standings, and adding a format is one file plus fixtures.
- **Why it matters for agents:** This is the riskiest logic. Golden fixtures let an agent change it with confidence.

---

### Workstream 2: Backend and API

#### API-1. Contract-first API with OpenAPI 3.1
- **Goal:** About 20 well-shaped endpoints instead of 85 chatty ones, plus generated clients.
- **Key decision:** **Recommendation:** Write the spec by hand in `api/openapi.yaml`. Generate Go server interfaces with `oapi-codegen` in strict-server mode and the TypeScript client with `openapi-typescript` and `openapi-fetch`. Lint the spec with Spectral, and run `oasdiff` in CI to block breaking changes, since the mobile apps can't be force-updated. Connect-RPC was considered. REST/JSON wins on curl-ability and on agent and debugging ergonomics.
- **Endpoint sketch:**
  - `GET /tournaments/{id}` returns the full tournament snapshot (teams, rounds, groups, matches) in one call.
  - `GET /tournaments/{id}/leaderboard` returns computed standings, live match states, and stats.
  - `PUT /rounds/{id}/scores` batch-upserts scores. It is idempotent with an `Idempotency-Key`, and sends `client_ts` for offline sync.
  - `GET /tournaments/{id}/stream` is an SSE stream of change events.
  - Admin CRUD for tournament configuration, an invite-link flow, and course search and import.
- **Done when:** The spec is merged and CI fails if the generated code is out of date.

#### API-2. Rebuild the Go service
- **Scope:**
  - Stdlib `net/http` routing (Go 1.22+) or chi; drop gin. Use `pgx` + `sqlc` instead of hand-written SQL, so queries live in `.sql` files with generated, type-safe Go.
  - `log/slog` JSON logs and OpenTelemetry traces and metrics.
  - Config comes only from environment variables (12-factor), with no `.env` loading in production.
  - Graceful shutdown, and `/livez` and `/readyz` probes.
  - Authorization is a single policy layer, using tournament role plus "is this player in the group" for scoring.
- **Layout:** `cmd/api`, `internal/{http,store,scoring,auth,events,courses}`.
- **Done when:** All API-1 endpoints are implemented, with integration tests (TST-1) at least as strong as v1's.

#### API-3. Migrations with Atlas (or goose)
- **Scope:** Use versioned migrations in `db/migrations`. Run `atlas migrate lint` in CI to catch destructive or locking changes. Run migrations as a Kubernetes Job (Argo CD PreSync hook), not at app startup, so multiple replicas don't race. Give the app's database role DML rights only, and give migrations a separate role.
- **Expand/contract rule** (needed because prod promotion is fully automatic):
  - Every migration has to work with both the currently deployed version and the new one.
  - Destructive steps (dropping or renaming a column, adding `NOT NULL` without a default) ship in a *later* release than the code that stops using them.
  - Enforce this in CI with Atlas lint plus a test that runs the previous release's integration suite against the new schema.
  - CloudNativePG takes an on-demand backup before any migration Job runs.
- **Done when:** A destructive migration fails CI unless it's split into expand and contract steps, deploys apply migrations before new pods start, and the old-code-against-new-schema test passes.

#### API-4. Real-time updates that work across replicas
- **Scope:** After a score write commits, run `NOTIFY tournament_<id>`. Each API pod `LISTEN`s and fans changes out to its SSE clients. Clients refetch the leaderboard or apply the change, and reconnect with `Last-Event-ID`. Delete the dead WebSocket hub.
- **Why SSE over WebSocket:** Updates only flow from server to client (writes are normal HTTP calls), SSE works through any proxy, and it's easy to test.
- **Done when:** A score entered on one phone shows up on another within 2 seconds, with two API replicas behind the gateway.

#### API-5. Authentication via an identity provider
- **Goal:** Delete the home-grown password, email verification, and reset-token code (about 400 lines plus two tables plus SMTP).
- **Decision:** Use a **hosted OIDC provider**. Choosing the vendor is the first step of this item.
  - **Candidates:** Clerk, Auth0, Zitadel Cloud, Supabase Auth.
  - **Must-haves:**
    - a free tier that covers about 50 active users per month
    - a solid Expo/React Native SDK, or standard OIDC with PKCE via `expo-auth-session`
    - passkeys and email magic links
    - Sign in with Apple and Google. Apple's App Store rules require Sign in with Apple if the app offers other social logins.
    - standard JWKS-signed access tokens
    - a custom domain, or at least branded login screens
  - **Nice to have:** an OpenTofu/Terraform provider, so the IdP's apps, redirect URIs, and connections can be managed as code with the rest of the infrastructure (Auth0 and Zitadel both have one).
  - **Avoid lock-in:** the API depends only on standard OIDC claims, never on vendor SDKs on the server side.
- **Scope:** The API validates JWTs against the provider's JWKS. Tokens are short-lived with refresh. The mobile app uses secure storage (Keychain/Keystore), not `localStorage`. An invite link joins a tournament after login.
- **Done when:** No password hashes are stored, and a new player can go from invite link to scoring in under a minute.

#### API-6. Object storage for media
- **Scope:** Upload team logos to a `media` bucket in Linode Object Storage (S3-compatible, so the AWS SDK for Go works unchanged) using presigned PUTs from the client. Serve them as public-read objects. Add a CDN later only if it's needed; Akamai's CDN is available but probably unnecessary at this scale. OpenTofu provisions the bucket, CORS rules, and a scoped access key (INF-1). This removes the upload-directory and chown code in `main.go` and is a prerequisite for stateless pods.

#### API-7. Course data import
- **Scope:** An admin searches golfcourseapi.com through the API. The chosen course is saved as an immutable JSONB snapshot. Allow manual entry or editing of par and stroke index, because the external data is sometimes wrong. A missing API key turns off search; it doesn't crash the server.

---

### Workstream 3: UI, UX, and mobile

#### UI-1. Design the new experience before building it
- **Goal:** A deliberate visual identity and a scoring-first UX.
- **Scope:**
  - **Design system:** colors (team colors plus neutrals), typography, spacing, dark mode for sunny-day contrast (test it outdoors), and components.
  - **Key screens:** "My match now" home, hole scoring (large tap targets, one hole per screen with swipe, quick +/- buttons with a par default, running match status like "Team Red 2 UP thru 7"), the Ryder Cup-style team scoreboard, a match detail and scorecard, player stats, and an admin setup wizard. The wizard should auto-generate groups and matches from the round template and offer default tee-time spacing; both are TODOs.
- **Approach:** Clickable prototypes (Figma, or quick HTML prototypes generated with Claude) reviewed with a couple of trip regulars.
- **Done when:** Prototypes for those screens are approved and the design tokens are exported as code.

#### UI-2. Universal app with Expo (React Native) for iOS, Android, and web
- **Key decision:** The options are: (a) keep the React web app and wrap it with Capacitor; (b) Expo/React Native targeting all three platforms; (c) separate Swift and Kotlin apps. **Recommendation: (b).** You keep TypeScript and React skills, there's one codebase, Expo Router covers web too (so the web build replaces the current SPA), EAS handles builds, signing, and store submission in CI, and EAS Update ships JavaScript-only fixes over the air. That last point is valuable during tournament week.
- **Scope:** Expo Router and TypeScript strict mode. TanStack Query on the generated API client. A styling system (NativeWind or Tamagui; pick one during planning) driven by the UI-1 tokens. Accessibility labels everywhere, which also helps E2E selectors and agents.
- **Done when:** The same codebase runs on web, the iOS simulator, and the Android emulator, with login and read-only leaderboard working.

#### UI-3. Offline-first score entry
- **Scope:** Scores are written first to local SQLite (`expo-sqlite`) or a persisted mutation queue, so the UI updates immediately. A sync worker pushes batches with idempotency keys when the phone is online. Conflict rule: last write by `client_ts` wins, every write is kept in `score_audit`, and the UI flags conflicts for the group's scorer. Show a clear "3 scores pending sync" indicator.
- **Done when:** An E2E test in airplane mode (TST-3) enters 9 holes, reconnects, and the server matches what was entered.

#### UI-4. Push notifications
- **Scope:** Use Expo push (which wraps APNs and FCM) for match-finished, round-started, and lead-change events. Let users opt in per tournament. Store push tokens in a `devices` table.

#### UI-5. App store presence
- **Scope:** Apple Developer ($99/yr) and Google Play ($25 once) accounts, bundle IDs, a privacy policy page, store listings, and screenshots. Distribute through TestFlight and Play internal testing first; a public listing is optional for a private group. Write down the review gotchas: Sign in with Apple, account deletion inside the app (Apple requires it), and a demo account for reviewers.

---

### Workstream 4: Infrastructure, IaC, and Kubernetes

#### INF-1. Linode foundation with OpenTofu
- **Decision:** Linode (Akamai Cloud) with **LKE** (managed Kubernetes). The standard control plane is free; the HA control plane add-on isn't needed at this scale.
- **Scope** (OpenTofu in `infra/tofu/`, using the `linode/linode` provider):
  - **State:** OpenTofu's S3 backend pointed at a Linode Object Storage bucket (custom endpoint, path-style addressing, AWS-specific validation turned off), with bucket versioning and OpenTofu's native S3 lockfile. Create the state bucket and its key once by hand, then import them.
  - **Cluster:** an LKE cluster in one region close to the users, with a node pool (autoscaler on, min and max set per INF-5) and a Linode Cloud Firewall on the nodes. Pin the Kubernetes version, and plan LKE version upgrades as routine PRs.
  - **Storage:** Object Storage buckets (`tofu-state`, `pg-backups`, `media`, `archive`), each with its own limited-scope access key, plus lifecycle rules. Block Storage comes from LKE's built-in CSI driver (use the `linode-block-storage-retain` StorageClass for Postgres).
  - **DNS:** move `mayhamscoreboard.com` into Linode DNS Manager, managed in OpenTofu, so external-dns and cert-manager can drive it.
  - **Load balancing:** one `LoadBalancer` Service (Envoy Gateway) gets one **NodeBalancer** from the Linode cloud controller. Keep it to one, since each costs money.
  - **Registry:** GHCR. Linode has no container registry, and none is needed.
- **CI authentication:** Linode doesn't support GitHub OIDC federation, so CI uses a **scoped, expiring Linode personal access token** (only the scopes it needs: LKE, Object Storage, DNS, firewalls). Store it as a GitHub *Environment* secret that only `main` can use. A scheduled workflow warns 14 days before the token expires. `tofu plan` runs on PRs and posts the plan as a comment; `tofu apply` runs on merge. `infra/` changes always need your review (AGT-3).
- **Done when:** `tofu apply` against an empty Linode account produces the cluster, firewall, buckets, and DNS zone, and nothing was clicked in Cloud Manager except the bootstrap bucket and token.

#### INF-2. GitOps with Argo CD
- **Scope:** Argo CD bootstrapped by OpenTofu (or a one-time `helm install`), using an app-of-apps layout in `deploy/`.
  - **Platform apps:**
    - **Envoy Gateway** (Gateway API; ingress-nginx was retired in early 2026), exposed through a single NodeBalancer.
    - **cert-manager** with Let's Encrypt. HTTP-01 is enough for the fixed hostnames. The wildcard `*.preview.mayhamscoreboard.com` certificate needs DNS-01 through a Linode DNS webhook for cert-manager.
    - **external-dns** using its Linode provider.
    - **Secrets:** Linode has no managed secret store, so use **SOPS + age** with encrypted secrets committed in `deploy/`, decrypted by Argo CD (KSOPS or helm-secrets). Keep the age private key in your password manager and in the cluster only. Agents can add or rename secret references but can never read the values. (If this gets painful, External Secrets Operator backed by a hosted store such as Infisical, Doppler, or 1Password is the alternative.)
    - **CloudNativePG operator** (DB-1).
    - **Grafana's `k8s-monitoring` Helm chart** (Alloy), which ships data to Grafana Cloud (OBS-1). No in-cluster Prometheus, Loki, or Grafana.
    - **Argo Rollouts** (CD-1).
  - **App:** a Helm chart or Kustomize base for `api` and `web` (static Expo web export served by a tiny nginx/Caddy image or from a bucket plus CDN). Overlays for `staging` and `prod`.
- **Done when:** Deleting and recreating the cluster plus a sync restores everything except data, which DB-1 covers.

#### INF-3. Environments and per-PR previews
- **Scope:**
  - `prod` and `staging` namespaces, or separate clusters if budget allows.
  - **Preview environments:** an Argo CD ApplicationSet with the pull-request generator gives each PR its own namespace, a seeded throwaway Postgres, and a URL like `pr-123.preview.mayhamscoreboard.com`. They're torn down when the PR closes. Previews use a single-instance CNPG `Cluster` with no backups and a small volume. Linode Block Storage volumes start at 10 GB, which is about $1/month each, so cap concurrent previews (INF-5) and make sure deleted namespaces release their volumes (a `Delete`-reclaim StorageClass for previews).
  - All environments share one NodeBalancer through Gateway API hostname routing, so previews don't add load balancer cost.
- **Why:** This is what lets agents (and you) verify changes end-to-end without touching shared environments.

#### DB-1. Postgres on Kubernetes with tested backups
- **Decision:** **CloudNativePG** in-cluster.
- **Scope:**
  - **Prod cluster:** a CNPG `Cluster` on the `linode-block-storage-retain` StorageClass.
    - **In season:** 2 instances (primary plus replica) with pod anti-affinity across nodes.
    - **Off-season:** 1 instance (INF-5).
    - PgBouncer through CNPG's `Pooler` is optional; the scale doesn't need it yet.
  - **Backups:**
    - Continuous WAL archiving plus base backups to the `pg-backups` Linode Object Storage bucket, using CNPG's Barman Cloud plugin. The newer CNPG releases are moving away from the built-in `barmanObjectStore` field, so check the current CNPG docs when planning.
    - A daily `ScheduledBackup`, 30-day retention, and point-in-time recovery (PITR).
    - Volume snapshots are a possible extra, if the Linode CSI driver supports them by then.
  - **Roles:** separate database roles for the app (DML only) and migrations (DDL), managed declaratively with CNPG's `managed.roles`. Credentials go in SOPS-encrypted secrets.
  - **Restore drill:** a scheduled job restores the latest backup into a scratch `Cluster` every week, runs sanity queries (row counts, latest score timestamp), reports the result to Grafana Cloud, and alerts on failure. Write a runbook for the restore, and perform it once by hand.
  - **Upgrades:** practice a minor CNPG and Postgres upgrade in staging before the season starts.
  - **Disaster recovery:** the bucket lives outside the cluster, so the recovery path is: run OpenTofu to rebuild the cluster, Argo CD syncs, CNPG bootstraps from the object store. Document it and test it once.
- **Done when:** A restore drill hits RPO ≤ 5 minutes and RTO ≤ 30 minutes, and a full "delete the cluster and rebuild it" drill succeeds in staging.

#### INF-4. Containers and supply chain
- **Scope:** Build distroless or static images (`ko` for Go is an easy choice). LKE nodes are amd64, so build amd64 for production and add arm64 only if you want to run the images locally on Apple Silicon. Images run non-root, with a read-only root filesystem. Push to GHCR. Generate SBOMs (syft), scan for vulnerabilities (Trivy, failing on critical), and sign images with cosign keyless; optionally verify signatures in-cluster with Kyverno. Pod security: `restricted` profile, resource requests and limits, a PodDisruptionBudget, and topology spread across nodes.

#### INF-5. Cost and seasonality controls
- **Scope:** The app is busy one week a year. Define two profiles as OpenTofu variables plus Kustomize overlays, and switch between them with a PR:
  - **Off-season:** 2 × Linode 4 GB shared nodes, API at 1 replica, CNPG at 1 instance, previews capped at about 3.
  - **Trip season** (two weeks before the trip through one week after): 3 nodes, API at 2 or more replicas with an HPA, CNPG at 2 instances.
  - **Rough monthly cost** (check current Linode pricing): about $50–60 off-season, about $85–100 in season. That covers nodes, one NodeBalancer, the Object Storage base fee, and a few Block Storage volumes. The LKE control plane is free.
  - **Controls:** set a Linode billing alert, tag every Linode resource from OpenTofu (`app=mayham`, `env=…`), and track the monthly invoice in a Grafana Cloud dashboard (or just by hand).

#### INF-6. Cut over and decommission the v1 server
- **Scope:** Once v2 has passed TST-4 in staging:
  - Lower the DNS TTL, then point `mayhamscoreboard.com` at the NodeBalancer.
  - Keep the v1 VM stopped but not deleted until after the trip.
  - Then take a final snapshot into the `archive` bucket, delete the VM, and archive the v1 repo (HYG-1).
- **Done when:** Nothing runs outside LKE, Linode Object Storage, and the hosted SaaS services.

---

### Workstream 5: Testing and CI/CD

#### TST-1. Backend test pyramid
- **Scope:**
  - Unit tests and golden fixtures for scoring (DOM-2).
  - Store and integration tests with `testcontainers-go`, so a real Postgres starts per test package with no local setup.
  - HTTP tests against the generated handlers, including the authorization matrix (every route × every role).
  - Contract tests that check responses validate against the OpenAPI spec (kin-openapi validator middleware enabled in tests).
- **Done when:** `go test ./...` passes on a clean machine with only Docker installed.

#### TST-2. End-to-end tests with Playwright (web)
- **Scope:** Deterministic seed data (`cmd/seed` with named scenarios such as "mid-round, 3 live matches" or "completed tournament").
- **Critical journeys:**
  - The admin creates a tournament from a template.
  - A player joins through an invite.
  - Two players score the same group at the same time.
  - The leaderboard updates live over SSE.
  - A match reaches a dormie or decided state.
  - Scorecards are correct.
- **CI wiring:** Runs on every PR against the preview environment (INF-3), or against `docker compose` in CI before previews exist. Save traces and videos as artifacts.
- **Done when:** All journeys pass in CI in under 10 minutes and the flake rate is below 2%.

#### TST-3. Mobile E2E and offline tests
- **Scope:** Maestro flows on the Android emulator in CI (iOS optional, since macOS runners cost more). Include the airplane-mode scoring scenario from UI-3.

#### TST-4. Load and resilience checks before tournament week
- **Scope:** A k6 script simulating realistic trip load (about 30 concurrent scorers, about 100 viewers on SSE) plus a 10× headroom run. Chaos checks: kill an API pod mid-round, fail over Postgres, and confirm clients recover and nothing is lost.

#### CI-1. GitHub Actions pipeline
- **On every PR:**
  - lint: golangci-lint, eslint, tsc, Spectral, `atlas migrate lint`, `tofu fmt/validate`, kubeconform, gitleaks
  - unit and integration tests
  - generated-code drift check
  - `oasdiff` breaking-change check
  - image build and scan
  - preview deploy, then Playwright
- **Repo settings:** Branch protection on `main` with required checks. Renovate for dependency updates, with automerge for patch and minor versions when checks pass.
- **Done when:** Nothing merges to `main` without green checks, and there's no manual build step anywhere.

#### CD-1. Automated releases and progressive delivery
- **Scope:**
  - Use conventional commits and `release-please` for versions and changelogs.
- **Decision:** **Fully automatic prod promotion** outside freeze windows (CD-2). Because no human looks at a release before prod, the automated gates are the release process.
- **Pipeline:**
  1. A merge to `main` builds and signs an image tagged with the commit SHA, then a bot commit bumps the tag in the `deploy/staging` overlay. Bot commits are easier to audit and revert than Image Updater write-back.
  2. Argo CD syncs staging, running the migration Job first (API-3).
  3. The Playwright smoke suite and contract checks run against staging. A post-sync workflow does this and reports a commit status.
  4. When staging is green, the bot bumps `deploy/prod` automatically. It checks `freeze.yaml` first and stops if a freeze is active.
  5. Prod rolls out as an Argo Rollouts canary (for example 25% → 50% → 100% with pauses). An `AnalysisTemplate` queries **Grafana Cloud's Prometheus endpoint** with a read-only token, checking 5xx rate, p95 latency, and score-write success. A failed analysis aborts and rolls back automatically, and opens a GitHub issue with the analysis results.
  6. Low traffic makes the analysis less meaningful, so also run synthetic score writes against a canary tournament during the rollout (OBS-2), so there's a signal even at 3 a.m. in January.
- **Rollback:** automatic on a failed analysis. Otherwise it's `git revert` of the bump commit. Migrations are never rolled back, which is why the expand/contract rule in API-3 exists.
- **Versioning:** conventional commits and `release-please` produce the changelog and app versions. Server deploys don't wait for release tags; each green merge ships.
- **Mobile:** On a release tag, EAS Build and Submit to TestFlight and Play internal. Merges to `main` publish JavaScript-only changes automatically to the EAS Update `staging` channel, and promote them to `production` with the same green-staging gate. The `oasdiff` check (CI-1) keeps older installed app versions working against the latest API.
- **Done when:** A merged PR reaches prod with no human action, a deliberately broken build rolls itself back and opens an issue, and a merge during a freeze stops at staging.

#### CD-2. Tournament-week change freeze ("live mode")
- **Scope:** One flag in the repo (for example `deploy/freeze.yaml` with date windows) that CI and CD read. With automatic promotion the rest of the year, this is the main brake. During a freeze, prod promotion needs an explicit `/override` from you, Renovate and agent automerge are paused, and only EAS Update hotfixes and pre-approved fixes ship. Turn on extra alerting during the window.
- **Why:** This guardrail is what makes unsupervised agent deploys safe the other 51 weeks.

---

### Workstream 6: Observability and SRE

#### OBS-1. Metrics, logs, and traces on Grafana Cloud
- **Decision:** **Grafana Cloud free tier**, fed by Grafana's `k8s-monitoring` Helm chart (Alloy) in the cluster. Nothing for observability runs in the cluster except the collectors.
- **Scope:**
  - **What gets sent:**
    - the Go service's OpenTelemetry traces and metrics (OTLP to Alloy)
    - pod logs to Loki, as JSON from `slog`
    - kube-state-metrics, node metrics, and Argo CD, Envoy Gateway, and CNPG metrics
  - **Free-tier budget:** the free tier has fixed limits on active metric series, log and trace volume, and retention (14 days at the time of writing; check current limits). Set Alloy to keep only the metrics that are needed: drop high-cardinality labels, keep a metrics allowlist, and sample traces outside the trip window. Add a dashboard panel showing usage against the limits.
  - **Monitoring as code:** dashboards, alert rules, SLOs, and contact points live in the repo, managed with the `grafana/grafana` OpenTofu provider (`infra/tofu/grafana/`). The Grafana Cloud stack and its access tokens are created the same way.
  - **Tokens:** separate access policies for writing (Alloy, SOPS-encrypted in-cluster), reading (Argo Rollouts analysis), and read-only agent access (AGT-2).
  - **Signals:** RED metrics per route. Business metrics: scores submitted, sync lag, SSE clients, and pending offline queues reported by clients.
  - **Client errors:** crash and error reporting for the app and web through Sentry's free tier. Grafana Faro is the alternative if you want everything in Grafana Cloud.
- **Done when:** You can follow one score submission from the app through the API trace to the Postgres query in Grafana Cloud, and usage sits comfortably under the free limits.

#### OBS-2. SLOs, alerting, and runbooks
- **SLOs** (stricter during the trip window):
  - score submission success ≥ 99.5%
  - leaderboard freshness < 5 seconds
  - availability ≥ 99.9% during the trip
- **Scope:** Burn-rate alerts from Grafana Cloud's SLO feature, defined as code, sent to your phone through Grafana Cloud IRM/OnCall (or ntfy or Pushover). Grafana Cloud Synthetic Monitoring probes log in, read the leaderboard, and write to a canary tournament. Run them every minute during the trip window and less often off-season, to stay within the free tier. CD-1's canary analysis uses the same probes. Write a `docs/runbooks/` page for each alert.

#### OBS-3. Status page and incident notes
- **Scope:** A simple public status page driven by the synthetic probes, so players can tell when it's the app and not their cell signal. Keep a lightweight post-incident template for anything that goes wrong during the trip.

---

### Workstream 7: Developer and agent experience

#### DX-1. Monorepo layout and one-command local environment
- **Proposed layout** (for the new repo from HYG-1):
  ```
  api/            openapi.yaml (+ generated clients output)
  server/         Go service (cmd/, internal/, db/migrations, db/queries)
  app/            Expo universal app
  e2e/            Playwright + Maestro
  infra/tofu/     cloud IaC
  deploy/         Argo CD apps, Helm/Kustomize, freeze.yaml
  docs/           adr/, runbooks/, product/, operations.md
  ```
- **Scope:** `mise` (or a devcontainer) pins Go, Node, OpenTofu, and other tool versions. Tilt (or `docker compose watch`) runs Postgres, the API with hot reload, the web app, and seed data. Add a `Makefile` or `justfile` with a small, memorable set of targets: `dev`, `check`, `test`, `e2e`, `gen`, `seed`, `db-reset`. Local dev skips the IdP with a dev-only auth mode that issues tokens for seeded users, so no more pasting tokens into the browser.
- **Done when:** On a new machine, a clone plus `mise install && make dev` gives you a working, seeded app in under 5 minutes.

#### AGT-1. Agent instructions and repo conventions
- **Scope:** A root `CLAUDE.md` (with `AGENTS.md` symlinked to it for other tools) replaces `copilot-instructions.md`. Keep it short and accurate:
  - architecture in 10 lines
  - the exact commands for build, test, generate, and verify
  - invariants: "never store derived scoring data", "the spec is the source of truth; run `make gen`", "every route needs an authz test"
  - where things live
  - definition of done

  Put per-directory `CLAUDE.md` files in `server/`, `app/`, and `infra/` for local conventions. Record significant decisions as ADRs in `docs/adr/`. Delete the opencode artifacts if you're no longer using that tool.
- **Done when:** An agent given only an issue can find, change, test, and open a PR without asking how to run anything.

#### AGT-2. Let agents verify their own work
- **Scope:**
  - `make check` runs every local gate fast (under 3 minutes, excluding E2E).
  - Claude Code hooks run formatters and linters after edits.
  - Every PR gets a preview URL (INF-3), and agents can drive it with Playwright, either through Playwright MCP or the E2E suite. This replaces the Chrome DevTools SSH-tunnel setup in `scripts/start_mcp_tunnel.sh`.
  - Agents get **read-only** observability access, a Grafana MCP server with a read-only Grafana Cloud token, so they can check logs and metrics for their preview or for prod when diagnosing.
  - Seed scenarios give agents realistic states to test against.

#### AGT-3. Guardrails for unsupervised changes and deploys
- **Policy:**
  - Agents never hold prod credentials: no Linode token, no age key, no Grafana write token. Their only path to prod is a PR, merged by policy. Because prod promotion is fully automatic (CD-1), **merging is the deploy decision**, so the merge policy below is the real control.
  - Path-based automerge rules (via CODEOWNERS and labels): low-risk paths such as `app/` UI, docs, and tests automerge when green. High-risk paths require your review: `db/migrations`, `scoring/`, `infra/`, the authz policy, and `deploy/` prod overlays.
  - Required checks include E2E on the preview and `oasdiff`.
  - The canary with automatic rollback (CD-1) and the freeze windows (CD-2) form the safety net.
- **Scope:** Add the Claude Code GitHub Action for issue-to-PR and PR review. Add issue templates that work as agent task specs (problem, acceptance criteria, how to verify). Optionally, add a scheduled agent that triages Renovate PRs and flaky tests every week.
- **Done when:** An agent can take a labeled issue all the way to production with no human action, and a bad change is caught by checks or rolled back automatically.

#### DX-2. Documentation that stays true
- **Scope:** `docs/operations.md` covers how deploys, rollbacks, restores, and secret rotation work. All of them should be one-liners or "merge a PR". Generate API reference docs from the OpenAPI spec (Redocly or Scalar) and publish them with the web app. Keep a "trip prep checklist": a month out, a week out, and the day before.

---

## Suggested sequencing

The months are relative to starting in January 2027, with the next trip around May 2027. If v2 can't be finished and tested by about 4 weeks before the trip, run v1 with SEC-2 applied for one more year, rather than taking a half-finished v2 to the course.

| Phase | When | Items | Outcome |
|---|---|---|---|
| 0. Stabilize | Weeks 1–2 | SEC-1, SEC-2 (v1 repo), HYG-2, HYG-1 (create new repo, v1 into maintenance), AGT-1 (first version, plus ADRs for the seven decisions) | v1 is safe; v1 data archived to Linode Object Storage; empty v2 repo with protections |
| 1. Foundations | Month 1 | PRD-1, DOM-1, API-1, DX-1, INF-1 (LKE, buckets, DNS via OpenTofu), API-5 vendor choice, CI-1 (lint and tests) | Skeleton repo builds in CI; LKE cluster exists |
| 2. Core backend | Months 1–2 | DOM-2, API-2, API-3, API-5, TST-1, INF-2 (Argo CD, SOPS, Envoy Gateway, CNPG operator, Alloy), INF-4, DB-1, OBS-1 (basic) | v2 API in staging on LKE with tested backups, sending data to Grafana Cloud |
| 3. New UI | Months 2–3 | UI-1, UI-2, API-4, API-6, API-7, TST-2 | Universal app on web plus simulators, live updates |
| 4. Delivery and agents | Months 3–4 | INF-3, CD-1, CD-2, AGT-2, AGT-3, OBS-2 | PR to preview to staging to prod fully automatic, with canary rollback and a working freeze |
| 5. Trip readiness | Months 4–5 | UI-3, UI-4, UI-5, TST-3, TST-4, OBS-3, INF-5 (trip profile), INF-6 (cutover) | Offline scoring, apps in TestFlight/Play, load-tested, freeze armed, DNS on LKE |

CD-2 moved earlier, into phase 4. Fully automatic promotion shouldn't go live without the freeze switch in place.

Three items have the most leverage, so do them early even if other parts slip:
- **DOM-2**: the scoring engine with golden fixtures.
- **INF-3**: preview environments.
- **CI-1**: required checks.

Together they're what make it safe to hand work to agents.

## Remaining decisions (made inside the items)

The seven top-level decisions are recorded at the top of this document. These smaller choices are left to the planning stage of each item:

1. Which OIDC vendor to use: Clerk, Auth0, Zitadel Cloud, or Supabase Auth (API-5)
2. Which Linode region (INF-1)
3. Atlas or goose for migrations (API-3)
4. NativeWind or Tamagui for styling (UI-2)
5. Sentry or Grafana Faro for client error reporting (OBS-1)
6. How team-input formats (scramble, alternate shot) are keyed in the `scores` table (DOM-1)
7. Whether to publish to the app stores publicly or keep it to TestFlight and Play internal testing (UI-5)
