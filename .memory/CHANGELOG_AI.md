# open_driver — AI Changelog

## 2026-12-14 — Implement Redis CacheDriver.ListKeys

- **Changed:** Replaced `panic("implement me")` in `cache/redis/init.go` `ListKeys` with nil-safe Redis `SCAN` cursor iteration and added `cache/redis/list_keys_test.go`.
- **Why:** Calling `GET /system/cache/list` against a Redis cache backend panicked instead of returning cache keys.
- **Affected:** `cache/redis/init.go`, `cache/redis/list_keys_test.go`. Uncommitted.

## 2026-10-30 — Memory bus slow-consumer counter

- **Changed:** `Publish` increments `SlowConsumerDrops` when a subscriber
  buffer is full. The send stays non-blocking.
- **Why:** A slow GraphQL client must not stall every publisher, and a silent
  drop needs a count.
- **Affected:** `realtime/memory/db.go`. Not tagged. Ask before
  `./command.sh save`.

## 2026-10-29 — users table columns v1.0.30

- **Changed:** `EnsureUsersTable` adds `tenant_id`, `username`, `secret`,
  `google_sub`, and `oauth_sub` on existing Postgres, MySQL, and SQLite
  `users` tables. Tagged **v1.0.30** and pushed.
- **Why:** Email signup selected `tenant_id` and failed with
  `no such column: tenant_id` on older project databases.
- **Affected:** `project/projectauthusers/sql.go`. Public engine `v1.9.6`
  builds with this tag. Ask before `./command.sh save`.

## 2026-10-18 — README use section

- **Changed:** README tells callers to `go get github.com/apito-io/open_driver` and says the engine and Studio use the module.
- **Why:** The public module had no install line.
- **Affected:** `README.md` only. Apache-2.0 unchanged. Uncommitted.

## 2026-10-14 — public module path v1.0.28

- **Changed:** Module path is `github.com/apito-io/open_driver`. Tagged **v1.0.28** on GitLab and GitHub.
- **Why:** The engine and open-core import that path, and Studio fetches the tag.
- **Affected:** `go.mod` and import sites. Engine v2.5.3 requires this tag. Ask before `./command.sh save`.

## 2026-10-13 — local ports

- **Changed:** Local `.env` uses `SERVE_PORT=5055` and `CORS_ORIGIN=http://localhost:4055`.
- **Why:** The self-hosted process should match the console on `4055` and the CLI's local engine URL.
- **Affected:** `pkg/open_driver/.env` only. No driver code changed. Ask before `./command.sh save`.

---

## 2026-10-11 — public D1 catalog and self-hosted binary

- **Changed:** `cloudflared1.RunMigration` no longer creates `pro_projects` or `pro_tenants`. `cmd/oss` injects the public driver, cache, KV, in-process realtime, and a no-op plugin host. Module path stays `github.com/apito-io/open_driver` under Apache 2.0.
- **Why:** The public driver must build without the private engine. Host catalog tables are a Cloud concern.
- **Affected:** `system/cloudflared1/system_methods.go`, `cmd/oss`, `factory/plugin_noop.go`, `README.md`. Not tagged. Ask before `./command.sh save`.

---

## 2026-10-11 — verified relation cardinality migration

- **Changed:** `PreviewRelationCardinality`, `MigrateRelationCardinality`, and `VerifyRelationCardinality` in `sqlquery`. SQL drivers delegate. D1 is unsupported. Mongo and bbolt are metadata-only.
- **Why:** A cardinality edit has to copy links and remove the old FK or pivot only after the pair sets match.
- **Affected:** `project/sqlquery/relation_migrate.go` and each driver's `relation_cardinality.go`. SQLite tests passed. Not tagged.

---

## 2026-10-05 — composite unique and stale 1:1 index

