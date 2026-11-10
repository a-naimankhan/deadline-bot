# deadline-bot

[![CI](https://github.com/a-naimankhan/deadline-bot/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/a-naimankhan/deadline-bot/actions/workflows/ci.yml)

A personal Telegram bot in Go that tracks university deadlines for a single owner and nags until each task is marked done. It also tracks progress through a NetAcad course and nags about the debt. It is built with PostgreSQL, a ticker + worker-pool scheduler, and a distroless Docker image. The bot talks in Russian, so the commands and messages below are shown in Russian with English glosses.

<!-- TODO(owner): add docs/screenshot.png and uncomment: ![Bot in Telegram](docs/screenshot.png) -->

## Why

- The university uses MS Teams Assignments, and a student gets no API access to it. Instead, you copy the assignment text from Teams and paste it into the chat (optionally with the PDF), send the assignment PDF with the subject as its caption, or type one `/add` line.
- Reminders come at a fixed time (12:00 Almaty) and get louder on the deadline day, until you press "Сдал" ("Submitted").
- NetAcad: the bot knows how many modules you promised to finish by which date, asks every evening what you actually did, and carries the shortfall forward as debt.
- It is also a portfolio project focused on clean layering, testable concurrency and honest docs.

## Features

- Add, list, complete and snooze tasks from Telegram (owner only; every other chat is ignored and logged).
- Import an assignment by pasting its text from MS Teams, with a draft to confirm first. The assignment PDF can be attached and is resent from the reminder with one button (see [Import from Teams](#import-from-teams)).
- Optional: import an assignment straight from its PDF. The companion pdf-parser service turns the file into text (with OCR for scanned pages), and the bot finds the deadline in it (see [Import from a PDF](#import-from-a-pdf)).
- Automatic reminder schedule, described next.
- NetAcad tracker: a module goal with a deadline, per-module statuses, labs, a computed debt and a daily check-in (see [NetAcad tracker](#netacad-tracker)).
- Inline buttons on every reminder: `Сдал ✅` (done), `Отложить на 3ч` (snooze 3h), `До завтра` (until next 12:00).
- One JSON log line per command or button, with duration and result. Task text is never logged.
- No paid APIs: the import parsers are plain Go (regexp), files stay in Telegram, and PDF text comes from a self-hosted service.
- `GET /healthz` and a Docker HEALTHCHECK.

### Reminder rules

Times are Asia/Almaty. They are stored as UTC.

| Reminder | When | Message (gloss) |
|---|---|---|
| d2 | 12:00, 2 days before | `📌 Через 2 дня дедлайн` (deadline in 2 days) |
| d1 | 12:00, 1 day before | `⚠️ Завтра дедлайн` (deadline tomorrow) |
| dday | 12:00 on the deadline day; if the deadline is at or before 12:00, then deadline − 1h | `🚨 СЕГОДНЯ ДЕДЛАЙН, СДАЙ!` (deadline today, submit it!) |
| nag | every 2h after dday, at most 6: all before the deadline plus the first one at or after it | `🔔 ВСЁ ЕЩЁ НЕ СДАНО! Осталось 9ч 59м` (still not submitted, 9h 59m left) or, once passed, `⛔ ДЕДЛАЙН ПРОШЁЛ, А ТЫ НЕ СДАЛ!` (deadline passed and you didn't submit) |
| snooze | when you asked | `⏰ Напоминаю` (reminder) |

Example timeline for `/add БИС | Lab 5 | 23.11 23:59`:

- Sat 21.11 12:00 d2
- Sun 22.11 12:00 d1
- Mon 23.11 12:00 dday
- Mon 14:00, 16:00, 18:00, 20:00, 22:00 nag
- Tue 24.11 00:00 the final "passed" nag

Deadline 09:00 example: dday at 08:00 and one nag at 10:00.

- Reminders whose time already passed when the task is added are skipped (a task added 1.5 days ahead gets no d2).
- Once a task is done, its remaining reminders are never sent. The claim query skips done tasks, so no cleanup is needed.
- "Отложить на 3ч" adds a reminder in 3 hours. "До завтра" adds one at the next 12:00 (today if before noon). Snoozing adds a reminder and does not cancel the planned nags; that is on purpose.

## Commands

- `/start`, `/help`: list of commands
- `/add Subject | Title | date`: create a task (examples below)
- `/list`: tasks not done yet, nearest deadline first, with the time left or `просрочено` (overdue)
- `/done <id>`: mark done (`/done 7`)
- `/snooze <id> <duration>`: extra reminder later
- Any message without a leading `/`: import an assignment from Teams text (see [Import from Teams](#import-from-teams))
- A PDF with a one-line caption (`ФБИС` or `ФБИС | Lab 3`): import the assignment from the file, when pdf-parser is configured (see [Import from a PDF](#import-from-a-pdf))
- NetAcad: `/netgoal`, `/mod`, `/lab`, `/labdone`, `/net`, `/netreset` (see [NetAcad tracker](#netacad-tracker))

```
/add БИС | Lab 5 | 23.11 23:59
/add ФБИС | Essay | 23.11
/add БИС | Final | 23.11.2026 18:00
/snooze 7 3h
/snooze 7 1h30m
/snooze 7 3ч
/snooze 7 1ч30м
```

- Dates are `day.month` with an optional year and time; without a time the deadline is 23:59.
- Without a year, the current year is used. A date that has already passed is rejected, so in late December write the year explicitly.
- Durations use Go `time.ParseDuration` syntax (Russian `ч` = hours, `м` = minutes also work) and must be > 0.

Example exchange:

```
> /add БИС | Lab 5 | 23.11 23:59
Добавил #7: БИС — Lab 5
Дедлайн: 23.11 (пн) 23:59
> /list
Несданные задачи:

#7 БИС — Lab 5
   до 23.11 (пн) 23:59 (через 2д 3ч)
```

Glosses: "Added #7 ... Deadline: ..."; "Tasks not done: ... due ... (in 2d 3h)".

A reminder message (the dday one) looks like this, with three buttons under it:

```
🚨 СЕГОДНЯ ДЕДЛАЙН, СДАЙ!
БИС — Lab 5 (#7)
До 23.11 (пн) 23:59

[ Сдал ✅ ]
[ Отложить на 3ч ] [ До завтра ]
```

After a button press the message gets a status line (`✅ Сдано`, or `⏰ Отложено до 23.11 (пн) 15:00`) and the buttons disappear.

## Import from Teams

Copy the assignment from MS Teams, write the subject as the first line and send it to the bot:

```
фбис
Reading Exercise: Business Intelligence
Срок заканчивается 10 ноября 2026 г., 23:59
•
Допускается несколько отправок
Инструкции
Read case on pp.512-514 and answer questions on p.514
```

The bot answers with a draft. Nothing is saved until you press a button:

```
Нашёл задание:
ФБИС — Reading Exercise: Business Intelligence
Дедлайн: 10.11 (вт) 23:59

Read case on pp.512-514 and answer questions on p.514

[ Добавить ✅ ] [ Отмена ]
```

Glosses: "Found an assignment ... Deadline ...", buttons "Add" and "Cancel".

How the text is read:

- Line with the deadline: `Срок заканчивается 10 ноября 2026 г., 23:59` ("due on ..."). Also accepted: `Срок сдачи: 10 ноября, 18:00` and a date without a year or time. Missing year means the current year, missing time means 23:59.
- The line just above it is the title; everything above the title is the subject. One-word subjects up to 8 letters are upper-cased (`фбис` → `ФБИС`), so one subject does not end up under two names.
- Text after the deadline goes to `details`, without Teams service lines (`•`, `Допускается несколько отправок`, `Инструкции`).

Validation (the bot refuses with a hint instead of guessing):

- No deadline line, no subject or no title.
- A date that has passed, is more than a year ahead, or does not exist (`31 ноября`, `25:00`).
- Subject over 50 characters (usually the subject line was forgotten), title over 200; details are cut at 1000.
- If an unfinished task has the same title (and the same subject or deadline), the draft shows `⚠️ Похоже, это уже есть: #7 …` ("looks like it already exists").

Drafts:

- Kept in memory for 24 hours. Each draft can be used once, so a second press does not create a duplicate. After a restart, send the text again.
- Plain text that is not an assignment (for example `привет`) gets the format hint. Unknown `/commands` still get the help text.

### Attaching the PDF

- Send the PDF with the Teams text as its caption. Telegram limits captions to 1024 characters; for longer text use the next option.
- Or send the text first and then the PDF without a caption. The file is attached to the latest draft that has not been confirmed yet, and its old buttons keep working.
- Only Telegram's `file_id` is stored (`tasks.file_id`); the file itself stays in Telegram.
- Reminders of a task with a file get one more button, `📎 Задание` ("assignment"). It sends the PDF and leaves the reminder buttons in place. `/list` marks such tasks with 📎.

Error replies: `/done` (or the `Сдал ✅` button) on an unknown or already done task, and `/snooze` on an unknown id, give `Задачи #7 нет или она уже сдана.` (task #7 doesn't exist or is already done). Internal errors give a generic message; details go only to the logs.

## Import from a PDF

Optional. It works only when `PDF_PARSER_URL` and `PDF_PARSER_TOKEN` point to a running pdf-parser, a separate Go service in its own repository (not published yet) that turns a PDF into text. It reads the text layer and runs OCR (Tesseract) on scanned pages. Without these variables the bot behaves exactly as before.

Send the PDF with a one-line caption:

- `ФБИС`: the subject only. The title is taken from the first line of the file.
- `ФБИС | Lab 3`: the subject and the title.

The bot answers `⏳ Читаю PDF…` ("reading the PDF"), because OCR of a scan can take a minute or two. Then it shows the same draft as the Teams import:

```
Нашёл задание:
ФБИС — Laboratory work 3: VLANs
Дедлайн: 20.11 (пт) 23:59

Deadline: 20.11.2026 23:59
Configure two switches
📎 Файл прикреплён

Название — первая строка файла. Не то? Пришли файл с подписью «Предмет | Название».

[ Добавить ✅ ] [ Отмена ]
```

The last line ("the title is the first line of the file; not right? send it with the caption Subject | Title") appears only when the title came from the file. The task keeps the PDF as its attachment, so reminders get the `📎 Задание` button.

Which path a document takes:

| Message | What happens |
|---|---|
| PDF with a one-line caption | PDF import (this section) |
| PDF whose caption is the multi-line Teams text | [Import from Teams](#import-from-teams), the file is attached |
| PDF without a caption | attached to the latest unconfirmed draft |
| PDF whose caption starts with `/` | the command runs; the file is ignored |
| Not a PDF (by MIME type or `.pdf` name) | not sent to the parser |

How the deadline is found:

- Only after an explicit keyword: `Срок заканчивается`, `Срок сдачи`, `Крайний срок`, `Срок`, `Дедлайн`, `Сдать до`, `Сдача до`, `Submission deadline`, `Deadline`, `Due date`, `Due`, `Submit by` (case-insensitive). A bare date in the text is never taken as the deadline, and words that only start like a keyword (`Сроки`, `Deadlines`, `Due to`) are skipped.
- Between the keyword and the date there can be `:` or a dash, `is`, `on`, `by`, `until`, `до`, `не позднее`, and a weekday.
- Date formats: `20.11.2026`, `20.11.26`, `20/11/2026`, `20.11`, `2026-11-20`, `10 ноября 2026 г.`, `20 November 2026`, `20th of November`, `November 20, 2026`, `Nov. 20`. A time can follow (`23:59`, `в 18:00`, `at 11:59 PM`). Without a year it is the current year, without a time 23:59.
- If the keyword ends its line (a table cell), the date is read from the next line.
- Dates that do not exist (`31.11`, `25:00`) are skipped and the search goes on.
- The first deadline in the file wins. If the file has other, different deadlines (for example a late-submission date), the draft adds `⚠️ В файле есть и другие сроки — проверь дату` ("the file has other deadlines too; check the date").

The title, when the caption has none, is the first line of the file with at least three letters that is not the deadline line. All other lines go to `details` (cut at 1000 characters). Subject and title limits are the same as for the Teams import.

The bot refuses with a hint and creates nothing when:

- the file has no readable text, or no deadline line (`не нашёл в PDF срок сдачи`, with the accepted formats and the `/add` fallback);
- the deadline has passed or is more than a year ahead;
- there is no title in the file or in the caption;
- the file is over 20 MB (Telegram does not give bots bigger files), or pdf-parser rejects it as too large, too long, password-protected or damaged.

If some pages are scans and OCR is unavailable on the service, the bot still uses whatever text it got and says so in the draft (`⚠️ Часть страниц — сканы…`). If pdf-parser is down, the reply says the parsing service is unavailable and suggests the Teams text instead. The Teams text import keeps working in every case.

Privacy: the bot downloads the file from Telegram and streams it to pdf-parser; it does not write the file to disk and stores only the `file_id`. pdf-parser caches the extracted text by the file's SHA-256 on its side. Neither the bot nor the service logs document text.

## NetAcad tracker

For a course where you must finish N modules by a date. The bot keeps one goal, a status per module and a list of labs, and computes the plan and the debt from them. All replies are in Russian.

### Commands

| Command | What it does |
|---|---|
| `/netgoal 28 15.12` | Goal: 28 modules by 15.12 (`ДД.ММ` means this year, or `ДД.ММ.ГГГГ`; date only, not earlier than tomorrow, at most 366 days ahead; 1 to 200 modules). Repeating it changes the count and the date but keeps the start day, the marks and the labs. |
| `/mod 5 закрыл`, `/mod 1-5 прочёл` | Set a status for one module or a range. `-`, `–` and `—` work in ranges. A module number above the goal is rejected with `❌ В цели модули 1–28. Поменять число: /netgoal` (the goal covers modules 1–28; change the count with `/netgoal`). |
| `/lab Packet Tracer 4.2.1` | Add a lab (needs a goal; the name is up to 200 characters). The reply gives its id. |
| `/labdone 3` | Mark lab #3 as done. |
| `/net` | Summary, then a question about the next unfinished module with three buttons (no question once all modules are counted). |
| `/netreset` | Erase the goal, the module marks and the labs, after a confirmation button (valid for 10 minutes; an older button answers `❌ кнопка устарела — набери /netreset ещё раз`, "the button is stale, run /netreset again", and deletes nothing). |

Without a goal, the commands that need one answer `Цели NetAcad нет. Задай: /netgoal 28 15.12` (there is no NetAcad goal; set one).

Statuses (case-insensitive; `ё` and `е` are the same):

| Status | Words accepted | Counts toward the plan |
|---|---|---|
| `закрыл` (closed: read it and understood it) | `закрыл`, `закрыт`, `closed` | yes |
| `прочёл` (read) | `прочёл`, `прочел`, `прочитал`, `read` | yes |
| `прошёлся` (skimmed: clicked through) | `прошёлся`, `прошелся`, `прошёл`, `прошел`, `skim`, `skimmed` | no |

Any status can replace any other, so a mistake is fixed by setting a new status. There is no way to return a module to "not started".

### How the plan and the debt are computed

Debt is computed on every request, never stored. Only `прочёл` and `закрыл` count.

- The goal has a start day `S` (the day of the first `/netgoal`) and an end day `E` (inclusive). The plan has `D = E − S` days and starts on `S + 1`.
- Whatever is counted on day `S` or earlier is the starting point (`Base`), not progress. So right after `/netgoal` you mark the modules you have already finished.
- The cumulative target at the end of plan day `j` is `Base + ceil((N − Base) · j / D)`. Rounding up means a fraction of a module is never let slip, and the target on the last day is exactly `N`.
- Debt = `max(0, target at the end of yesterday − done)`. "Plan for today" = `max(0, target at the end of today − done)`; whatever is left of it at midnight becomes debt.
- After the end day, debt equals the number of modules left, and the summary says the deadline has passed.

Example: `/netgoal 28 15.12` on 06.11 gives 39 plan days. The same day you mark `/mod 1-5 закрыл`, so `Base = 5`, 23 modules remain, about 0.6 per day. On 07.11 you read module 6 and then do nothing.

| Day | Done | Target at the end of the day | Debt (target of the previous day − done) |
|---|---|---|---|
| 06.11 (setup day) | 5 | 5 | 0 |
| 07.11 | 6 | 6 | 0 |
| 09.11 | 6 | 7 | 1 |
| 20.11 | 6 | 14 | 7 |

On 20.11 the plan for today is 8 modules: the debt 7 plus today's own share. Running `/netgoal 28 31.12` then keeps the start day 06.11, so the targets are recomputed over 55 days and the debt shrinks to 5 instead of vanishing.

### Check-ins

- Every day at 21:00 (Asia/Almaty) the bot sends a summary of the day with the buttons `Закрыл`, `Прочёл`, `Прошёлся` for the next unfinished module and a fourth, `Сегодня ничего` ("nothing today"). The last one writes nothing to the database; it only appends a short (usually harsh) line to the message, like the other buttons do. Once all modules are counted, the summary comes without buttons.
- After the goal date the bot also sends a nag at 12:00, with the same buttons.
- The tone depends on the state: a plain summary, a harsher message when nothing was counted today, a setup-day message, and an overdue message that offers `/netgoal` for a new date.
- A slot is open for 3 hours after its time (21:00 until midnight, 12:00 until 15:00). If the bot was down for that whole window, the slot is skipped rather than sent late. A restart inside the window does not send it twice.
- When all modules are `прочёл` or `закрыл` and no lab is open, the bot stays silent.
- Pressing any of the four buttons removes the buttons and adds a status line to the message; the three status buttons also set the module. The buttons on an old check-in still set their module.

### Labs

Labs have no debt, because they show up over time and a debt would jump with every new one. The summary shows how many are open, a pace based on the days left (for example `≈1 раз в 8 дн.`, "about once every 8 days"), and up to 5 open labs with their ids. Labs are marked done only with `/labdone <id>`; `/net` has no lab buttons.

## Architecture

Layers: delivery (telegram) -> service -> repository (pgx); the health endpoint pings the pool directly. Interfaces are declared on the consumer side: `service.TaskRepo`, `service.NetRepo`, `scheduler.Store`, `scheduler.Notifier`, `scheduler.CheckinStore`, `scheduler.CheckinService`, `scheduler.CheckinNotifier`, `telegram.TaskService`, `telegram.NetService`, `telegram.PDFReader`, `health.Pinger`. The PDF client (`internal/pdfparser`) is plain HTTP and is wired in only when configured.

```mermaid
flowchart LR
  TG["Telegram Bot API"] <-->|long polling| BOT["delivery/telegram: commands, buttons"]
  BOT --> SVC["service: AddTask, Done, Snooze, PlanReminders"]
  SVC --> REPO["repository/postgres (pgx)"]
  SCHED["scheduler: ticker 1m + 3 workers"] -->|"ClaimDue / MarkSent"| REPO
  SCHED -->|Send| NOTIF["telegram Notifier, 1 msg/s"]
  CHECK["scheduler: check-in loop, 12:00 and 21:00"] -->|BuildCheckin| NETSVC["service: NetAcad plan and debt"]
  CHECK -->|"ClaimCheckin / MarkCheckinSent"| REPO
  NETSVC --> REPO
  CHECK -->|SendCheckin| NOTIF
  BOT --> NETSVC
  BOT -->|"POST /v1/extract (optional)"| PDFP["pdf-parser service: text layer + OCR, cache"]
  NOTIF --> TG
  REPO --> PG[("PostgreSQL")]
  HEALTH["GET /healthz"] -->|Ping| PG
```

### Life of a reminder

1. `/add` is parsed. `PlanReminders` computes all reminders up front, including nags. The task and its reminders are inserted in one transaction.
2. Once at startup and then every minute, the scheduler calls `ClaimDue(now, 50)`. A single SQL statement selects due, unsent reminders of unfinished tasks whose lease is free or expired, locks them with `FOR UPDATE OF r SKIP LOCKED`, and stamps `claimed_at = now`. That is a 5-minute lease.
3. Claimed reminders go through an unbuffered channel to 3 workers.
4. A worker waits on the rate limiter (1 message/s, Telegram's per-chat limit), sends the message with buttons, then calls `MarkSent`.
5. If the send fails, the reminder is not marked; after the 5-minute lease it is claimed again. If the send succeeds but `MarkSent` fails, a duplicate is possible. The delivery semantics are at-least-once: a duplicate reminder beats a missed deadline.
6. Rationale for SKIP LOCKED + lease: the claim is atomic in the database, so correctness does not depend on running exactly one process, for example when an old and a new container overlap during a redeploy.

### Life of a check-in

1. A second loop (`scheduler.Checkins`) has its own ticker (1 minute) but lives in the same `errgroup`. For each slot that is open right now (21:00, and 12:00 for the overdue nag), it asks the service whether there is anything to say.
2. If there is, it claims the slot in `net_checkins` with the same 5-minute lease as reminders. The claim is one atomic `INSERT … ON CONFLICT DO UPDATE … WHERE`, so a restart or a second instance cannot send the same slot twice.
3. The message goes through the same `Notifier` as reminders, so both loops share one rate limiter (1 message/s). Then the slot is marked sent with the same shutdown-safe timeout.
4. A failed send is retried once its 5-minute lease expires, on a later tick inside the 3-hour window. A crash between send and mark can give one duplicate, as with reminders.

### Life of a PDF import

1. A PDF with a one-line caption arrives. The caption is parsed first, and files over 20 MB are refused before anything is downloaded.
2. The bot replies `⏳ Читаю PDF…`. Handlers run in their own goroutines (the library default), so a slow OCR does not block other commands or buttons.
3. `getFile` gives a download link. The response body is streamed straight into `POST /v1/extract` of pdf-parser, with `Authorization: Bearer <PDF_PARSER_TOKEN>`. Download timeout is 2 minutes; the whole parser request may take 200 s, longer than the service's own 180 s extraction limit.
4. pdf-parser answers with the text and a `complete` flag. Its error codes become domain errors: too large, too many pages, password-protected, damaged (the owner gets a specific reply), or unavailable (network, timeout, wrong token, 5xx).
5. `parsePDF` finds the deadline and the title, and the result goes into the same in-memory draft store as the Teams import. Nothing is written to the DB before `Добавить ✅`.
6. The link to a Telegram file contains the bot token, so download errors are stripped of the URL before they are logged.

### Graceful shutdown

- SIGINT/SIGTERM cancels the root context. `errgroup` runs the bot, the scheduler, the check-in loop and the health server; if one fails, the others stop too.
- The scheduler stops claiming, closes the jobs channel and waits for its workers.
- `MarkSent` runs under `context.WithTimeout(context.WithoutCancel(ctx), 5s)`, so a reminder that was already sent is still recorded during shutdown.
- The health server shuts down with a 5s timeout, and the DB pool is closed last.

### Startup and operations

- Migrations are embedded in the binary (`go:embed`) and applied at startup with goose. A Postgres advisory lock prevents two instances from migrating at once.
- `GET /healthz` returns 200 `ok` if the DB answers a ping within 2s, otherwise 503 `db unavailable`. Details go only to the logs.
- The Docker image is built with `golang:1.27.1-alpine`. It is a static CGO-free binary on `gcr.io/distroless/static-debian13:nonroot`, with no shell and running as non-root. tzdata is embedded via `time/tzdata`.
- There is no curl in the image, so the HEALTHCHECK runs `/bot -healthcheck`. This mode reads only `PORT` (no `.env`, no secrets) and GETs `http://127.0.0.1:$PORT/healthz`.

## Tech stack

Go 1.27.1 · PostgreSQL 16 · pgx v5 (pgxpool) · goose v3 · go-telegram/bot · golang.org/x/sync/errgroup · golang.org/x/time/rate · log/slog (JSON) · pgxmock v5 · Docker (distroless) · GitHub Actions

## Quick start

Prerequisites: Go 1.27.1+, Docker with Compose v2, and a bot token from @BotFather.

Option A, the DB in Docker and the bot from source:

```bash
git clone https://github.com/a-naimankhan/deadline-bot.git
cd deadline-bot
docker compose up -d --wait     # Postgres 16 on localhost:5433 (bot/bot, db "deadlines")
cp .env.example .env            # set TELEGRAM_BOT_TOKEN and OWNER_CHAT_ID
go run ./cmd/bot                # applies migrations, starts polling; or: make run
curl http://localhost:8080/healthz   # -> ok
```

Option B, everything in Docker:

```bash
cp .env.example .env            # set TELEGRAM_BOT_TOKEN and OWNER_CHAT_ID
docker compose --profile app up -d --build
docker compose ps               # bot should become "healthy"
docker compose logs -f bot      # Ctrl+C to stop following
```

Notes for option B:

- Inside compose, DATABASE_URL is overridden to `db:5432`.
- `/healthz` is published only on `127.0.0.1:8080`.
- Do not run A and B at the same time: two pollers with one token get `409 Conflict` from Telegram.
- Stop with `docker compose --profile app down` (or `docker compose down` for option A).

See [.env.example](.env.example) and [docker-compose.yaml](docker-compose.yaml).

Optional, import from a PDF with option A: start pdf-parser (its compose publishes it on `127.0.0.1:8090`) and add to `.env`:

```env
PDF_PARSER_URL=http://localhost:8090
PDF_PARSER_TOKEN=<the API_TOKEN of pdf-parser>
```

At startup the bot logs `"msg":"pdf import","enabled":true`. With option B, `localhost` inside the bot container is the container itself, and the two compose projects share no network yet, so this setup is not covered here.

### Finding your OWNER_CHAT_ID

- Easiest: message @userinfobot in Telegram; it replies with your numeric ID.
- Or: start the bot with the placeholder `OWNER_CHAT_ID=123456789` from `.env.example` and send your bot any message. The bot ignores it and logs a WARN line like `{"time":"…","level":"WARN","msg":"ignored message from stranger","chat_id":<your id>}`. Put that number into `.env` and restart.
- Use a private chat with the bot. Messages are matched by chat ID and buttons by user ID, and in a private chat the two are equal.

## Configuration

| Variable | Required | Default | Description |
|---|---|---|---|
| `TELEGRAM_BOT_TOKEN` | yes | — | Token from @BotFather. Checked at startup (getMe). |
| `OWNER_CHAT_ID` | yes | — | Numeric (int64) Telegram ID of the only user the bot serves. |
| `DATABASE_URL` | yes | — | Postgres DSN, e.g. `postgres://bot:bot@localhost:5433/deadlines?sslmode=disable`. |
| `LOG_LEVEL` | no | `info` | `debug`, `info`, `warn` or `error`. JSON logs to stdout; `debug` adds source locations. |
| `PORT` | no | `8080` | HTTP port for `/healthz` (1..65535). Hosting platforms often set it. |
| `PDF_PARSER_URL` | no | — | Base URL of pdf-parser, `http(s)://host[:port]`, without credentials, query or fragment; a trailing `/` is trimmed. Empty: PDF import is off. |
| `PDF_PARSER_TOKEN` | if `PDF_PARSER_URL` is set | — | The `API_TOKEN` of pdf-parser, sent as a bearer token. |

- `.env` is optional. It is loaded from the current directory or the nearest parent, and real environment variables take precedence.
- If required variables are missing, the bot exits with code 1 and lists all of them.
- Fixed in code on purpose (not configurable): timezone Asia/Almaty, reminder hour 12:00, NetAcad check-ins at 21:00 (and 12:00 after the goal date) with a 3h window, tick 1 min, 3 workers, claim batch 50, lease 5 min, nag every 2h (max 6), send rate 1 msg/s, DB ping timeout 2s, PDF download timeout 2 min, pdf-parser request timeout 200 s.
- Config errors never echo the values of `PDF_PARSER_URL` or `PDF_PARSER_TOKEN`.

## Testing

```bash
make test        # go fmt + go vet + unit tests (CGO_ENABLED=0); or: go test ./...
```

Integration test (real Postgres; skipped when TEST_DATABASE_URL is unset; it applies migrations and cleans up its own rows):

```bash
docker run -d --rm --name deadline-bot-testdb -e POSTGRES_USER=bot -e POSTGRES_PASSWORD=bot \
  -e POSTGRES_DB=deadlines -p 5434:5432 postgres:16
until docker exec deadline-bot-testdb pg_isready -h 127.0.0.1 -U bot -d deadlines; do sleep 1; done
TEST_DATABASE_URL='postgres://bot:bot@localhost:5434/deadlines?sslmode=disable' \
  go test -count=1 -tags integration ./internal/repository/postgres
docker stop deadline-bot-testdb
```

- Race detector: `make test-race` (needs CGO and a C toolchain). CI always runs `go test -race ./...` on Linux.
- CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs on every push to master and every PR. Checks: gofmt, `go vet` (with and without the integration tag), race tests, the integration test against a `postgres:16` service, and `docker build`.
- What is covered:
  - the planner: table-driven edge cases such as noon deadlines, month boundaries and late additions;
  - the service, with a fake repo and a fake clock;
  - parsers, including the Teams import on real assignment texts;
  - the import flow: draft, confirm, cancel, expiry, double press, duplicate warning, PDF in a caption or attached later, the `📎` button;
  - PDF import: deadline formats and keywords (table-driven, including dates that must not match), title and details, caption parsing, routing (which documents go to the parser), every refusal and parser error, the feature switched off, and that neither the bot token nor internal addresses reach a reply or a log line;
  - the pdf-parser client against an `httptest` server: request shape, error-code mapping, a server that is down, a timeout and an oversized response;
  - bot commands, buttons and the stranger filter, against a fake Telegram API;
  - notifier texts and buttons (including a cancelled rate-limit wait that sends nothing);
  - the scheduler: send then mark, a failed send is never marked, a claim error does not stop the loop, MarkSent survives shutdown;
  - NetAcad: the plan and debt math (table-driven, including the worked example above), service use cases, command and range parsers, texts and buttons, check-in sending, and the check-in loop with its 3h window;
  - the health handler;
  - repository error mapping with pgxmock;
  - `ClaimDue` never returning the same reminder twice, and `file_id` surviving a round trip (integration);
  - NetAcad storage (integration): `DATE` round trip, `done_at` rules, the check-in claim lease and the reset. That test skips itself if the NetAcad tables already hold data.

## Project layout

```
.
├── cmd/bot/main.go             # wiring: config, logger, DB pool, migrations, errgroup; -healthcheck mode
├── internal/
│   ├── config/                 # env parsing and constants
│   ├── domain/                 # Task, Reminder, NetAcad types, domain errors
│   ├── logger/                 # global JSON slog logger
│   ├── service/                # PlanReminders and task use cases; NetAcad plan/debt math (netplan.go) and use cases (netacad.go)
│   ├── scheduler/              # reminder ticker + worker pool (scheduler.go); NetAcad check-in loop (checkins.go)
│   ├── repository/postgres/    # pgx repository, ClaimDue lease, NetAcad storage (netacad.go, checkins.go), goose migrator
│   ├── pdfparser/              # HTTP client of the pdf-parser service
│   └── delivery/
│       ├── telegram/           # commands, buttons, parsers, Teams import + drafts, PDF import (pdfimport.go), NetAcad commands and texts (netacad.go, netparse.go), rate-limited notifier
│       └── health/             # /healthz server and -healthcheck client
├── migrations/                 # goose SQL files (00004 = NetAcad tables) + embed.go
├── .github/workflows/ci.yml
├── Dockerfile, .dockerignore, docker-compose.yaml
├── Makefile, .env.example, .gitattributes, .gitignore, go.mod, go.sum
├── README.md
└── AGENTS/AGENTS.md            # design notes and decision log
```

## Design decisions

One line each; the full log is in [AGENTS/AGENTS.md](AGENTS/AGENTS.md) (section 5).

- Paste-to-import (plus manual `/add`) instead of an integration: there is no access to the MS Teams Assignments API, and the bot runs on a server, so it cannot read anything from the owner's devices.
- The import parser is regexp-based, not an LLM: no API costs, and its results are deterministic and testable on real Teams texts. A draft with confirmation buttons catches what the parser gets wrong.
- Import drafts live in memory, not in the DB: there is one owner, and resending the text after a restart is cheap.
- Attachments are stored as Telegram `file_id` only: no file storage on the server.
- PDF parsing is a separate service, not a library inside the bot: OCR needs poppler and Tesseract, which would break the static distroless image, and the parser can be reused or scaled on its own. The feature is off until it is configured.
- The PDF deadline needs an explicit keyword. An assignment PDF is full of dates (lecture dates, the semester, page footers); guessing among them would create wrong tasks. The draft and the "other deadlines" warning cover what is left.
- All reminders (including nags) are planned when the task is created. The scheduler stays simple (claim, send, mark) and holds no business rules.
- At-least-once delivery with a DB lease: a duplicate reminder is cheaper than a missed deadline, and a crashed worker cannot lose one.
- NetAcad debt is computed from marks and dates on every request, never stored: it cannot drift, and changing the goal date recomputes it.
- Cumulative targets are rounded up (`ceil`): the plan is a little stricter early and never lets a fraction of a module slip.
- Whatever is marked on the day the goal is created is the starting point, not progress, and a repeated `/netgoal` keeps the start day. Otherwise one command could wipe the debt.
- Only `прочёл` and `закрыл` count: "skimmed" is an honest status that does not hide a gap.
- Goal and check-in dates are `DATE` columns holding Almaty calendar days, which keeps day arithmetic free of time zone and DST questions.
- Check-ins reuse the reminder machinery: a DB lease per (date, slot) and the same `Notifier` with its rate limiter. A 3-hour window stops a restart from sending stale slots.
- `/netreset` confirms with a button that carries a timestamp and expires in 10 minutes: no token table and no in-memory state, and an old button cannot erase a goal created later.
- `done_at TIMESTAMPTZ NULL` instead of a status enum: it records both the fact and the time, and there are only two states.
- `BIGSERIAL` IDs: the owner types `/done 7` by hand.
- Interfaces live on the consumer side: each layer depends only on what it uses, and fakes in tests are trivial.
- DB errors are mapped to domain errors inside the repository: only `internal/repository/postgres` imports pgx.
- Times are stored in UTC; Asia/Almaty is used only for display and for computing "12:00 local".
- Only secrets and environment-specific values come from env (plus an optional `PORT`); everything else is a constant. That means fewer knobs to misconfigure.
- Migrations are embedded and run at startup under an advisory lock: one binary, and no separate migrate step on the host.
- One Docker image plus env, host-independent: free hosting tiers change.
- Distroless image with a self-healthcheck: a small attack surface, and no shell or curl needed.

## Limitations

- Single user by design.
- The timezone and the reminder and check-in times are fixed in code.
- There is no edit or delete command for tasks; a wrong task can only be marked done.
- NetAcad: one goal at a time; a module cannot go back to "not started" (set `прошёлся` instead); there is no `/labdel` (a mistyped lab can only be closed with `/labdone`); labs have no buttons; the check-in hours are fixed in code.
- NetAcad progress is typed in by hand; there is no screenshot input yet.
- `/add` sets subject, title and deadline only; `details` is filled only by the Teams import and is not shown in reminders yet.
- The Teams text import understands the Russian Teams interface only (`Срок заканчивается …`).
- Import drafts are lost on restart.
- PDF import needs the pdf-parser service; without it the deadline always comes from the pasted text. It is not wired into this repo's Docker Compose yet.
- PDF import finds a deadline only after one of the listed keywords, takes the first one in the file, and treats a date without a year as this year. A title taken from the first line can be a university header; the draft says so, and the caption `Subject | Title` overrides it.
- PDF import has been tested on generated PDFs and sample files, not yet on a real set of university assignments; OCR quality on Russian and Kazakh scans is not measured.
- Screenshots (photos of an assignment) are not accepted yet.
- Duplicates are possible in rare failure cases (at-least-once).
- `/snooze` on an already done task is accepted, but the reminder never fires.
- Not deployed yet; it runs locally or in Docker.

## Roadmap

- **NetAcad tracker**: done (goal, module statuses, labs, computed debt, daily check-ins). Possible next steps: progress from a screenshot, a way to reset a module or delete a lab.
- **Teams e-mail import**: read the Teams notification e-mails over IMAP (forwarded to Gmail) and send the same drafts automatically.
- **Parsing microservice**: PDFs are done (pdf-parser plus the PDF import above). Next: screenshots of assignments, and running the bot and the parser in one compose setup.
- **Deploy**: the same image plus env on an always-on free host. Long polling needs a process that does not sleep.
- Out of scope: multi-user support, a web UI, a Teams API integration.
