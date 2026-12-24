# aefin REST API

Everything is under `/api/`, JSON in and out, served to a signed-in visitor (the session cookie of the shared sign-in) or to an MCP client with a bearer token. Record shapes are the JSON of the Go types in `pkg/fin/model.go` (field names as in their `json` tags); amounts are decimal strings (`"-1234.5"`); dates `YYYY-MM-DD`, months `YYYY-MM`. Report shapes are `pkg/report/types.go`.

## Conventions

- **Roles.** `viewer` reads everything except per-person payroll amounts; `editor` (the accountant) also uploads, edits, exports; `admin` (the owner) also confirms categorisation, closes and reopens months, and edits the access policy. A route that needs more answers 403 `{code: "adminRequired" | "readOnly"}`.
- **Errors** are RFC 7807 problems: `{status, code, detail}`; `detail` is a sentence for people. 422 carries `problems: [{path, detail}]` for field errors.
- **Versions.** Records that people edit carry `version` (the hash of the stored record). A write sends the `version` it was based on; when the record changed meanwhile the answer is 409 `{code: "conflict", detail, current: <record>}`.
- **Undo.** Every write answers `{..., undo: "<token>"}`. `POST /api/undo {token}` reverts that write as one new commit (it is refused with 409 when the records changed since, or 423 when their month closed since).
- **Closed months.** A write to a transaction of a closed month answers 423 `{code: "monthClosed"}`; post an adjustment instead.
- **Lists** are always arrays and maps always objects: an empty list answers `[]`, never `null`. A field that holds one record (`document`, `suggestion`, `pair`) is `null` when there is none.
- **CSV.** Report tables export at `GET /api/reports/{id}.csv?table=<table id>&...` (UTF-8 with BOM, formula cells escaped); `&dialect=cz` gives semicolons and decimal commas. Exporting needs `editor`.

## Session and reference data

| Route | Answer |
|---|---|
| `GET /api/access` | `{login, name, role, can_write, can_admin, links: [{id, label, url, icon}]}`; `links` are the sibling products' sections (Dream 100, CRM, ...) for the shared sidebar, each with `access` checked by the UI |
| `GET /api/meta` | `{settings, entities, accounts, categories, dims, templates, rules, counterparties, budgets: [{id, entity, year, name, active}], closes, version}`; everything small the screens need, cached by the UI until `version` changes |
| `GET /api/status` | `{sync, head, broken_files, last_backup, repository: {state, problems, checked_at}}`; `state` is `damaged` when the clone was repaired after damage or an object of the history cannot be read, and `problems` says what it is |
| `GET /api/search?q=` | `{txns: Txn[≤20], counterparties: [...], invoices: [...]}` for the command palette |

## Setup (editor; entities and accounts: admin)

| Route | Body → answer |
|---|---|
| `POST /api/entities`, `PUT /api/entities/{id}` | `Entity` (+`version`) → `{entity, undo}` |
| `POST /api/accounts`, `PUT /api/accounts/{id}` | `Account` → `{account, undo}` |
| `PUT /api/categories` | `{categories: Category[], version}` → `{categories, undo}`; refuses removing a category in use (archive it) |
| `PUT /api/dims/{kind}` | `DimKind` → `{dim, undo}` |
| `POST /api/dims/{kind}/values` | `DimValue` → `{value, undo}` (create on the fly from a picker) |
| `GET /api/counterparties?q=` | `Counterparty[]` with `stats: {count, total_usd, last}` |
| `POST /api/counterparties`, `PUT /api/counterparties/{id}` | `Counterparty` → `{counterparty, undo}` |
| `POST /api/counterparties/{id}/merge` | `{into}` → `{counterparty, moved, undo}` |
| `PUT /api/account-maps/{entity}` | `AccountMap` → `{map, undo}` |
| `POST /api/templates`, `PUT /api/templates/{id}`, `DELETE /api/templates/{id}` | `Template` → `{template, undo}` |

## Transactions and the review queue