- **Changed:** `ApplyUniqueKeyDDL` and `ApplyStaleOneToOne` on sqlite, postgres, mysql, mariadb. Ensure calls them after `AddRelationFields`. SQLite relation signature includes unique keys.
- **Why:** Switching Suchok stock off 1:1 must remove `idx_stock_variant_id_unique` and add `idx_stock_variant_warehouse` while `variant_id` values stay.
- **Affected:** `project/sqlquery/unique_key_ddl.go`, each driver's `relation_ensure.go` and `unique_key_ddl.go`. Not tagged. Uncommitted.

---

## 2026-09-23 — SQLite food_order write trace

- **Changed:** Insert, connect-begin, connect-SQL, and connect-tx logs for model `food_order` only (DDL ms, lock wait, SQL text truncated).
- **Why:** Count queries and find the slow phase on a local POS create.
- **Affected:** `project/sqlite/mutation.go`, `query.go`, `food_order_debug_log.go`. Not tagged.

---

## 2026-09-07 — common-model shadows + SQLite reduce (v1.0.25)

- **Changed:** `InsertShadowIDs` / distinct column list on sqlcommon.
  Hide deleted on list/count/GetSingle. SQLite reduce copies IDs,
  verifies, then drops source; recreates id-only indexes; restores
  foreign_keys pragma.
- **Why:** Tenant tables must stay id-only without losing child FKs.
  sqlcommon↔sqlquery import was a cycle.
- **Affected:** `project/sqlcommon/shadow.go`, `sqlquery/common_*.go`,
  `project/sqlite/model_ddl.go`. Tag **v1.0.25**.

---

## 2026-09-03 — invites + membership store (v1.0.22)

- **Changed:** `user_projects` invite columns; membership store + retired
  Team/Org no-ops; `BOOTSTRAP_ADMIN_EMAIL` / random first-run password.
- **Why:** Pending invites need token/expiry; named Team graph dropped.
- **Affected:** `system/sqlcommon/user_project_invite*.go`, bootstrapmeta.
  Tagged **v1.0.22**. Engine **v2.4.49**.

## 2026-09-02 — D1 partner_id ALTER (v1.0.21)

- **Changed:** Idempotent `ALTER TABLE pro_tenants ADD COLUMN partner_id`.
- **Why:** Cloudflare D1 tenant catalogs need the same FK SQL/SQLite already persist.
- **Affected:** `system/cloudflared1/system_methods.go`. Tagged **v1.0.21**.

## 2026-08-30 — COUNT total + ListUserProjects + ListTeams hydrate (v1.0.20)

- **Changed:** `SearchSystemUsers` Total from COUNT; `ListUserProjects`;
  SQLite ListTeams fills role/permissions from `user_projects`.
- **Why:** Accounts page showed page size as total; Teams Role column
  was blank after Arango migrate.
- **Affected:** `system/sqlcommon/system_user_search.go`,
  `system/sqlite/functions.go`. Tagged **v1.0.20**.

## 2026-08-22 — is_super_admin column + unscoped search (1.0.19 unreleased)

- **Changed:** `EnsureSystemUserIsSuperAdminColumn`; bootstrap
  `admin@apito.io` sets `IsSuperAdmin`; `RepairSuperAdminEmails` on
  `EnsureSystemBootstrap`. Unscoped `SearchSystemUsers` returns empty
  unless `AllowUnscopedSystemUserList` or an email/name filter.
- **Why:** Flag must persist independently of `IsAdmin`; catalog dump
  was a privilege hole.
- **Affected:** `system/sqlcommon/is_super_admin_column.go`,
  `system/bootstrapmeta/super_admin.go`, SQL/mongo/bbolt/d1/arango
  bootstrap. Next tag **v1.0.19** (do not overwrite tagged v1.0.18).

## 2026-08-14 — SearchSystemUsers email eq (v1.0.18)

