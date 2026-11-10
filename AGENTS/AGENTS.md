# Deadline Bot — AGENTS.md

Single source of truth for humans and AI agents working on this repo.
Last updated: 2026-11-10. If code and this file disagree, the code wins: fix this file.

---

## 1. What we are building

A personal Telegram bot in Go for ONE user (the owner; authorization by `OWNER_CHAT_ID`).
Nickname: "mini Jarvis". It is also a public pet project for GitHub / portfolio, so code quality and honest README matter.

### Features
1. **University deadlines.** The owner has no API access to MS Teams (Assignments). Tasks come in two ways:
   - paste the assignment text from Teams (first line = subject) → draft with «Добавить ✅ / Отмена» → task; the PDF can be attached (caption or next message) and is resent by the «📎 Задание» reminder button;
   - send the assignment PDF with a one-line caption (`ФБИС` or `ФБИС | Лаба 3`) → the bot gets the text from the pdf-parser service, finds the deadline after an explicit keyword → the same draft. Optional: on only when `PDF_PARSER_URL` is set;
   - manual `/add БИС | Lab 5 | 23.10 23:59`.
   The bot sends reminders at **12:00 Asia/Almaty**: 2 days before, 1 day before, and on the deadline day (loud message: "СЕГОДНЯ ДЕДЛАЙН, СДАЙ").
   Every reminder has inline buttons: **Сдал ✅**, **Отложить на 3ч**, **До завтра**.
   If a task is not done, the bot keeps nagging ("душит") until the owner presses Сдал.
   Priority subjects: БИС (Basics of IS) and ФБИС (Fundamentals of Business for IS).
2. **NetAcad tracker** (course: Cybersecurity Essentials; the owner is behind and needs pressure). Stage 2, **done**.
   - `/netgoal N ДД.ММ[.ГГГГ]` sets ONE goal (N modules by a date); `/mod n|a-b статус` sets module statuses **закрыл / прочёл / прошёлся** (only прочёл and закрыл count toward the plan); `/lab имя`, `/labdone id` track labs (no debt, only "left + pace"); `/net` shows the summary; `/netreset` wipes everything after a confirm button.
   - The plan and the **debt are computed, never stored** (`service.ComputeNet`, formula in §8).
   - Check-ins: 21:00 Asia/Almaty every day with buttons Закрыл / Прочёл / Прошёлся / Сегодня ничего; after the goal date also a 12:00 nag. A slot is open 3h, missed slots are skipped; everything done (all modules and labs) → silence.
   - Later: progress via screenshot.
