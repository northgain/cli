# 2. The brain is Markdown cards in a git repo

Date: 2026-12-15.
Status: accepted.

## Context

pf had a second brain: Haiku wrote a card from every session into a SQLite file on one Mac, searched with BM25.
`docs/dev-cli-review.md` found it full of cards nobody read, with no retention, and impossible to share.
Only two uses earned their keep: looking up the fix for an error, and showing recent cards when an agent restarts.

NorthGain wants one brain for `northgain/cli` and `northgain/monorepo` that future engineers and their agents share.
Search must be fast enough to run on every failed command.

## Decision

The brain is a private git repo, `northgain/brain`, holding one Markdown file per card.
`ng` owns the clone, the sync, the search index and every command; the repo is only data.

- **Cards.** A file with frontmatter `type`, `repos`, `paths`, `created`, `checked` and `score`, then a title and a short body.
  `type` is one of `error-fix`, `gotcha`, `how-to`.
  `repos` is a list of repo names, such as `[cli, monorepo]`.
  There is no session-summary type.
- **No decision cards.** Grilled 2026-12-15: a decision lives in the ADRs of the repo it governs, and a card may link to one.
  A decision card would be a second copy that goes stale when the ADR changes.
  ADRs do not fade; a newer ADR replaces an old one and marks it superseded.
- **Cards fade.** Grilled 2026-12-15: `checked` is the last day someone confirmed the card is still true, and starts as the day it was written.
  A card ranks lower in search as `checked` ages, and a higher score ranks higher.
  The score sets how fast a card fades: a card at 10 lasts about two years unchecked, a card at 1 about 90 days, with the numbers in `config.toml`.
  `ng brain lint --fix` deletes a card that has outlived its time or reached 0; git history is the undo.
- **One folder, a trust score.** Grilled 2026-12-15: there is no inbox and no promotion step.
  Every card lives in `cards/` and carries a `score` from 0 (bad) to 10 (fantastic), starting at 5.
  An agent or a person that used a card runs `ng brain rate <card> up` when it helped and `down` when it did not; each moves the score by one.
  Rating up also sets `checked` to today.
- **Read.** `ng brain search` queries a local full-text index and never touches the network.
  The index is a cache: it records the commit it was built from and is rebuilt when the clone's HEAD differs.
  Ranking is BM25 with boosts for a matching repo, a matching path prefix, the score, and a recent `checked` date.
  A search returns three cards by default.
- **Sync.** Any `ng` command starts a detached fetch and fast-forward when the last one is older than a few minutes.
  A search never waits for it.
- **Write.** `ng brain add` validates the frontmatter, redacts secrets, refuses a near-duplicate by naming the card that already exists, writes to `cards/`, commits, and pushes to `main`, rebasing and retrying when the push is rejected.
- **Curation.** `ng brain rate` and `ng brain forget` are ordinary commits.
  `ng brain lint` flags a card whose `paths` no longer exist and a card close to the end of its time.
- **Rules live in the repos.** When to search and when to write a card is text in each repo's `CLAUDE.md`, not in ng's prompts.
  An agent writes a card only when the cause was not obvious and cost real time.

## Options weighed

- **Cards in git with a local index.** Chosen.
  Reads are local, sharing is `git pull`, a card is reviewed, edited and deleted the way code is, and nothing is hosted.
- **libSQL embedded replicas (Turso).** Local reads and shared writes in seconds, but a hosted service with its own auth, and cards cannot be read or reviewed as text.
- **Hosted Postgres with pgvector behind an MCP server.** The best recall for a query worded unlike the card, but every search pays a network round trip and it is a service to run.
- **No brain.** ADRs, `CLAUDE.md` and skills per repo.
  Nothing to build, but everything loads into every session and nothing spans both repos.

## Consequences

- Cards go straight to `main` with no pull request, because a pull request per card would stop anyone writing them.
  The score and the fade do the reviewing.
- A new card never conflicts, because it is a new file.
  A rating edits an existing file, so two machines can rate the same card at once.
  A rejected push is not merged: ng takes the newest copy and applies its own change of one again.
- Agents can rate every card up.
  The rule in each repo's `CLAUDE.md` is to rate up only when the card's fix was applied and worked.
- Search covers cards only.
  Indexing each repo's `docs/` needs its own answers (which folders, which branch, no score, no fade) and is a later feature.
- Search is by keyword, so a card worded very differently from the query is missed.
  A second local index of embeddings over the same files can be added without changing the cards.
- An agent container needs read access to the brain repo, and write access to add a card.
  It already holds the user's `gh auth` token, so no new secret is needed.
- Redaction in `ng brain add` must cover the values in the app's own env file, the gap the review found in pf.
- The index needs a full-text engine.
  The module that provides it gets its own ADR when the slice that adds it is built.
