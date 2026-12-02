<!-- AI-log: written by an agent (Claude) from the owner's design and his metrics-alerting rules; the owner decides every rule here. -->

# AGENTS.md

Gophermart, the loyalty points service of the Yandex Practicum "Go advanced" graduation project,
built from the `go-musthave-diploma-tpl` template. One binary: an HTTP service where buyers
register, upload order numbers, see points the accrual system credits, and spend them. The
accrual system is a ready binary from the course. What the service does and every design
decision: `README.md` and the interactive page `docs/index.html`.

Module path is `github.com/Ilyuha888/gophermart`.

## Layout

Directories marked *planned* do not exist yet; each appears with the PR that puts code in it.

- `cmd/gophermart/` — entry point: flags and env, wiring, signal handling. Directory name is
  fixed by CI.
- `cmd/accrual/` — the accrual system binaries from the template, one per OS. Not ours; do
  not edit.
- `internal/logger/` — the `log/slog` logger, ported from metrics-alerting (D8).
- `internal/retry/` — repeats an operation that failed with a temporary error, with pauses
  of 1, 3 and 5 s; ported from metrics-alerting.
- `internal/handler/` — chi router, middleware (gzip, request log, auth cookie → JWT
  → user id in the request context) and handlers: decode, map errors to HTTP codes, encode.
- `internal/service/` — the rules: order numbers through the Luhn check, password hash
  (bcrypt), JWT, "enough points?".
- `internal/luhn/` — the Luhn check of order numbers, for uploads now and withdrawals later.
- `internal/storage/` — SQL over pgx, transactions.
- `internal/storage/database/` — opens the pgx pool, retrying the first connection, and
  applies the goose migrations embedded from `migrations/`.
- `internal/pgtest/` — test helper: a throwaway PostgreSQL database per test, from
  `TEST_DATABASE_DSN`; tests skip without it.
- `internal/accrual/` *planned* — the poller (ticker, worker pool, 429 pauses the whole pool)
  and the accrual HTTP client.
- `docs/index.html` — the interactive design page, served by GitHub Pages from `/docs`.

Layers call one way: handler → service → storage (D1). The poller writes through storage.

Do not create a directory before something goes in it. Git does not track empty
directories, and an empty package is noise.

## Commands

```sh
go build -o cmd/gophermart/gophermart ./cmd/gophermart   # the binary CI tests
go test ./...                                            # tests; database tests skip
TEST_DATABASE_DSN=postgres://postgres:postgres@localhost:5432/praktikum?sslmode=disable \
  go test ./...                                          # database tests too, on a real PostgreSQL
go test -cover ./...                                     # coverage, 60% required
go vet ./...                                             # what CI runs, minus the Practicum vettool
gofmt -l -w .                                            # format
```

The service needs `JWT_SECRET` in its environment (D14) and a database URI, `-d` or
`DATABASE_URI`; it does not start without either.

## CI

Two workflows, both triggered by any pull request and by pushes to `main` or `master`.
`gophermart.yml` can also be started by hand. Neither has a branch-name rule.

- `statictest.yml` — `go vet` with the Practicum `statictest` vettool. Must be green.
- `gophermart.yml` — builds `cmd/gophermart/gophermart` from inside its directory, then
  `gophermarttest` starts that binary itself on `localhost:8080` with a PostgreSQL database
  URI, and starts the accrual binary `cmd/accrual/accrual_linux_amd64` on a random free port.
  The Test step also sets `JWT_SECRET`.

After a template update (see `README.md`), re-check that the Test step still sets
`JWT_SECRET`.

## Git

Two stacks of pull requests.

- Docs stack: `pr01-docs` targets `master`, `pr02-plan` targets `pr01-docs`. The owner merges it
  into `master` himself.
- Code stack: seven PRs, C1 to C7, in [docs/PLAN.md](docs/PLAN.md) with the scope and acceptance
  criteria of each. C1 branches off `master` and targets it; each next PR branches off and
  targets the previous one. The course reviewer reviews the top PR.
- Do not merge. The owner merges the whole code stack after the course accepts it, with a
  merge commit, never squash. Fix a pushed lower branch with new commits only.
- Commit subject only, English, imperative.

## Conventions

- Prefer the standard library. Add a dependency in the PR that first needs it.
- Keep `main` thin: parse flags, build dependencies, call `run() error`. `os.Exit` skips
  deferred calls, so it belongs in `main` and nowhere deeper.
- Errors are returned, not panicked, and wrapped with `fmt.Errorf("...: %w", err)`.
- Comments carry a load-bearing why. A comment that restates the code gets deleted.
- Every package keeps its one-line package comment, and every exported identifier has a doc
  comment, as the task requires.
- Table-driven tests next to the code as `*_test.go`. The function is named
  `Test<Type>_<Method>_<Expected>`; each case states its own scenario in the subtest name.
  Test coverage stays at 60% or above, as the task requires.
- Package name equals directory name.
- Points are whole hundredths in `int64` and `BIGINT` (D5); converting to and from JSON numbers
  happens only at the edges: handler and accrual client.

## Working with the owner

The owner is learning Go here and stays the author. The full rules live in the owner's private
go-practicum repo, in AGENTS.md, section "How to work with the learner". In short:

- Structure is his: packages, names, signatures, interfaces, data model, DB schema. Bring 2–3
  options with a recommendation and wait for his pick.
- Explain Go on its own terms, without analogies to other languages.
- No slop: no defensive checks for cases that cannot happen, no one-caller helper layers, no
  comments that restate the code.
- AI-log: a file an agent wrote or substantially shaped gets a one-line comment at the top
  saying what came from AI and what the owner did.
- He pastes course material; agents do not browse the course or paste task text into
  external services.
- Autotest sources stay out of the design; test names, CI arguments and failure output come
  in at verification.
- Nothing is committed or pushed before he has read the diff.
