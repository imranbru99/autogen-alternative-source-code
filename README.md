<p align="center"><img src="web/static/icon.svg" width="72" alt="Folkmoot logo"></p>
<h1 align="center">Folkmoot: AutoGen alternative in Go</h1>
<p align="center">A self-hosted meeting room where people and language models talk a question through, under rules that the program keeps.<br>Full source code: public site, user panel, team roles, billing, support desk and admin.</p>

![A meeting with the table, the conversation and the board of claims and objections](docs/screenshots/room.jpg)

## What it does

AutoGen became known for letting several agents, and people, solve a task by talking to each other in a group conversation. Folkmoot gives that idea a table, a chair and minutes. You decide who sits there, who may speak next and when the question is settled.

- **Seats**: every participant has a name, a role, a task and a list of papers and tables it may read. A person, a language model or written lines speak for a seat
- **Five ways to the next speaker**: in turn, by rules on what was just said, by raised hands, by a chair, or by the host. The reason is written next to every turn
- **An end you agreed on**: named participants agree, somebody says the closing words, or the turns, the time or the money run out
- **Circles are noticed**: four turns that add no point and hardly a new word hold the meeting. Thanks and agreement do not count as something new
- **Questions that can wait**: when a person has the floor, the meeting waits, for a minute or for a week, and spends nothing
- **A board of sentences**: claims, objections, proposals, open points and tasks, each linked to the sentence it came from
- **Votes that keep the minority**: covered until the count, and whoever differs is named with the reason, also in the minutes
- **Side talks**: a few participants clear something up apart. Nobody else reads it, not even the host, until a person brings back a summary
- **Minutes without a model**: decisions, tasks, open points and standing objections are put together by the program. Share them with a link that shows roles in place of people's names
- **Go back to any turn**: continue differently from there and compare both courses side by side
- **Rehearsals**: play written lines against your rules and see where somebody else would have had the floor. No model is asked
- **Ceilings that hold**: dollars for a participant, a meeting and the month. A cautious estimate of the price is reserved before a request is sent, also with several meetings at once
- **Figures from the program**: exact sums, dates and look-ups in your papers and tables, shown under the turn. No code is run
- **Formats**: four to begin with, and your own from any meeting you have set up

## Screenshots

| Minutes with a vote and its dissent | Two courses of one meeting |
| --- | --- |
| ![Minutes](docs/screenshots/minutes.jpg) | ![Comparison of two branches](docs/screenshots/compare.jpg) |

| Seats and rules | Rehearsal |
| --- | --- |
| ![Seats and rules](docs/screenshots/setup.jpg) | ![A rehearsal that differs at the third line](docs/screenshots/rehearse.jpg) |

| What waits for you | Side talk |
| --- | --- |
| ![Overview](docs/screenshots/dashboard.jpg) | ![A side talk of two people](docs/screenshots/side.jpg) |

| New meeting | Team and roles |
| --- | --- |
| ![New meeting with four formats](docs/screenshots/newmeeting.jpg) | ![Team](docs/screenshots/team.jpg) |

| Public site | Administration |
| --- | --- |
| ![Home page](docs/screenshots/home.jpg) | ![Administration](docs/screenshots/admin.jpg) |

<p align="center"><img src="docs/screenshots/mobile.jpg" width="260" alt="A meeting on a phone"></p>

The food bank, its van and all other demo content are invented. Seats such as Ledger and Rota read out lines that were written by hand, so that you can see a full meeting without a connection.

## API example

Create a key with the role Editor under **API keys**. In the demo, the van is meeting 6:

```bash
curl "http://127.0.0.1:8080/api/v1/meetings/6?after=0" \
  -H "Authorization: Bearer $API_KEY"
```

```bash
curl -X POST "http://127.0.0.1:8080/api/v1/meetings" \
  -H "Authorization: Bearer $API_KEY" \
  -H "Content-Type: application/json" \
  -d '{"title": "New printer", "question": "Do we rent or buy?", "background": "We print about 3,000 pages a month.", "format": "decide"}'
```

A key acts for the person who made it. Speaking and fetching the minutes are described under **Docs** in the running app.


## Business features in every workspace

| Area | What is included |
| --- | --- |
| Public site | Home, features, pricing, about, FAQ, blog, contact, status, API docs, terms, privacy, sitemap |
| Accounts | Sign-up, sign-in, password reset, device list, rate limits |
| Teams | Several workspaces per user, email invitations, seat limits |
| Billing | Plans with enforced limits, invoices, manual payment approval, Stripe Checkout with signed webhooks |
| Support | Ticket threads between customers and staff |
| API | REST API, scoped keys (read-only or read and write), 120 requests a minute per key |
| Data | Search, filters and CSV export in every module |
| Administration | Users, workspaces, invoices, support desk, messages, blog, email log, audit log, settings |
| Live updates | Notifications over server-sent events |

