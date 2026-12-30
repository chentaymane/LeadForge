# Run LeadForge locally

[Quick start](../README.md#quick-start) · [Discovery](#find-buyers-for-a-product) · [Troubleshooting](#troubleshooting)

## Installation

The [Go server](../web_server.go) embeds the interface. There is no separate database or frontend build.

**Upgrading from 7.x or earlier?** Version 8 moves all workflows into the browser. The old search flags and task commands have been removed. Existing settings and files stay in your LeadForge folder. Reinstall from the updated source and restart the server.

Install [Go 1.26.12 or newer](https://go.dev/dl/), then clone the project.

```sh
git clone https://github.com/chentaymane/LeadForge.git
cd LeadForge
go run .
```

To install a reusable launcher, run `./install.sh` on macOS or Linux, or `.\install.ps1` in Windows PowerShell. Both installers update the project executable and install a copy on your user path or in your selected directory.

Launch **leadforge** from the installed executable or run `leadforge`. Keep the server running while you work. If your browser does not open, use the local URL printed at startup. For a fixed address, run `leadforge --port 8080 --no-open` and open [localhost on port 8080](http://127.0.0.1:8080/). Stop the server with Ctrl+C.

## Configure the workspace

**Search.** Choose Standard search to work without a model. For assisted search or the AI agent, open **Settings → AI provider**. Select the provider and check its model and base URL before entering a key. Save, then choose **Run diagnostics**. The connection test sends a short request to the configured model.

**Email.** Open **Settings → SMTP account** and enter the details provided by your mail service. LeadForge uses [go-mail](https://github.com/wneessen/go-mail) to submit messages. Hosted providers may charge for usage.

**Local preview.** The [example CSV](shops.csv) uses reserved example addresses and simulated statuses. The first two contacts are eligible for preview. The third has opted out. Use the [sample text](../templates/message.txt) to see how template fields work. Do not send to these addresses.

## Find buyers for a product

1. Open **Discovery** and choose **Find buyers**.
2. Enter `coloring books` as the product and `Paris, France` as the location. This searches for businesses that could stock the product.
3. Set **Email target** to 50 and **Time budget** to `30m`. Leave **Include business inboxes** enabled to include addresses such as `sales@`.
4. Choose **Start discovery**. In **Activity**, follow progress, stop the run, or download reports.

The target counts unique matching addresses. A deadline or exhausted sources can leave you with fewer results. **By niche** searches for a type of business directly. **Websites & people** accepts known sites, names, or a business domain.

## Combine searches and check duplicates

Select **Multi-search** in **By niche** or **Find buyers** and enter one query per line. You can also paste several lines directly. For example, try these business categories together.

```text
Independent bookstores
Toy shops
Museum gift shops
```

Each submission accepts up to 50 distinct queries. Repeated lines are skipped automatically. Each query uses the same location and its own target and time budget. Two searches run at once. Use **Activity** to stop an active search or cancel one in the queue.

**Results** combines the discovery reports in your workspace, including partial results and reports from previous sessions. You can choose one batch instead. Matching ignores capitalization and surrounding spaces in email addresses. **Duplicates merged** counts extra rows. Select **Duplicates only** and expand **Found in** to see where an address appeared. Original reports stay intact.

Search or filter the table, then export all matching contacts across pages as CSV, JSON, or an email-only TXT file. **Verify matches** copies that selection to Verification for review. Uploaded verification files and sender previews stay separate from the discovery list.

## Verify and send

| Tool | What to do |
| --- | --- |
| **Activity** | Search contacts by email, name, or company. Filter by status and browse 25 rows at a time. **Verify full list** uses the whole discovery export, regardless of the current filter. |
| **Verification** | Choose a workspace export or upload TXT, CSV, TSV, or JSON up to 10 MiB. Download the full report or open the ready list in the sender. |
| **Settings** | Configure your SMTP hostname, port, encryption, and sender address. The optional AI panel supports local models and hosted providers. **Run diagnostics** tests the configured AI connection. |
| **Email sender** | Load an example or write a subject and message with fields such as `{{.first_name}}` and `{{.business_name}}`. Add a suppression list if needed. Preview the rendered messages and review skipped contacts. |

To test a template, enter your own **Test inbox**, generate a preview, and confirm the test. Clear the test address and generate a new preview before reviewing a batch. Sending always requires confirmation. Use only contacts you have permission to email and honor opt-outs.

A `domain_valid` result means the domain has mail routing. Optional SMTP verification checks recipient acceptance without delivering a message. Neither verification nor SMTP acceptance guarantees inbox placement.

## Files and privacy

- The server listens on the loopback interface. Search queries, website requests, DNS checks, and optional SMTP checks can use the network.
- AI-assisted searches and the AI agent can share queries, website text, and contact details with the selected provider. Choose **Standard search** to leave AI off.
- Settings and saved AI keys live in `~/.leadforge/config.json`. An SMTP password entered in Settings lasts for the server session. Keep the configuration directory private.
- **Activity** lists the current session. Uploaded lists, templates, previews, and reports remain in `~/.leadforge/workspace/run-*`. Results automatically loads saved discovery reports. Import a saved CSV to reuse a verification export after restarting. Delivery history is stored in `workspace/delivery.jsonl`. Set `LEADFORGE_CONFIG_DIR` to change the base directory.
- Discovery exports CSV, XLSX, JSON, JSONL, TSV, HTML, Markdown, and plain text. Verification produces a full CSV and JSON report plus a ready CSV.

## Troubleshooting

| Symptom | What to check |
| --- | --- |
| The browser says Disconnected | Check that the server is running. A restart can change the port. Reopen the printed URL to get a fresh local session. |
| A search is queued | Two searches can run at once. The time budget starts when a slot opens. |
| A search finished below target | Check the stop reason and run output in Activity. A deadline, exhausted sources or eight consecutive idle rounds can end a run early. Try a broader location or a different niche. |
| Results and Activity show different counts | Results merges addresses across saved reports. Activity shows individual runs in the current session. Check the search group and filters. |
| Diagnostics failed | Read the run output. Check write access to your settings folder, then confirm the AI provider, model, endpoint and key. A local model server must be running. |
| A message was skipped | Check verification status, opt-outs, suppression, the message limit and prior delivery attempts. Inspect the delivery log before retrying an uncertain send. |
| The SMTP connection failed | Confirm the hostname, username and encryption with your provider. Common pairs are STARTTLS with port 587 and implicit TLS with port 465. Re-enter the session password after a restart. |

Keep the server on loopback. It is intended for a single local user. Do not share a workspace URL or forward its port to the public internet.

[Back to LeadForge](../README.md)