3. **Parsing microservice** (stage 3): **PDF part done.** A separate repository, `pdf-parser` (next to this one on the owner's machine, not on GitHub yet): text layer via `ledongthuc/pdf`, OCR of scanned pages via poppler `pdftoppm` + Tesseract, SQLite cache by SHA-256, bearer-token HTTP API. The owner's old "File-managment-system" was reviewed and not reused (no cache, no PDF reading). Screenshots are a later step.
4. **Deploy** (stage 4): free hosting. The laptop cannot be a server.

### Non-goals (for now)
Multi-user support, web UI, Teams API integration, heavy local LLMs (Ollama on hosting is not an option).

---

## 2. How we work (roles and rules)

### Roles
- **Owner** — architect. Makes all key decisions and commits. Wants to understand every decision ("не слепой вайбкодер").
- **Main assistant (Claude chat)** — designs, writes code, prepares prompts for agents, triages agent reviews. Presents forks with a recommendation; the owner decides.
- **AI agents (this file's readers)** — executors/reviewers working in the repo (they can run `go build/vet/test`, migrations, integration tests). Free-tier limits: be economical.

### Rules for agents
1. **Do not commit or push.** The owner commits.
2. Make only the changes requested. No new features, patterns or abstractions "while you're at it". Report extra findings instead of fixing them.
3. If a point is ambiguous or conflicts with the code, STOP on that point and describe it. Do not guess.
4. **Do not tinker with dependency versions or `go.mod` by hand.** Do not loop `go get` / `go mod tidy` trying versions. If a build fails because of version compatibility, report the exact error and `go list -m` output and stop; the owner picks versions.
5. Never print, request, or commit secrets (bot token, DSN with password). Use mocks / `.env.example`.
6. Do not run `go test -race` on Windows (no CGO). Use `make test-race` only where a C toolchain exists (CI).
7. Do not write a full development plan unless asked; this file already has the roadmap.
8. Report format: files changed (one sentence each) → command output (errors in full) → what you could not do → findings you did not fix.
9. Do not trust claims from your own training data about "nonexistent" Go or library versions. Today's toolchain is newer than most training data. Check with `go version` / `go list -m`.

### Commits
Conventional style, one commit per step: `feat(config): ...`, `feat(repo): ...`, `fix(...)`, `test(...)`, `chore: ...`.

---

## 3. Stack and environment

- Go toolchain **1.27.1**; go.mod says `go 1.27.1`. The Dockerfile build stage uses `golang:1.27.1-alpine` — bump both together.
- PostgreSQL via **pgx v5** (`v5.11.0`), `pgxpool`.
- Migrations: **goose** v3.29.0 (`migrations/*.sql`), embedded via `migrations.FS` and applied at startup by `postgres.Migrate` (advisory lock against concurrent runs).
- Telegram: `github.com/go-telegram/bot` v1.27.0 (long polling); `golang.org/x/time/rate` limits reminder sends; `golang.org/x/sync/errgroup` in `main`.
- Logging: stdlib `log/slog`, JSON, global (see decisions).
- Env: `github.com/joho/godotenv` (only in `main`).
- pdf-parser client (`internal/pdfparser`): stdlib `net/http` only, no new dependency.
- Tests: stdlib `testing`; `pgxmock/v5` (`v5.2.0`) for cheap unit tests; real Postgres for integration tests.
- Owner develops on **Windows without CGO**. Some tooling runs in a Linux shell without C headers: keep `CGO_ENABLED=0` as default (see Makefile).

### Makefile targets
`make fmt`, `make vet`, `make test`, `make test-race` (`CGO_ENABLED=1`, CI only), `make run`, `make docker-build` (image `deadline-bot:dev`). Migrations run automatically when the bot starts.
`CGO_ENABLED=0` must be the default for `vet`/`test` — pgx is pure Go, and a missing C toolchain must not break the build.

CI: GitHub Actions (`.github/workflows/ci.yml`) runs gofmt/vet/race tests, the integration test against a Postgres service, and `docker build` on every push to `master` and every PR. The race detector runs only there.

---

## 4. Architecture and conventions

Layers: **delivery (telegram) → service → repo**. A layer knows the layer below only through an interface, **declared on the consumer side** (e.g. `service.TaskRepo`, `scheduler.Store`).

- `ctx context.Context` is always the first argument for anything touching DB/network.
- Errors wrapped with `%w`; no `panic` in working code; no mutable globals (the logger is the one deliberate exception).
- Constructors named `NewX`. Dependencies injected; time injected via `clock func() time.Time` where logic depends on "now".
- All times stored and passed as **UTC**; converted to `Asia/Almaty` only for display and for computing "12:00 local".
- DB errors are mapped to domain errors **inside the repository**: `pgx.ErrNoRows` and FK violation (`23503`) → `domain.ErrNotFound`. Only `internal/repository/postgres` imports pgx.
- Concurrency from day one: scheduler goroutine with ticker + worker pool, `errgroup` in `main`, graceful shutdown on SIGINT/SIGTERM.
- Secrets never in logs. Do not log the whole `Config`.

---

## 5. Decision log (made by the owner)

| Topic | Decision | Why |
|---|---|---|
| IDs | `BIGSERIAL` / `int64` | owner types `/done 7` by hand |
| Task status | `done_at TIMESTAMPTZ NULL` (NULL = not done) | gives fact + time, only 2 states |
| Subject | free text | no JOINs or management commands needed yet |
| DB errors | mapped to domain errors in repo | DB may not always be Postgres |
| Transactions | inside repo method (`CreateTask`), no UnitOfWork | personal bot, no over-engineering |
| Config | env only for: `TELEGRAM_BOT_TOKEN`, `OWNER_CHAT_ID`, `DATABASE_URL`, `LOG_LEVEL` (+ optional `PORT`, see below); the rest are constants | secrets + env-specific only |
| `.env` | loaded in `main` (`loadDotEnv`, searches upward), never in `config.Load()`; missing file is not an error | hosting provides real env |
| `config.Load()` | returns `(*Config, error)`, no panic; lists all missing vars | clean exit code 1 |
| Logger | global singleton: `logger.Init(level) error` (sync.Once) + `logger.Get()` = `slog.Default()` | owner's explicit choice |
| Log level | text `debug\|info\|warn\|error`, default `info`; validated only in logger | single place of validation |
| Reminder time | 12:00 local, constant in code | owner may lower it later |
| Input | manual `/add` + paste-to-import of Teams text (subject on the first line, `Срок заканчивается …` line); no Teams API | API not available; the bot runs on a server, so nothing can be read from the owner's devices |
| Import parser | regexp in `delivery/telegram/import.go`, no LLM | no paid API (owner's choice); deterministic and testable |
| Import confirmation | draft with buttons; nothing is written before «Добавить» | parser mistakes cost one tap, not a wrong task with reminders |
| Import drafts | in memory (`draftStore`), TTL 24h, single-use (`take`) | one owner; resending after a restart is cheap; no extra table |
| Attachments | only Telegram `file_id` in `tasks.file_id` (00003); a caption-less document attaches to the latest live draft | no file storage on the server |
| Free text | any message without `/` goes to import; unknown `/commands` still get help | paste must work without a command |
| Hosting | free tier; code must stay host-independent (single Docker image + env) | free tiers change |
| Postgres | chosen (also for the owner's interview) | — |
| `PORT` (exception to "4 env vars") | optional 5th env var, default `8080`, valid `1..65535`; parsed by `config.LoadPort()` (used by `config.Load()` and by `-healthcheck`) | hosting platforms inject `PORT`; health server and Docker HEALTHCHECK need it |
| Health endpoint | `GET /healthz` (`internal/delivery/health`): 200 `ok` if DB ping succeeds within 2s, else 503 `db unavailable`; error details only in logs | liveness for Docker/hosting without leaking internals |
| Docker image | build `golang:1.27.1-alpine`, runtime `gcr.io/distroless/static-debian13:nonroot`; no shell, so `bot -healthcheck` (reads only `PORT`, no `.env`, no secrets) is the HEALTHCHECK | small attack surface, static CGO-free binary |
| NetAcad goal | one active goal, singleton row `net_goal` (`id = 1 CHECK`); a repeated `/netgoal` updates N and the end date but keeps `start_date`, marks and labs | debt stays honest and cannot be wiped by one command |
| NetAcad old table | `netacad_goals` (00001, never used) dropped in 00004; its Down recreates it | it modelled "topics" with a stored `per_day`/`done_topics`; the new design computes debt |
| NetAcad counting | only `прочёл` and `закрыл` count; `прошёлся` is stored but not counted | an honest "I only clicked through" status that does not hide a gap |
| NetAcad setup day | modules counted on the day of the first `/netgoal` (or earlier) are `Base`, the starting point; the plan starts on `start_date + 1` | marking what is already done must not look like progress |
| NetAcad targets | cumulative target at the end of plan day `j` = `Base + ceil((N−Base)·j/D)`; debt = `max(0, target(yesterday) − done)` | `ceil`: never lets a fraction slip; last day target is exactly N |
| NetAcad labs | no debt; shown as "left of total" + pace; adding a lab needs a goal; no `/labdel`, no lab button; id via `BIGSERIAL` | labs appear over time, a debt would jump with every new lab |
| NetAcad status words | закрыл/закрыт/closed; прочёл/прочел/прочитал/read; прошёлся/прошелся/прошёл/прошел/skim/skimmed (case-insensitive, ё=е); no one-letter forms; no reset to "not started" | «п» is ambiguous; downgrade to прошёлся covers mistakes |
| NetAcad goal limits | `/netgoal`: 1..200 modules (`domain.MaxModules`), date only, not earlier than tomorrow, at most 366 days ahead | catches a typo in the year or the count |
| NetAcad check-ins | `scheduler.Checkins` loop (own ticker, same errgroup): 21:00 daily (unless there is no goal or everything is done), 12:00 only after the goal date; a slot is open 3h (`checkinMaxLate`), missed slots are skipped; claimed in `net_checkins` (one row per local date + slot) with the 5-minute lease, built before claiming; shares the reminder `Notifier` and its rate limiter | no spam after downtime, no duplicates after a restart, at-least-once like reminders |
| NetAcad "nothing today" | button «Сегодня ничего» writes nothing to the DB, only answers (and is offered in check-ins, not in `/net`) | it is an end-of-day confession, not data |
| NetAcad reset | `/netreset` shows `nrst:<unix>` / `nrstx:<unix>` buttons; the confirm is valid for 10 minutes (`resetTTL`), then `❌ кнопка устарела …`; one transaction deletes labs, modules and goal; `net_checkins` is kept | stateless: an old button cannot wipe a goal created later |
| NetAcad dates | goal and check-in dates are `DATE` (Almaty calendar days); in Go a `time.Time` at 00:00 UTC, never `.In(loc)` | exact day arithmetic, no DST questions; timestamps stay UTC |
| PDF parsing | separate service `pdf-parser` (own repo), not code inside the bot; chosen over finishing the old File-managment-system | OCR needs poppler + Tesseract, which would break the static distroless image; the old project had no cache and no PDF reading |
| pdf-parser stack | `ledongthuc/pdf` for the text layer (pdfcpu rejected: no readable text), SQLite cache (`modernc.org/sqlite`, no CGO) keyed by SHA-256, OCR in the first stage | owner's choices, 2026-11-10 |
| PDF import trigger | a PDF (MIME `application/pdf` or `.pdf` name) with a **one-line** caption that is not a command; a multi-line caption is still the Teams text import; no caption still attaches to the latest draft | keeps both old paths unchanged; Teams text is always multi-line |
| PDF import caption | `Предмет` or `Предмет \| Название`; without a title the first line of the file with ≥3 letters (not the deadline line) is used and the draft says so | the subject is never in the file in a reliable form |
| PDF deadline | only after an explicit keyword (Teams line, `Срок сдачи`, `Дедлайн`, `Deadline`, `Due`, `Submit by` …); first match wins, other different deadlines → warning in the draft; no year → current year, no time → 23:59 | a PDF has many dates; guessing would create wrong tasks |
| PDF import switch | env `PDF_PARSER_URL` + `PDF_PARSER_TOKEN` (token required when URL is set); empty URL = feature off, everything else unchanged | the bot must run without the second service |
| PDF file flow | `getFile` → download stream → `POST /v1/extract` stream; nothing on disk; only `file_id` stored; files over 20 MB refused before download | no file storage on the bot's host; Telegram's bot download limit |
| PDF errors | parser error codes → `domain.ErrPDFTooLarge/TooManyPages/Encrypted/Malformed` (owner-facing reply, logged as `pdf_rejected`) or `ErrPDFUnavailable` (logged as error); every reply suggests the Teams text as a fallback | the owner always has a working path |

---

## 6. Current state (2026-11-10)

**Done (stage 1, v1):** config (+`LoadPort`), JSON slog logger, domain; migrations embedded via `migrations.FS` and applied at startup (`postgres.Migrate`, goose + advisory lock); repository (tasks + reminders, `ClaimDue` lease with `FOR UPDATE OF r SKIP LOCKED`) with pgxmock unit tests and an integration test; service (`PlanReminders` with d2/d1/dday + up to 6 nags, task service with add/list/done/snooze/snooze-until-tomorrow); Telegram delivery (`/start`, `/help`, `/add`, `/list`, `/done`, `/snooze`, inline buttons, owner-only filter, rate-limited notifier, one log line per command/callback); scheduler (ticker + worker pool, at-least-once, graceful shutdown); wiring in `main` with `errgroup`; `GET /healthz` + `bot -healthcheck`; distroless Dockerfile; docker-compose (`db`, `bot` under profile `app`); GitHub Actions CI; README (English, CI badge).

**Done (Teams import, branch `feat/import-from-teams`):** `ParseImport` (Russian Teams format, validation: future date within a year, real date/time, length limits), drafts with «Добавить ✅ / Отмена» (`imp:<draft>`, `impx:<draft>`), duplicate warning against active tasks, `draft_id` in logs; PDF attachment via `tasks.file_id` (migration 00003), «📎 Задание» reminder button (`file:<id>`, keeps the reminder buttons), 📎 in `/list`; `GetTask` in service and `telegram.TaskService`; `SendDocument` in the `sender` interface.

**Done (stage 2, NetAcad tracker; commits bd39b42, 9c134e8, 59fd4f1, 22d820b, 981b902):** migration 00004 (`net_goal`, `net_modules`, `net_labs`, `net_checkins`; `netacad_goals` dropped); repo (`netacad.go`, `checkins.go`: goal upsert that keeps the start day, `SetModules` with `done_at` rules, labs, `ResetNet`, `ClaimCheckin`/`MarkCheckinSent`); service (`ComputeNet` pure plan/debt math, `service.Net` use cases, `BuildCheckin`); Telegram (`/netgoal`, `/mod`, `/lab`, `/labdone`, `/net`, `/netreset`, status buttons `net:<module>:closed|read|skim|none`, reset buttons `nrst:<unix>` / `nrstx:<unix>`, summary and check-in texts); scheduler `Checkins` loop; config `NetNoonHour=12`, `NetEveningHour=21`; wiring in `main`.

**Done (stage 3, PDF import; commit e996ed5 + docs):** `internal/pdfparser` client (`Text(ctx, io.Reader)`, error-code mapping, 200 s timeout, 8 MB response cap); config `PDF_PARSER_URL` / `PDF_PARSER_TOKEN`; `telegram.PDFReader` interface, `pdfimport.go` (`parsePDFCaption`, `parsePDF`, `scanDeadlines`, `parseDueDate`, `cmdImportPDF`, `tgFiles` download with the URL stripped from errors); new `telegram.New` signature `New(token, ownerID, svc, net, pdf, loc, clock)`; `/help` mentions PDF import only when it is on; log `cmd=pdf`, `result=pdf_rejected`.

**Not done:** README screenshot (placeholder comment; owner adds `docs/screenshot.png`), LICENSE (owner to choose), deploy (stage 4), NetAcad progress from a screenshot, Teams e-mail import over IMAP (next import step), screenshots of assignments (stage 3, second part), pdf-parser in this repo's compose, a live Telegram test of the PDF import, publishing the pdf-parser repository.

### Structure
```
deadline-bot/
├── .github/workflows/ci.yml
├── AGENTS/AGENTS.md
├── cmd/bot/main.go
├── internal/
│   ├── config/              config.go, config_test.go, pdfparser_test.go
│   ├── delivery/
│   │   ├── health/          health.go, check.go, health_test.go, check_test.go
│   │   └── telegram/        bot.go, notifier.go, parse.go, import.go, drafts.go, pdfimport.go, netacad.go, netparse.go,
│   │                        bot_test.go, log_test.go, notifier_test.go, parse_test.go, import_test.go, pdfimport_test.go,
│   │                        netacad_test.go, netnotify_test.go, netparse_test.go, networding_test.go
│   ├── domain/              errors.go, reminder.go, task.go, netacad.go, pdf.go
│   ├── logger/              slogger.go
│   ├── pdfparser/           client.go, client_test.go
│   ├── repository/postgres/
│   │     migrate.go, pool.go, repo.go, tasks.go, reminders.go, netacad.go, checkins.go,
│   │     *_test.go, repo_integration_test.go, netacad_integration_test.go (tag: integration)
│   ├── scheduler/           scheduler.go, checkins.go, scheduler_test.go, checkins_test.go, iface_check_test.go
│   └── service/             planner.go, tasks.go, netplan.go, netacad.go,
│                            planner_test.go, tasks_test.go, netplan_test.go, netacad_test.go
├── migrations/              00001_init.sql, 00002_claim.sql, 00003_task_file.sql, 00004_netacad.sql, embed.go
├── Dockerfile, .dockerignore, docker-compose.yaml
├── Makefile, go.mod, go.sum, .env.example, .gitattributes, .gitignore
└── README.md
```

---

## 7. Configuration

Required env: `TELEGRAM_BOT_TOKEN`, `OWNER_CHAT_ID` (int64), `DATABASE_URL`.
Optional: `LOG_LEVEL` (default `info`), `PORT` (default `8080`, `1..65535`; HTTP port of `/healthz` — the only exception to the 4-var rule, see decision log).
Optional pair for PDF import: `PDF_PARSER_URL` (`http(s)://host[:port]`, no credentials / query / fragment, trailing `/` trimmed; empty = off) and `PDF_PARSER_TOKEN` (required when the URL is set). Config errors never include either value.
Constants in `delivery/telegram`: `maxTelegramFile` (20 MB), `downloadTimeout` (2 min); in `pdfparser`: `Timeout` (200 s), `maxResponse` (8 MB).
`bot -healthcheck` reads only `PORT` (no `.env`, no secrets), GETs `http://127.0.0.1:$PORT/healthz`, exits 0 on 200 and 1 otherwise.
Constants in `config`: timezone `Asia/Almaty`, `ReminderHour=12`, `Tick=1m`, `Workers=3`, `NetNoonHour=12`, `NetEveningHour=21` (NetAcad check-in hours). The check-in window (3h) is `checkinMaxLate` in `scheduler`; the reset-button TTL (10 min) is `resetTTL` in `delivery/telegram`.
Import `_ "time/tzdata"` in `main` so `LoadLocation` works in minimal Docker images.

---

## 8. Database schema

`tasks`: `id BIGSERIAL PK, subject TEXT NOT NULL, title TEXT NOT NULL, details TEXT NOT NULL DEFAULT '', file_id TEXT NOT NULL DEFAULT '' (00003; Telegram file_id, '' = no file), deadline TIMESTAMPTZ NOT NULL, done_at TIMESTAMPTZ NULL, created_at TIMESTAMPTZ NOT NULL DEFAULT now()`. No index on `deadline` (personal scale).

`reminders`: `id BIGSERIAL PK, task_id BIGINT NOT NULL → tasks ON DELETE CASCADE, kind TEXT NOT NULL ('d2','d1','dday','nag','snooze'; set only from `domain.Kind*` constants, no CHECK constraint), remind_at TIMESTAMPTZ NOT NULL, claimed_at TIMESTAMPTZ NULL (00002), sent_at TIMESTAMPTZ NULL`. Partial index `reminders_due_idx (remind_at) WHERE sent_at IS NULL`.

`netacad_goals` (created in 00001, never used) is **dropped in 00004**; its Down recreates it so `goose down` stays reversible.

NetAcad tables (00004):
- `net_goal`: `id SMALLINT PK DEFAULT 1 CHECK (id = 1)` (singleton), `total_modules INT NOT NULL CHECK (>= 1)`, `start_date DATE NOT NULL` (day of the first `/netgoal`, never changed by updates), `end_date DATE NOT NULL` (last plan day, inclusive), `created_at`, `updated_at TIMESTAMPTZ`, `CHECK (end_date > start_date)`.
- `net_modules`: `num INT PK CHECK (>= 1)`, `status TEXT NOT NULL` (`skimmed|read|closed`, from `domain.Module*`, no CHECK), `done_at TIMESTAMPTZ NULL` (first time it became read/closed, kept on read→closed, cleared on downgrade to skimmed), `updated_at`. No row = not started. Rows with `num > total_modules` are ignored by the math but kept.
- `net_labs`: `id BIGSERIAL PK, name TEXT NOT NULL, created_at TIMESTAMPTZ, done_at TIMESTAMPTZ NULL`.
- `net_checkins`: `(local_date DATE, slot TEXT) PK` (`noon|evening`), `claimed_at TIMESTAMPTZ NOT NULL`, `sent_at TIMESTAMPTZ NULL`. At most 2 rows per day, no cleanup; `/netreset` does not touch it.

NetAcad **debt is computed, not stored** (`service.ComputeNet`). With `S = start_date`, `E = end_date`, `D = E − S`, `N = total_modules`, `Done` = modules 1..N with status read/closed, `Base` = those with `LocalDate(done_at) ≤ S`, `R = N − Base`, `target(j) = Base + ceil(R·j / D)` (j clamped to 0..D):
- `TargetToday = target(T − S)`, `TargetYesterday = target(T − S − 1)`, `T` = today (Almaty date);
- `Debt = max(0, TargetYesterday − Done)`; "plan for today" `LeftToday = max(0, TargetToday − Done)`;
- after the deadline (`T > E`) both targets are `N`, so `Debt = LeftToday = N − Done`.
Example (`N=28`, `S=06.11`, `E=15.12`, modules 1–5 closed on 06.11 → `Base=5`, `D=39`): with 6 done, on 20.11 `TargetToday=14`, `TargetYesterday=13`, `Debt=7`, `LeftToday=8`. After `/netgoal 28 31.12` (`D=55`) both targets are 11, so `Debt=5`.
Dates in Go are `time.Time` at 00:00 UTC (what pgx returns for `DATE`); day differences are exact; never call `.In(loc)` on them.

---

## 9. Repository contracts (implemented)

`type DB interface { Begin, Exec, Query, QueryRow }` — satisfied by `*pgxpool.Pool` and `pgxmock.PgxPoolIface`. `New(db DB) *Repo`.

| Method | Contract |
|---|---|
| `CreateTask(ctx, t, rem) (Task, error)` | task + reminders in ONE transaction; returns task with ID, CreatedAt |
| `ListActive(ctx) ([]Task, error)` | not done, `deadline ASC` |
| `GetTask(ctx, id) (Task, error)` | `domain.ErrNotFound` if absent |
| `MarkDone(ctx, id, at) error` | `ErrNotFound` if absent **or already done** |
| `AddReminder(ctx, rem) error` | `ErrNotFound` on FK violation (23503) |
| `ClaimDue(ctx, now, limit) ([]DueReminder, error)` | atomic lease: `FOR UPDATE OF r SKIP LOCKED`, only undone tasks, lease 5 min via `claimed_at` |
| `MarkSent(ctx, id, at) error` | `ErrNotFound` if absent or already sent |

Delivery semantics are **at-least-once**: a worker that dies mid-send loses its lease after 5 minutes and the reminder is claimed again.
Done tasks never reach `ClaimDue`, so their pending reminders need no cleanup.

NetAcad methods (`service.NetRepo`, plus the check-in pair used by `scheduler.CheckinStore`):

| Method | Contract |
|---|---|
| `GetNetGoal(ctx) (NetGoal, error)` | `ErrNotFound` if there is no goal |
| `UpsertNetGoal(ctx, g, at) (NetGoal, error)` | insert, or update total and end only; `start_date` of an existing goal is kept |
| `ListModules(ctx)` / `SetModules(ctx, from, to, st, at)` | `done_at` set for read/closed (an existing one is kept), NULL for skimmed |
| `AddLab(ctx, name, at)` / `ListLabs(ctx)` / `MarkLabDone(ctx, id, at)` | `MarkLabDone`: `ErrNotFound` if absent **or already done**; error texts never contain lab names |
| `ResetNet(ctx) error` | deletes labs, modules, goal in one transaction; `net_checkins` stays |
| `ClaimCheckin(ctx, slot, now) (bool, error)` | atomic `INSERT … ON CONFLICT DO UPDATE … WHERE sent_at IS NULL AND claimed_at < now − 5m`; `false` = already sent or held by another worker |
| `MarkCheckinSent(ctx, slot, at) error` | `ErrNotFound` if absent or already sent |

`service.Net` returns `domain.ErrNoGoal` when a goal is needed and absent, and `domain.ModuleRangeError` (unwraps to `ErrInvalidInput`) when a module is above the goal total.

---

## 10. Specs for the next steps

Steps 6–13 and N1–N4 are implemented; their specs are kept as a design record.

### Steps N1–N4 — NetAcad (design record)
- **N1** `feat(repo)`: migration 00004, `domain/netacad.go`, repo `netacad.go` + `checkins.go`, pgxmock and integration tests (the integration test skips if the NetAcad tables hold data).
- **N2** `feat(service)`: `ComputeNet` (pure, table-tested), `service.Net` use cases, `BuildCheckin` (says "nothing to send" if no goal, everything done, noon while not overdue, or the slot date is not today).
- **N3** `feat(telegram)`: commands, parsers (`netparse.go`), summary/check-in texts, status and reset buttons; one log line per command/callback with ids only, never lab names. A wording fix followed in 981b902.
- **N4** `feat(scheduler)`: `Checkins` loop in the same errgroup: build, claim, send via the shared `Notifier`, mark sent; a slot is open 3h after 21:00 (and 12:00 once overdue).

### Step 6 — `internal/service/planner.go` (pure function)
```go
func PlanReminders(deadline, now time.Time, loc *time.Location, hour int) []domain.Reminder
```
- `d2`: deadline's local date − 2 days at `hour:00`; `d1`: − 1 day; `dday`: deadline's date at `hour:00`.
- If the `dday` time is not before the deadline (e.g. deadline 09:00), use `deadline − 1h`.
- Nagging is planned here too: `nag` every 2h after `dday`, at most 6 — all before the deadline plus the first one at/after it (deadline 23:59 → 14,16,18,20,22,00). Done tasks are filtered by `ClaimDue`, so no cleanup is needed.
- Drop everything with `RemindAt <= now`. Sorted ascending, UTC.
- Table-driven tests: deadline in 5 days; in 1.5 days (`d2` dropped); tonight; today 09:00 with hour=12; already passed; month boundary.

### Step 7 — `internal/service/tasks.go`
```go
type TaskRepo interface { // declared in service
    CreateTask(ctx, domain.Task, []domain.Reminder) (domain.Task, error)
    ListActive(ctx) ([]domain.Task, error)
    MarkDone(ctx, id int64, at time.Time) error
    AddReminder(ctx, domain.Reminder) error
}
func New(repo TaskRepo, loc *time.Location, hour int, clock func() time.Time) *Service
type AddTaskInput struct{ Subject, Title, Details string; Deadline time.Time }
func (s *Service) AddTask(ctx, in AddTaskInput) (domain.Task, error) // ErrInvalidInput: empty subject/title, deadline not in future
func (s *Service) ListActive(ctx) ([]domain.Task, error)
func (s *Service) Done(ctx, taskID int64) error
func (s *Service) Snooze(ctx, taskID int64, d time.Duration) (time.Time, error) // reminder kind=snooze at now+d; returns its time (UTC)
func (s *Service) SnoozeUntilTomorrow(ctx, taskID int64) (time.Time, error)   // nearest upcoming ReminderHour local: today if before it, else tomorrow
```
Snoozing past the deadline is allowed on purpose: the planned `nag`s keep firing on the deadline day anyway.
Tests with a fake repo and a fake clock.

### Step 8 — `internal/delivery/telegram/parse.go`
```go
func ParseAdd(args string, now time.Time, loc *time.Location) (service.AddTaskInput, error)
```
Format `Subject | Title | date`. Dates: `DD.MM HH:MM`, `DD.MM.YYYY HH:MM`, `DD.MM` (time 23:59). No year → current year; a date in the past is an error. Tests: normal, extra spaces, missing separator, bad date, past date.

Custom snooze: `/snooze <id> <duration>` (e.g. `/snooze 7 3h`, `1h30m`), duration via `time.ParseDuration`, must be > 0; calls `Service.Snooze`.

### Step 9 — Telegram delivery
- `Bot.Run(ctx) error` blocks until ctx is cancelled. Any update/callback not from `OWNER_CHAT_ID` is ignored and logged at warn.
- Commands: `/start`, `/add`, `/list`, `/done <id>`, `/snooze <id> <duration>`.
- Inline callbacks: `done:<taskID>`, `snooze:<taskID>:3h`, `snooze:<taskID>:tomorrow`. Always answer the callback and edit the message so buttons disappear.
- `Notifier.Send(ctx, domain.DueReminder) error` implements `scheduler.Notifier`; uses `rate.Limiter` (`limiter.Wait(ctx)` before each send). `d2`/`d1` calm text; `dday`/`nag` loud text.

### Step 10 — Scheduler (`internal/scheduler`)
Ticker goroutine → `ClaimDue(now, 50)` → unbuffered `jobs` channel → N workers → `Notifier.Send` → `MarkSent`.
- On shutdown: stop claiming, close `jobs`, `wg.Wait()`.
- `MarkSent` uses `context.WithTimeout(context.WithoutCancel(ctx), 5s)` so a sent reminder is still marked during shutdown.
- On send error do NOT call `MarkSent`; the lease expires and the reminder retries.
- Test with fake `Store`/`Notifier`: two reminders go out; a send error never triggers `MarkSent`.

### Step 11 — Nagging (DECIDED, done in step 6)
Lives in the service: `PlanReminders` pre-plans up to 6 `nag`s every 2h on the deadline day. No new columns, no repo changes, nothing for the scheduler to decide.

### Step 12 — Wiring in `main`
cfg → logger → pool (`defer pool.Close()`) → repo → service → bot + notifier → scheduler → `errgroup` → graceful shutdown.
DoD: `/add`, `/list`, `/done` work locally; a test reminder with a deadline a few minutes ahead arrives.

### Step 13 — Release v1
- **13a (done):** `GET /healthz` + `bot -healthcheck`, optional `PORT`, multi-stage Dockerfile (`golang:1.27.1-alpine` → `distroless/static-debian13:nonroot`), `.dockerignore`, `bot` service in docker-compose (profile `app`), `make docker-build`.
- **13b (done):** GitHub Actions `.github/workflows/ci.yml` on push to `master` and on PRs: job `test` (gofmt check, `go vet ./...`, `go test -race ./...` with `CGO_ENABLED=1`), job `integration` (`postgres:16` service, `go test -tags integration ./internal/repository/postgres`), job `docker` (`docker build`, no push). Superseded PR runs are cancelled; `permissions: contents: read`.
- **13c (done):** README (English) covering what/why, reminder rules, commands, architecture and concurrency, configuration, quick start, testing, layout, design decisions, limitations and roadmap, with the CI badge; §6 refreshed. Screenshot pending: README has an HTML-comment placeholder for `docs/screenshot.png`, the owner adds the file.

---

## 11. Roadmap

- **Stage 2 — NetAcad: DONE** (modules with statuses, labs, computed debt, 21:00 check-ins and 12:00 overdue nags). Left for later: progress from a screenshot; resetting a module / deleting a lab if it turns out to be needed.
- **Next import step — Teams e-mail:** the owner forwards Teams notification e-mails from the university Outlook to Gmail; the bot reads Gmail over IMAP (app password), runs the same parser and sends the same draft. Dedup by `Message-ID`. Not started.
- **Stage 3 — parser microservice: PDF DONE** (`pdf-parser` repo + PDF import in the bot). Left: screenshots of assignments (pdf-parser would accept PNG/JPEG and go straight to OCR), one compose setup for the bot and the parser, a live test on real assignment PDFs and Russian/Kazakh scans.
- **Stage 4 — deploy:** one Docker image + env. A candidate free setup discussed: always-free small VM + free serverless Postgres. Free-tier terms change: verify before relying on them. Long-polling bots need an always-on process; sleeping free tiers break them.

---

## 12. Testing strategy

- Unit tests (stdlib + small fakes): config, planner, service, parsers (incl. `ParseImport` on real Teams texts), import/draft flow, scheduler, NetAcad (`ComputeNet` table tests, parsers, texts, check-in loop).
- PDF import: `parseDueDate` / `parsePDF` / `parsePDFCaption` table tests, the bot flow with `fakePDF` + `fakeFiles` (in `pdfimport_test.go`; the helper is `docMessage`, because `pdfMessage` already exists in `import_test.go`), and the client against `httptest`. No test needs a running pdf-parser.
- NetAcad integration test (`netacad_integration_test.go`) refuses to run (skips) if `net_goal`, `net_modules` or `net_labs` already hold rows.
- `pgxmock/v5` tests only for cheap repo concerns: **error mapping** (`errors.Is(err, domain.ErrNotFound)`), behavior on DB errors (error wrapped and NOT `ErrNotFound`), FK violation (`&pgconn.PgError{Code: "23503"}`).
- **Real Postgres** (tag `integration`, `TEST_DATABASE_URL`) for anything where SQL behavior matters, especially `ClaimDue` (second claim must not return the same reminder).
  `go test -tags integration ./internal/repository/postgres`
  The test applies migrations itself (`postgres.Migrate(ctx, pool, migrations.FS)`), so it works on an empty DB (CI) and on an already-migrated one, and it deletes its own data in `t.Cleanup`. Locally, use a throwaway container on a free port (5432 and 5433 are taken).
- If pgxmock keeps fighting the pgx version, the fallback decided in advance: drop mock tests for the repo and rely on integration tests. Do not burn time on version juggling.

---

## 13. Known issues / cleanup list

1. ~~`migrations/00002_claim.sql`: stray SQL in the Down section~~ — fixed (3d672e1).
2. ~~`env-example.env` → `.env.example`~~ — done.
3. ~~empty `internal/transport-telegram/`~~ — removed.
4. ~~`reminders_test.go` t.Skip stubs~~ — already real tests.
5. ~~`tasks_test.go` error cases~~ — fixed (55ec694).
6. ~~pgxmock compatibility note~~ — verified 2026-11-04: `go test ./...` passes with pgxmock `v5.2.0` + pgx `v5.11.0` (the old `TypeMap` error came from `pgxmock/v2`).
7. ~~`main.go` stale TODOs~~ — done (step 12).
8. ~~`scheduler.go` stub~~ — implemented (step 10).
9. ~~`import _ "time/tzdata"` in `main`~~ — done.
10. /snooze on an already-done task replies "Напомню…" but the reminder never fires (ClaimDue skips done tasks). Minor UX, not fixed.
11. Import drafts are lost on restart (in memory by design). An expired draft answers «черновик устарел», but its buttons stay on the message.
12. `details` is stored by the import but not shown anywhere yet (reminders, `/list`).
13. NetAcad: a mistyped lab cannot be deleted (only closed with `/labdone`); a module cannot be reset to "not started" (set `прошёлся` instead). Both are deliberate for now.
14. NetAcad: status buttons on an old check-in stay active until one of them is pressed and still set their module, so an old `Прошёлся` can downgrade a module closed later (and clear its `done_at`); `Сегодня ничего` stores nothing and, like any status button, removes the buttons from its message.
15. PDF import: with the feature off, a PDF with a one-line caption goes to the Teams text import and gets its "не нашёл строку со сроком" hint, which does not mention PDF import. Acceptable while the feature is optional.
16. PDF import: an auto-title can be a university header ("Kazakh-British Technical University"); the draft warns and the caption `Предмет | Название` overrides it. Tune the rule on real files if it misfires often.
17. PDF import: the bot in `docker compose --profile app` cannot reach pdf-parser (`localhost` is the container itself; no shared network). Not set up yet.

---

## 14. Security and git hygiene

- The repository is **public**. `.env` is in `.gitignore`; `go.mod` and `go.sum` MUST be committed (never ignore `*.sum`).
- If a bot token ever lands in git history: revoke it via @BotFather immediately.
- Never put real credentials in tests; use mocks and a local docker-compose database (`bot/bot@localhost:5433/deadlines`).
- `.gitignore` should cover: `.env`, `bin/`, `*.log`, `.DS_Store`, `go.work`, `go.work.sum`.