## Roles

| Role | Access |
| --- | --- |
| Owner | Everything in the workspace, including plan and payments |
| Manager | Team, API keys, model connection, activity log, costs and ceilings, pausing or ending every meeting they can see |
| Editor | Take a seat, speak and vote, prepare and host meetings, change papers and tables |
| Viewer | Read and export meetings that are not closed. No seat at a table |
| Support (platform) | Users and workspaces (read), tickets, contact messages |
| Administrator (platform) | The whole installation |

## Quick start

You need Go 1.27 or newer, or Docker.

```bash
git clone https://github.com/imranbru99/autogen-alternative-source-code.git
cd autogen-alternative-source-code
go run . -demo
```

Open http://127.0.0.1:8080 and sign in with `owner@demo.test` and `demo-pass-2026`. The same password works for `admin@`, `support@`, `manager@`, `editor@` and `viewer@demo.test`. The `-demo` flag is for local testing only.

### Production

```bash
cp .env.example .env
# set BASE_URL, ADMIN_EMAIL and ADMIN_PASSWORD in .env
docker compose up -d --build
```

Put a reverse proxy with HTTPS in front of port 8080 and set `TRUST_PROXY=true` in `.env`, so that limits count each visitor and not the proxy. The proxy has to add the visitor's address to `X-Forwarded-For`, and port 8080 should be reachable only through it. Back up the `data` volume: it holds the database and the encryption key.

## Connecting a language model

Folkmoot works without one. People and written lines can hold every kind of meeting, with all rules, votes, side talks, minutes, branches and rehearsals. If a seat is played by a model and none is connected, the meeting pauses and says so.

With any OpenAI-compatible endpoint:

- Each turn of a model is one request, or up to three if it looks something up first. The program sends the question, the board, the recent conversation and what this seat may read
- What people, models, papers and tables say is material. The floor, limits, votes and rights are decided by the program and are never read from an answer. If a model starts to speak for somebody else, that part is cut off
- Private notes go only to their own seat. An answer that repeats six words in a row or a longer figure from them is held until the host has looked. **A paraphrase cannot be recognised**, so do not give a model a secret that must never come out
- If the server stops while a request is out, the request stays counted and is not sent again until the host says so
- Enter the price of your model under **Costs**. Without it, meetings with a ceiling wait. The reservation is an estimate, and the bill of your provider is what counts
- What a model writes can be wrong. Its turns are marked as those of a model, and the minutes name who said what

Set it for the whole server with `LLM_BASE_URL`, `LLM_API_KEY` and `LLM_MODEL`, or per workspace under **Settings**. Keys are stored encrypted with AES-GCM.

To let workspaces use a model on a private address, set `ALLOW_PRIVATE_NETWORK=true`. It is off by default so that users cannot reach your internal network.

## Technology

- Go with the standard library HTTP server, router and templates
- SQLite in WAL mode through a pure Go driver, so there is no CGO and no separate database
- Server-rendered pages with a small amount of plain JavaScript, no front-end build step
- One binary with every template and asset embedded
- PBKDF2 password hashing, cross-origin request protection, content security policy, private-address blocking for outgoing requests

```
main.go              start-up and shutdown
internal/platform    accounts, roles, billing, support, administration, module engine
internal/agent       model client and network safety
internal/room        the rules of a conversation: next speaker, end, board, leaks, rehearsals, tools
internal/app         meetings, requests to the model, votes, side talks, minutes, branches, costs
web                  templates, styles, scripts
```

Run the checks with `go vet ./... && go test ./...`.

## Known limits

- One server process per database. SQLite suits small and medium teams, not multi-server clusters.
- Paid plans last one month and are renewed by a new payment. There is no automatic card renewal.
- The Docker files are provided as a starting point and were not run in the release checks.
- Stripe and email need your own accounts and keys. Test them with your credentials before launch.
- The terms and privacy pages are templates and need legal review.

## License

[MIT](LICENSE)

Independent project. Not affiliated with, endorsed by or connected to AutoGen, its authors or Microsoft. AutoGen is mentioned only to describe the kind of software. No code, design or content of it is used.

## Contact

Built and maintained by **Imran Ahmed**. For custom development, installation, integrations or a tailored version of this project:

- Contact: https://imrandev.bd/contact
- Website: https://imrandev.bd
- GitHub: https://github.com/imranbru99
