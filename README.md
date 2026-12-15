# input

The evil club's first event, kept as an archive at `/events/input`: tiny evil inputs, 800×400 pixels each, a gallery of them, and the final leaderboard from everyone's votes. Voting is over; nothing new can be submitted.

- **Gallery:** every project in its final order. **Run it** loads the project's live page in an 800×400 frame, only when pressed.
- **Leaderboard:** the final chess-style ratings (everyone started at 1000), with wins, losses and draws.
- **Project pages:** the preview, the description, links to the live page and the repo.
- **Start here:** the old gallery's step-by-step guide as everyone used it on the day, marked as over. The starter downloads as `evil-input.zip` (the same `evil-input/` folder as before), and each file opens as plain text.
- **About:** what input was, its dates and numbers from the import, the top 3, the rules, how the 45 minutes went, how voting worked, and what this archive keeps.
- **Claiming:** a project shows its maker's first name, as the old gallery did, until they join the club with the email they used for input. Then it shows their handle, links to their portfolio, and appears on it. Nobody has to do anything by hand.
- **Hiding:** a project's maker can take it out of the gallery and put it back. Admins can hide any project, and an admin's hiding can only be undone by an admin.

## Quick start

```bash
BASE_PATH=/events/input go run .         # http://localhost:8080/events/input/, empty
go run . import /path/to/gallery.db      # fill it from the old gallery
curl -H 'X-Evil-Handle: you' localhost:8080/events/input/   # as a member, the way Caddy passes it on
```

Without `EVENT_KEY` the archive still shows, but projects can't find their owners; it says so in the log.

## Settings

| setting | default | what |
|---|---|---|
| `EVENT_KEY` | | from site's admin → events, shown once when the event is added. Proves to site that this is the input event |
| `BASE_PATH` | `/events/input` | where Caddy routes it |
| `SITE_HOOK` | `http://site:8080` | where site listens, inside the network |
| `DATA_DIR` | `data` (`/data` in Docker) | `input.db` |
| `PORT` | `8080` | |

## The import

```bash
docker compose cp gallery.db ev-input:/data/gallery.db      # or put it in data/ev-input/
docker compose run --rm ev-input import /data/gallery.db
```

It reads the old `gallery.db` without changing it and keeps:

- each project: title, repo, live page (https only, and only if GitHub Pages ever came up), description or the start of the README, rating, wins, losses, draws;
- the maker's first name, as the gallery showed it;
- a SHA-256 of the maker's email: the same hash auth sends site when someone joins.

It keeps no email, no full name, no votes (who voted for what), no sessions and no login tokens. Projects an admin hid in the old gallery stay hidden. The final places count visible projects that got votes, best rating first. When input ran is worked out from the first submission and the last vote.

Running it again updates the projects and keeps who claimed them and what owners hid. Delete `gallery.db` from the server afterwards: it still has the emails.

## Talking to site

Over the internal network, with `X-Evil-Key: EVENT_KEY`:

| | what |
|---|---|
| `POST /_site/claims` | every 10 minutes: "which of these email hashes are members now?" Site answers only for the hashes sent, so the event learns nothing new. A member who leaves the club goes back to their old first name |
| `POST /_site/report` | the top three, once their makers have joined. Site ignores repeats, and an admin confirms each placing before it shows on a portfolio |
| `GET /_event/entries` | site asks this one: claimed projects, for members' portfolios |

## Safety

- A preview is someone else's page. It loads only when **run it** is pressed, over https, in a frame sandboxed to scripts only: it can't reach this page, the visitor's login, top-level navigation or forms. The page's CSP allows https frames and nothing else extra.
- Project text is rendered escaped; the script only creates elements and sets attributes.
- Hiding and showing are POSTs, refused when they come from another site.

## Files

```
main.go      settings, routes, headers
pages.go     gallery, leaderboard, project pages, hiding
starter.go   start here, about, and the starter files and zip
starter/     the starter exactly as handed out: index.html, README.md, SHIP_CHECKLIST.md
club.go      asking site about owners, reporting placings, entries, the import
store.go     the SQLite schema and every query
templates/   pages, on the kit's layout; _parts.html has the card and the stage
static/      the stage: input.css, input.js
testdata/    the old gallery's schema, for testing the import
```
