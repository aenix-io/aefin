# Personal assistant in aefin

aefin uses the personal assistant of the aemarket platform: the core is `pkg/platform/assistant` in aenix-io/aemarket and the interface is the kit's `web/src/ui/assistant`, which AppShell mounts for every product. The platform design is [aemarket's docs/design/assistant.md](https://github.com/aenix-io/aemarket/blob/main/docs/design/assistant.md); this note covers only what aefin registers and why.

## What a user can do

A user opens the assistant with the "Ask AI" button next to search, with `mod+.`, or by typing a question into the command palette. The assistant answers questions about cash, burn, runway, forecasts, the review queue and the month close, and every number it gives links to the report or the lines behind it. It can also propose a personal dashboard (for example "Cash and runway"), a change of the user's own settings (the start page, the sidebar, the density, the status and view Transactions open on) and an alert rule. Nothing changes until the user clicks Apply, and every applied change can be undone in My settings.

A question such as "can we afford one more engineer at $8k a month from March?" is answered from the runway and 12-month forecast reports: the assistant adds the cost to each month from the start month, says what the closing cash, the lowest cash and the runway become, and lists the assumptions it made.

## What aefin registers

- Read tools: `fin_meta`, `fin_review_queue`, `fin_find_txns`, `fin_find_counterparty`, `fin_report`, `fin_investor_update` and `fin_close_status`. They are aefin's MCP tools, built for the signed-in user with `MCP: true`, so the service applies the same checks as for Claude over MCP. Uploads, invoice entry and category proposals are not offered.
- No write action. Closing a month and confirming a categorisation stay with the owner in the browser.
- Salaries: the reports give the cost per person only to administrators. The assistant reads the same reports as the user, so a viewer cannot get the amounts per person through it, and the prompt tells the model not to work them out from other figures.
- Preferences: the `txns` screen has a default status and view; App.tsx fills them into an empty query once per visit of the list, and a link that names its own status keeps it.
- Event: `statement.imported` (entity, account, number of new lines, money in and out in USD). One event is emitted per statement, never per line, so an alert cannot name a salary payment. The uploader gets the alert too, because it is news about the money and the owner usually uploads the statements.
- The user's space is `assistant/users/<login>.yaml` in the data repository; the store skips the `assistant/` folder when it loads the finance data. Conversations are kept under `<files-dir>/assistant`.

## Configuration

`ANTHROPIC_API_KEY` comes from the optional Kubernetes secret `assistant`. `AEFIN_ASSISTANT_MODEL` sets the model (default `claude-fable-5-2`) and `AEFIN_ASSISTANT_EFFORT` the effort (default `high`). Without the key the panel says that the assistant is not connected, and the rest of aefin works as before. `--dev-assistant-fake` (loopback only) answers with a scripted model over the real tools for local runs and the end-to-end test.

## Tests

`internal/server/assistant_test.go` checks the not-connected state, the read-tool allowlist, that a viewer gets no cost per person through the assistant, and the whole flow over HTTP with the scripted model: the affordability answer with its assumptions, a dashboard applied and evaluated, a preference applied and undone, and an alert after a statement import. `web/src/assistant.test.tsx` checks the Ask AI button and My space in aefin's shell, the not-connected panel and the default status of Transactions.
