# BlogWatcher

A Go CLI tool to track blog articles, detect new posts, and manage read/unread status. Supports both RSS/Atom feeds and HTML scraping as fallback.

## Features

-   **Dual Source Support** - Tries RSS feeds first, falls back to HTML scraping
-   **Automatic Feed Discovery** - Detects RSS/Atom URLs from blog homepages
-   **Read/Unread Management** - Track which articles you've read
-   **Blog Filtering** - View articles from specific blogs
-   **Duplicate Prevention** - Never tracks the same article twice
-   **Deterministic Review Queue** - Pull exact DB-backed candidate batches for assistant/human rating loops
-   **Stored Ratings** - Save assistant and user scores/notes per article
-   **Summary Backfill** - Rehydrate missing summaries for older articles from feed sources when still available
-   **Colored CLI Output** - User-friendly terminal interface

## Installation

```bash
# Homebrew (Linux)
brew install Hyaxia/tap/blogwatcher

# Install the CLI
go install github.com/Hyaxia/blogwatcher/cmd/blogwatcher@latest

# Or build locally
go build ./cmd/blogwatcher
go build ./cmd/blogwatcher-bot
```

## Telegram bot (donews_bot)

Minimal Telegram bot UI over the existing blogwatcher database.

Features in v1:
- `/start` / `/menu`
- `📰 Что нового`
- `➡️ Следующие 10` (also marks the previous shown batch as read)
- `✅ Отметить текущие как прочитанные`
- inline buttons for `Mark all as read` and `Next`

Run:

```bash
go run ./cmd/blogwatcher-bot
```

By default the bot loads its Telegram token from Bitwarden Secrets Manager secret:
- `c2fa64fa-65bc-4f03-b40d-b42000b1d176`

Optional override:

```bash
export BLOGWATCHER_TELEGRAM_TOKEN="<BotFather token>"
go run ./cmd/blogwatcher-bot
```

Notes:
- Uses the same default SQLite DB as `blogwatcher` (`~/.blogwatcher/blogwatcher.db`)
- Reuses current ratings/read state infrastructure
- Audio digest is intentionally not included yet

Windows and Linux binaries are also available on the GitHub Releases page.

## Usage

### Adding Blogs

```bash
# Add a blog (auto-discovers RSS feed)
blogwatcher add "My Favorite Blog" https://example.com/blog

# Add with explicit feed URL
blogwatcher add "Tech Blog" https://techblog.com --feed-url https://techblog.com/rss.xml

# Add with HTML scraping selector (for blogs without feeds)
blogwatcher add "No-RSS Blog" https://norss.com --scrape-selector "article h2 a"
```

### Managing Blogs

```bash
# List all tracked blogs
blogwatcher blogs

# Remove a blog (and all its articles)
blogwatcher remove "My Favorite Blog"

# Remove without confirmation
blogwatcher remove "My Favorite Blog" -y
```

### Scanning for New Articles

```bash
# Scan all blogs for new articles
blogwatcher scan

# Scan a specific blog
blogwatcher scan "Tech Blog"
```

### Viewing Articles

```bash
# List unread articles
blogwatcher articles

# List all articles (including read)
blogwatcher articles --all

# List articles from a specific blog
blogwatcher articles --blog "Tech Blog"

# Show one article with stored rating metadata
blogwatcher show 42 --json

# Deterministic review queue for assistant scoring
blogwatcher next --json
blogwatcher candidates --limit 20 --unrated-only --json
blogwatcher candidates --blog "Tech Blog" --include-read
```

### Rating Workflow

```bash
# Store assistant rating/note
blogwatcher rate 42 --assistant-score 7 --assistant-note "Broadly relevant"

# Later store human correction
blogwatcher rate 42 --assistant-score 7 --user-score 4 --user-comment "Too generic"

# Review ratings missing user feedback
blogwatcher ratings --missing-user-score

# Review assistant-only items
blogwatcher ratings --assistant-only --json

# Review bigger disagreements
blogwatcher ratings --min-disagreement 3
```

### Summary Backfill

```bash
# Populate missing summaries for older articles when their feed still exposes descriptions
blogwatcher enrich

# Limit/scope the backfill
blogwatcher enrich --blog "Tech Blog" --limit 50
```

### Managing Read Status

```bash
# Mark an article as read (use article ID from articles list)
blogwatcher read 42

# Mark an article as unread
blogwatcher unread 42

# Mark all unread articles as read
blogwatcher read-all

# Mark all unread articles as read for a blog (skip prompt)
blogwatcher read-all --blog "Tech Blog" --yes
```

## How It Works

### Scanning Process

1. For each tracked blog, BlogWatcher first attempts to parse the RSS/Atom feed
2. If no feed URL is configured, it tries to auto-discover one from the blog homepage
3. If RSS parsing fails and a `scrape_selector` is configured, it falls back to HTML scraping
4. New articles are saved to the database as unread
5. Already-tracked articles are skipped

### Feed Auto-Discovery

BlogWatcher searches for feeds in two ways:

-   Looking for `<link rel="alternate">` tags with RSS/Atom types
-   Checking common feed paths: `/feed`, `/rss`, `/feed.xml`, `/atom.xml`, etc.

### HTML Scraping

When RSS isn't available, provide a CSS selector that matches article links:

```bash
# Example selectors
--scrape-selector "article h2 a"      # Links inside article h2 tags
--scrape-selector ".post-title a"     # Links with post-title class
--scrape-selector "#blog-posts a"     # Links inside blog-posts ID
```

## Deployment (systemd timer)

On the OpenClaw server, feed scanning runs as a systemd user timer (no agent, no tokens):

```bash
# Build and install binary
go build -o ~/.local/bin/blogwatcher ./cmd/blogwatcher

# Timer unit: ~/.config/systemd/user/blogwatcher-scan.timer (every 15 min)
# Service unit: ~/.config/systemd/user/blogwatcher-scan.service

# After code changes, rebuild:
go build -o ~/.local/bin/blogwatcher ./cmd/blogwatcher

# Check logs:
journalctl --user -u blogwatcher-scan
```

## Database

BlogWatcher stores data in SQLite at `~/.blogwatcher/blogwatcher.db`:

-   **blogs** - Tracked blogs (name, URL, feed URL, scrape selector)
-   **articles** - Discovered articles (title, URL, dates, read status)
-   **article_ratings** - Assistant/user scores, notes, and timestamps tied to article IDs

## Development

### Requirements

-   Go 1.24+

### Running Tests

```bash
# Run all tests
go test ./...
```

### Publishing

in addition to publishing to main a new tag should be published so homebrew will get the updated version:
```
  git tag vX.Y.Z
  git push origin vX.Y.Z
```

## License

MIT