| Route | Body → answer |
|---|---|
| `GET /api/txns?entity=&account=&month=&from=&to=&status=&category=&dim.<kind>=&counterparty=&q=&pair=&chain=&min=&max=&sort=&limit=&offset=` | `{items: Txn[], total, sum_usd}`; `status` is `new,suggested,confirmed` (comma list) or `unconfirmed`; `sort` `date` (default, newest first), `-amount`, `amount`; `limit` default 500, max 5000 |
| `GET /api/txns/{id}` | `{txn, account, counterparty, pair, chain, allocations, invoices, documents, history: [{actor, at, summary}], proposals: {pairs: PairProposal[], matches: MatchProposal[]}, locked}` |
| `PUT /api/txns/{id}` | `{version, splits?, counterparty_id?, note?, docs?}` → `{txn, undo}`; editing splits of a confirmed txn keeps it confirmed only for an admin |
| `POST /api/txns/{id}/template` | `{version, template}` → `{txn, undo}` |
| `POST /api/txns` | a manual line or an adjustment: `{entity, account, date, amount, currency, description, counterparty_id?, splits, reason}`; in a closed month `reason` is required and the line is marked `adjustment` → `{txn, undo}` |
| `POST /api/review/confirm` (admin, not over MCP) | `{items: [{id, version, splits?}]}` → `{txns, undo, rule_offer?: {txn, rule, template, would_apply}}`; confirms each, all or nothing; when a confirmed line's splits differ from its suggestion, `rule_offer` proposes a rule from that correction |
| `POST /api/review/unconfirm` (admin) | `{ids}` → `{txns, undo}` |
| `GET /api/review?entity=&month=` | `{items: Txn[] (unconfirmed, oldest first), counts: [{entity, month, count}], pairs: PairProposal[]}` |
| `POST /api/review/suggest` | `{ids?}` → re-runs suggestions on unconfirmed lines `{changed, undo}` |
| `POST /api/review/propose` (MCP: Claude proposes) | `{items: [{id, splits, why, confidence}]}` → `{txns, undo}`; sets `suggestion.source = claude`, never confirms |

## Rules

| Route | Body → answer |
|---|---|
| `POST /api/rules`, `PUT /api/rules/{id}`, `DELETE /api/rules/{id}` | `Rule` → `{rule, undo}` |
| `POST /api/rules/from-txn` | `{txn, name?}` → `{rule, template, would_apply: count}` (a draft, nothing saved) |
| `POST /api/rules/reorder` | `{id, priority}` → `{rules, undo}` |
| `POST /api/rules/test` | `Rule` → `{matches: Txn[≤50], total}` |

## Pairs, intercompany and chains

| Route | Body → answer |
|---|---|
| `GET /api/pairs?entity=&month=` | `{pairs: Pair[], proposals: PairProposal[], unpaired_intercompany: Txn[]}` |
| `POST /api/pairs` | `{out, in, kind, meaning?}` → `{pair, undo}`; sets both legs' splits to the internal category |
| `DELETE /api/pairs/{id}` | → `{undo}` |
| `GET /api/chains`, `GET /api/chains/{id}` | `[{chain, txns, summary}]` / `{chain, txns, summary: {source_usd, delivered_usd, kept_usd}}` |
| `POST /api/chains`, `PUT /api/chains/{id}`, `DELETE /api/chains/{id}` | `Chain` → `{chain, undo}` |

## Statements, documents, invoices

| Route | Body → answer |
|---|---|
| `POST /api/imports/sniff` | multipart `file` → `{format, account_guess, accounts: [ids], mapping?, headers?, rows?, period}` |
| `POST /api/imports` | multipart `file`, `account?`, `format?`, `mapping?` (JSON) → `{import, added: Txn[], duplicates, undo}`; a statement that fails the balance check answers 422 `{code: "balanceMismatch", detail, import}` and adds nothing |
| `POST /api/imports/rows` (the PDF path, Claude over MCP) | `{account, file_doc?, from, to, opening, closing, currency, rows: importer.Row[]}` → same as above |
| `GET /api/imports?account=&month=` | `Import[]` |
| `DELETE /api/imports/{id}` | removes the import's lines when none is confirmed or in a closed month → `{removed, undo}` |
| `POST /api/documents` | multipart `file`, `kind`, `entity?`, `link_txn?`, `link_invoice?` → `{document, undo}` |
| `GET /api/documents/{id}/file` | the bytes |
| `GET /api/invoices?entity=&direction=&status=&customer=&q=` | `[{...Invoice, state: {status, paid, outstanding, days_overdue, paid_date}, customer_name}]`; `customer_name` is the counterparty's name, else the name of the invoice's customer |
| `GET /api/invoices/{id}` | `{invoice, state, customer_name, allocations, txns, document}` |
| `POST /api/invoices` | `Invoice` (manual or parsed from a PDF by Claude) → `{invoice, undo}`; an issued invoice names its customer by `counterparty`, `customer` or `counterparty_name` (found by name or created); `recurring: true` on the invoice marks every line recurring |
| `POST /api/invoices/upload` | multipart `file` (ISDOC, ISDOCX or a PDF with an embedded ISDOC), `direction?` → `{invoice, undo}`; a PDF without ISDOC answers 422 `{code: "needsClaude"}`: Claude reads it and posts `POST /api/invoices` |
| `PUT /api/invoices/{id}`, `DELETE /api/invoices/{id}` | → `{invoice, undo}` |
| `GET /api/invoices/{id}/matches`, `GET /api/txns/{id}` `proposals.matches` | `MatchProposal[]` |
| `POST /api/allocations` | `{txn, invoice, amount}` → `{allocation, undo}` |
| `DELETE /api/allocations/{id}` | → `{undo}` |

