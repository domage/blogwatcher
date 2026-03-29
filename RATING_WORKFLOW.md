# Rating Workflow

## Goal

Extend `blogwatcher` into a deterministic article review and rating system where:
- `blogwatcher` remains the source of truth for feeds, articles, and storage
- the assistant participates as a scorer
- the human provides corrective ratings over time
- article facts are always retrieved from storage, not reconstructed from conversation

## Design Principles

1. **Deterministic facts, probabilistic judgment**
   - Titles, URLs, summaries, article IDs, and rating state must come from the DB/CLI.
   - The assistant may generate scores and rationale, but must not invent metadata.

2. **Assistant in the loop**
   - First stage is not full automation.
   - The assistant scores a selected subset of new/unrated articles on request.
   - Those scores are stored in the DB as assistant ratings.

3. **Human remains ground truth**
   - User ratings and comments are the authoritative preference signal.
   - Assistant ratings are useful priors, not truth.

4. **Storage-first architecture**
   - If an item is reviewed, the review should be written to the database.
   - If an item is presented, it should be loaded deterministically from the database.

## Implemented So Far

### Storage
- `articles.summary` column added
- `article_ratings` table added with:
  - `article_id`
  - `assistant_score`
  - `user_score`
  - `assistant_note`
  - `user_comment`
  - timestamps

### CLI Commands
- `articles --json`
- `show <article_id> --json`
- `next --json`
- `rate <article_id> ...`
- `ratings --json`

## First-Stage Workflow

1. Scan feeds:
   - `blogwatcher scan`
2. Select unrated/new candidates deterministically
3. Assistant reads title + URL + summary from CLI/DB
4. Assistant stores:
   - `assistant_score`
   - `assistant_note`
5. Human later stores:
   - `user_score`
   - `user_comment`
6. Future preference model is derived from accumulated rating history

## Near-Term Planned Improvements

1. `candidates --limit N --blog X --json`
   - deterministic batch retrieval for assistant pre-rating

2. Summary refresh/backfill
   - populate summaries for articles that were ingested before summary storage existed

3. Rating review filters
   - missing user score
   - disagreement thresholds
   - assistant-only items

4. Stats/profile support
   - agreement/disagreement metrics
   - queue counts
   - crude learned-signal summaries

## Notes for Future Web UI

The intended future web app should be a thin layer over the same SQLite-backed model.
It should not duplicate business logic unnecessarily.

Suggested UI areas:
- inbox/unrated queue
- single article review page
- rating history
- disagreement review
- profile / learned preference summary

## Non-Goals (for now)

- No opaque ML model yet
- No freeform assistant-driven sequencing
- No chat-only workflow that bypasses database-backed item retrieval

