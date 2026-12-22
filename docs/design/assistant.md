# Personal assistant in aefin

aefin uses the personal assistant of the aemarket platform: the core is `pkg/platform/assistant` in aenix-io/aemarket and the interface is the kit's `web/src/ui/assistant`, which AppShell mounts for every product. The platform design is [aemarket's docs/design/assistant.md](https://github.com/aenix-io/aemarket/blob/main/docs/design/assistant.md); this note covers only what aefin registers and why.

## What a user can do

The assistant is the user's own Claude (claude.ai, Claude Desktop or Claude Code) connected to `https://<aefin>/mcp` and signed in through aefin's OAuth as that user; aefin holds no model key. The page My space › Connect your Claude shows the address, the Claude Code command and the steps for claude.ai and Claude Desktop. The user's Claude answers questions about cash, burn, runway, forecasts, the review queue and the month close from aefin's tools, and every number it gives links to the report or the lines behind it.

The user's Claude can also propose a personal dashboard (for example "Cash and runway"), a change of the user's own settings (the start page, the sidebar, the density, the status and view Transactions open on) and an alert rule. A proposal waits in the Assistant panel next to search, with the reason Claude gave, until the user applies or discards it; every applied change can be undone in My settings.

## What aefin registers

- Widget tools: `fin_meta`, `fin_review_queue`, `fin_find_txns`, `fin_find_counterparty`, `fin_report`, `fin_investor_update` and `fin_close_status`. A dashboard widget reads one of them, built for the signed-in user with `MCP: true`, so the service applies the same checks as for Claude over MCP. Uploads, invoice entry and category proposals are not offered to widgets.
- No proposed action. Closing a month and confirming a categorisation stay with the owner in the browser.
- Prompts: `afford` (whether the company can afford a new cost, from the runway and the 12-month forecast, with the assumptions and a plain yes, no or "yes, until <month>") and `month_close` (what blocks each entity's last month from closing), next to the platform's `dashboard`, `weekly_audit` and the administrators' `company_audit`.
- Salaries: the reports give the cost per person only to administrators. The user's Claude reads the same reports as the user, so a viewer cannot get the amounts per person through it, and the product description tells Claude not to work them out from other figures.
- Preferences: the `txns` screen has a default status and view; App.tsx fills them into an empty query once per visit of the list, and a link that names its own status keeps it.
- Event: `statement.imported` (entity, account, number of new lines, money in and out in USD). One event is emitted per statement, never per line, so an alert cannot name a salary payment. The uploader gets the alert too, because it is news about the money and the owner usually uploads the statements.
- The user's space is `assistant/users/<login>.yaml` in the data repository; the store skips the `assistant/` folder when it loads the finance data. Proposals and alerts are kept under `<files-dir>/assistant`.

## Configuration

Nothing beyond `AEFIN_PUBLIC_URL`, from which the Connect page builds the MCP address. There is no model key, model or effort setting.

## Tests

`internal/server/assistant_test.go` checks the status with the MCP address and the prompts, the widget-tool allowlist, that a viewer gets no cost per person through the tools, and the whole flow with the owner's Claude on the real `/mcp`: a report and the `afford` prompt, a dashboard proposed, applied and evaluated, a preference applied and undone, and an alert after a statement import. `web/src/assistant.test.tsx` checks the Assistant button with the waiting proposal and My space in aefin's shell, the proposal in the panel, the Connect your Claude page and the default status of Transactions.