## Plan, contracts, forecast inputs

| Route | Body → answer |
|---|---|
| `GET /api/budgets/{id}` | `Budget` |
| `POST /api/budgets` | `{entity, year, name, copy_from?}` → `{budget, undo}` |
| `PUT /api/budgets/{id}` | `{version, lines}` (cells changed or all) → `{budget, undo}` |
| `POST /api/budgets/{id}/import` | `{csv}` (columns: category id or name, then 12 month columns, or `category,month,amount` rows) → `{budget, undo, unknown: [category names]}` |
| `POST /api/budgets/{id}/activate` | → `{budgets, undo}` |
| `GET/POST/PUT/DELETE /api/contracts[/{id}]` | `Contract` |
| `POST /api/contracts/crm-sync` | `{deals: [{id, title, company_id, company_name, value, currency, won_at, expected_close?, probability, recurring_monthly?}]}` (read by the UI from the CRM with the visitor's own CRM session) → `{created, updated, undo}` |
| `GET/POST/PUT/DELETE /api/recurring[/{id}]` | `Recurring`; `POST /api/recurring/detect` proposes recurring items from history |

## Month close

| Route | Body → answer |
|---|---|
| `GET /api/closes?entity=` | `[{entity, month, closed, status: CloseStatus}]` for every month of history |
| `GET /api/closes/{entity}/{month}` | `CloseStatus` |
| `POST /api/closes/{entity}/{month}` (admin, not over MCP) | `{statement_balances?: {account: amount}}` → `{close, undo}`; 409 `{code: "notReady", status}` when not ready |
| `POST /api/closes/{entity}/{month}/reopen` (admin, not over MCP) | `{reason}` → `{close, undo}` |

## Rates and crypto

| Route | Body → answer |
|---|---|
| `GET /api/rates?base=&quote=&from=&to=` | `Rate[]` |
| `POST /api/rates` | `Rate` (manual) → `{rate, reconverted, undo}` |
| `POST /api/rates/fetch` | `{source: cnb|ecb, from, to}` → `{added, reconverted, undo}` |
| `GET /api/lots?account=` | `Lot[]` |
| `POST /api/valuations` | `{account, token, date, price_usd}` → `{valuation, undo}` |
| `GET /api/valuations?account=` | `Valuation[]` |

## Reports

`GET /api/reports/{id}?entity=&from=&to=&basis=cash|accrual&version=` → `Report`. Ids: `home`, `monthly`, `planfact`, `pnl`, `cashflow`, `forecast13w`, `forecast12m`, `runway`, `people`, `customers`, `investor`, `accountant`, `intercompany`. `GET /api/reports/investor-update?month=` → `{markdown}`.

MRR and ARR (`investor`, and ARR in `monthly`) come from recurring invoice lines spread over their service months, converted at the issue date, and from signed contracts for months no invoice covers. In the month of today a customer whose recurring service ended the month before still counts, because its renewal is due and not invoiced yet; a note names those customers. For an entity whose currency is not USD the reports add the same figures in USD (`mrr_usd`, `arr_usd`, with `currency: "USD"` on the KPI).

## Shapes not in model.go

- `PairProposal`: `{out, in, kind, meaning, score, reason}` (txn ids; score 0..1)
- `MatchProposal`: `{txn, invoices: [ids], amounts: [per invoice, invoice currency], score, reason}`
- `CloseStatus`: `{entity, month, ready, unconfirmed, problems: [{kind, account, txn, detail, blocking}], balances: AccountBalance[]}`; problem kinds `unconfirmed`, `balance_mismatch`, `no_statement`, `previous_open`, `before_history`, `missing_document` (not blocking)
- `importer.Row`: `{bank_id, reference, date, value_date, amount, currency, orig_amount, orig_currency, fx_rate, fee, vs, ks, ss, counterparty, counterparty_account, description}`