- **Changed:** sqlite/postgres/mysql/mariadb `SearchSystemUsers` filters `where.email.eq` via `sqlcommon.EmailEqFromParams`. Tag **v1.0.18**.
- **Why:** Unfiltered search made console Google OAuth treat `Results[0]` as the login user (bootstrap admin).
- **Affected:** `system/sqlcommon/email_eq.go`, `system/{sqlite,postgres,mysql,mariadb}/functions.go`. Engine pin → v1.0.18.

## 2026-08-08 — v1.0.15 on Studio prod

- **Changed:** Tag **v1.0.15** live via engine **v2.4.31** Studio deploy.
- **Why:** Close SaaS createUser `pu.oauth_sub` gap on production.

## 2026-08-07 — v1.0.15 project_users.oauth_sub

- **Changed:** `EnsureProjectUsersOAuthSubColumn` on system SQL migrate;
  UpdateUser includes `oauth_sub`. Pro `ensureProUsersSQLMigration` also
  calls it.
- **Why:** SaaS `createUser` SELECT/INSERT on `project_users` (`pu`) failed
  `no such column: pu.oauth_sub` — only project DB `users` was migrated in
  v1.0.13/14.
- **Affected:** `system/sqlcommon/project_users_oauth_sub.go`, system
  init/users, mongodb UpdateUser, pro sqlpro. Tag **v1.0.15** pending.

## 2026-08-06 — v1.0.13 oauth_sub + migrate order fix

- **Changed:** `oauth_sub` column/indexes; `ListProjectAuthUsersByOAuthSub`;
  ALTER ADD COLUMN **before** indexes that reference it. Regression test
  on legacy schema without column.
- **Why:** Android `loginUser` failed `no such column: oauth_sub` —
  CREATE INDEX ran before ALTER on existing SQLite.
- **Affected:** `project/projectauthusers/sql.go`, `sql_test.go`. Tag
  **v1.0.13** pending confirm.

## 2026-08-05 — v1.0.12 list ORDER BY from sort arg

- **Changed:** `sqlquery.RootListOrderByFromArgs` applies GraphQL `sort` for
  FieldIsSortable columns; wired into sqlite/sqlquery/postgres/mysql/mariadb
  list builders. Falls back to created_at default.
- **Why:** Sort was schema-only; SQLite always ordered by created_at.
- **Affected:** `project/sqlquery/root_list_order_by.go`, query builders.
  Requires open-core **v1.8.8** FieldIsSortable.

---
# open_driver — AI Changelog

Not git history — the *reasoning* behind changes. Newest on top.
Format per entry: date, **Changed**, **Why**, **Affected**.

---
## 2026-08-01 — Released v1.0.11
- **Changed:** SQLite `groupBy` aggregates (`group_by_identifier_N`), `ne`/`not_in`
  keep NULL rows (`IS NULL OR …`), list-filter element type-check, FK column
  indexes on `AddRelationFields`, relation-column ensure before groupBy.
  Tests: `filter_ne_null_test.go`, `aggregate_groupby_test.go`.
- **Why:** Suchok ledger filters dropped NULL `hidden`; returnable aggregates
  need groupBy on relation FKs. Must be tagged so Studio/non-replace engine
  builds do not stay on v1.0.10.
- **Affected:** `project/sqlite/{missing_methods,mutation,query_builder}.go` + tests.
  Engine pin → **v1.0.11**.

## 2026-07-30 — Released v1.0.10
- **Changed:** Ship aggregate helpers omitted from incomplete v1.0.9 tag.
- **Why:** Studio build failed on missing symbols from broken v1.0.9 module.
- **Affected:** sqlite aggregate helpers; engine pin skipped v1.0.9 → v1.0.10.

## 2026-07-30 — RenameModel ALTER TABLE (SQLite/Postgres)
- **Changed:** `RenameModel` uses dialect `ALTER TABLE … RENAME TO`; SQLite
  renames relation pivot/FK artifacts.
- **Affected:** Released as **v1.0.9** (incomplete) then fixed in **v1.0.10**.

---
