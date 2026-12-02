<!-- AI-log: written by an agent (Claude) from the owner's design; replaces the template's Russian text. -->

# cmd/gophermart

The entry point of Gophermart, the loyalty points HTTP service.

Run it with `JWT_SECRET`, a database URI and the accrual address set; it does not start without
them:
`JWT_SECRET=<secret> go run ./cmd/gophermart -a localhost:8080 -d <postgres uri> -r <accrual address>`.
Each flag has an environment variable that wins over it: `-a` `RUN_ADDRESS`, `-d` `DATABASE_URI`,
`-r` `ACCRUAL_SYSTEM_ADDRESS`. `-log-level` sets the log level (default `info`); `-h` lists the flags.
