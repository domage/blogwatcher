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
	ID             int64
	ArticleID      int64
	AssistantScore *int
	UserScore      *int
	AssistantNote  string
	UserComment    string
	CreatedAt      *time.Time
	UpdatedAt      *time.Time
}
