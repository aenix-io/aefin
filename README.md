# aefin

aefin is the management accounting of a small group of companies. It brings in
the bank, card, processor and wallet statements of every entity, helps the owner
categorise each line once a month, closes the month when every balance matches
the statement, and turns the confirmed lines into the reports a founder needs:
plan against actual, profit and loss on a cash or accrual basis, cash flow with
a 13-week and a 12-month forecast, runway, customers, people costs and the
investor metrics. The books themselves stay with the accountants: aefin hands
each of them an export per entity, mapped to their chart of accounts.

aefin runs on the same platform as aemarket: sign-in with OpenID Connect or
GitHub, an access policy with admin, editor and viewer roles, and a git
repository that keeps every record as a YAML file, with one commit per change.
The code holds no data; the data repository is separate and private.

## What it does

**Statements.** aefin reads camt.053, Fio JSON, Wise CSV, ABO/GPC, MT940, OFX
and any CSV with a column mapping. A statement is accepted only when its
opening balance plus its lines equals its closing balance. A line seen before
is skipped by its bank id, its reference, or a fingerprint that does not depend
on the file format, so the same month can be loaded from two sources. A PDF
statement is read by Claude over MCP and submitted as rows, under the same
balance check.

**Three amounts.** Every line keeps the amount in the account's currency, in
the entity's currency and in USD, with the rate, its source and its date: the
Czech National Bank for a Czech company, the bank's own rate or the ECB for the
others. Crypto wallets are accounts too: a stablecoin payout is recorded in USD
at the time of payment with its transaction hash, and held tokens are tracked
in lots and remeasured at fair value at the end of a period.

**Monthly review.** The queue suggests a category for each new line from the
rules first and from history next. The owner confirms it, adds the dimensions
(project, customer, person, deal) and splits a line by amount or share, in
place, from the keyboard. A correction becomes a rule with one click. Transfers
between our own accounts and between our entities are paired, and a payment
that passes through an intermediary to several people is kept as a chain.

**Invoices.** Invoices are uploaded, not issued here. ISDOC files are read in
code, PDFs by Claude. aefin tracks the issue and due dates, the service period
and whether the invoice recurs, matches payments to it, and shows the aging of
receivables and the days sales outstanding.

**Month close.** A month closes only when every line is confirmed and every
account's balance matches its statement. After that, a change is an adjustment
with a reason, and the month can be reopened by an admin with a reason that is
kept.

**Reports.** The monthly pack, plan and actual, profit and loss, cash flow and
its forecasts (recurring items, open receivables, won CRM deals), runway and
burn, people costs (salaries are shown to admins only), customers linked to the
CRM's companies, MRR, ARR, net revenue retention and gross margin, and the
accountant's export. Every table downloads as CSV.

**MCP.** Claude can upload statements and invoices, submit rows read from a
PDF, read the review queue and propose categories, read the reports and draft
the investor update. It cannot confirm a categorisation or close a month.

## Running it

```sh
cd web && npm ci && npm run build && cd ..
go run ./cmd/aefin serve --repo /path/to/empty-bare.git --dev-login you
```

`--dev-login` signs every visitor in with all rights and is refused unless
aefin listens on a loopback address. `aefin serve -h` lists the environment:
the OpenID Connect issuer and client, the session key, the admins and the
sibling products in the sidebar. The deployment on Kubernetes keeps the data
repository as a bare repository on a volume, as aemarket does.

## Development

```sh
go vet ./... && go test -race ./...
cd web && npm run typecheck && npx vitest run
```

The UI shares aemarket's components through the git submodule
`web/vendor/aemarket`; clone with `--recurse-submodules`. The REST API is
described in [docs/api.md](docs/api.md). Tests use invented companies and
amounts only.

## License

aefin is licensed under the Apache License, Version 2.0. See [LICENSE](LICENSE).
