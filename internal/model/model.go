package model

import "time"

type Blog struct {
	ID             int64
	Name           string
	URL            string
	FeedURL        string
	ScrapeSelector string
	LastScanned    *time.Time
}

type Article struct {
	ID             int64
	BlogID         int64
	Title          string
	URL            string
	Summary        string
	AIAnnotation   string
	PublishedDate  *time.Time
	DiscoveredDate *time.Time
	IsRead         bool
}

type ArticleRating struct {
	ID             int64     `json:"id"`
	ArticleID      int64     `json:"article_id"`
	AssistantScore *int      `json:"assistant_score,omitempty"`
	UserScore      *int      `json:"user_score,omitempty"`
	AssistantNote  string    `json:"assistant_note,omitempty"`
	UserComment    string    `json:"user_comment,omitempty"`
	Category       string    `json:"category,omitempty"`
	Tags           string    `json:"tags,omitempty"`
	CreatedAt      *time.Time `json:"created_at,omitempty"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
}

// Canonical news categories. Keep in sync with the news-ranker prompt and
// the Telegram digest button set. Use ValidateCategory() before persisting.
var ValidCategories = []string{
	"cloud-infra",
	"ai-coding",
	"llms",
	"edge-embedded",
	"security",
	"database",
	"product-management",
	"games",
	"design",
	"science",
	"non-it-news",
}

// CategoryEmoji maps each canonical category to a short glyph used in
// Telegram digests and the inline keyboard.
var CategoryEmoji = map[string]string{
	"cloud-infra":       "☁️",
	"ai-coding":         "🛠",
	"llms":              "🧠",
	"edge-embedded":     "🔌",
	"security":          "🔒",
	"database":          "🗄",
	"product-management": "📦",
	"games":             "🎮",
	"design":            "🎨",
	"science":           "🔬",
	"non-it-news":       "📰",
}

// CategoryLabel maps each canonical category to a human-readable label
// (Russian is the default digest language).
var CategoryLabel = map[string]string{
	"cloud-infra":       "Cloud / инфра",
	"ai-coding":         "AI-coding",
	"llms":              "LLM / агенты",
	"edge-embedded":     "Edge / embedded",
	"security":          "Security",
	"database":          "Database",
	"product-management": "Product / mgmt",
	"games":             "Игры / геймдев",
	"design":            "Design / UI",
	"science":           "Наука",
	"non-it-news":       "Non-IT новости",
}

// IsValidCategory reports whether name is one of the canonical
// canonical category slugs.
func IsValidCategory(name string) bool {
	for _, c := range ValidCategories {
		if c == name {
			return true
		}
	}
	return false
}
