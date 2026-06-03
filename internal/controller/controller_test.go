package controller

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/Hyaxia/blogwatcher/internal/model"
	"github.com/Hyaxia/blogwatcher/internal/storage"
)

func TestAddBlogAndRemoveBlog(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	blog, err := AddBlog(db, "Test", "https://example.com", "", "")
	if err != nil {
		t.Fatalf("add blog: %v", err)
	}

	if _, err := AddBlog(db, "Test", "https://other.com", "", ""); err == nil {
		t.Fatalf("expected duplicate name error")
	}

	if _, err := AddBlog(db, "Other", "https://example.com", "", ""); err == nil {
		t.Fatalf("expected duplicate url error")
	}

	if err := RemoveBlog(db, blog.Name); err != nil {
		t.Fatalf("remove blog: %v", err)
	}
}

func TestArticleReadUnread(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	blog, err := AddBlog(db, "Test", "https://example.com", "", "")
	if err != nil {
		t.Fatalf("add blog: %v", err)
	}
	article, err := db.AddArticle(model.Article{BlogID: blog.ID, Title: "Title", URL: "https://example.com/1"})
	if err != nil {
		t.Fatalf("add article: %v", err)
	}

	read, err := MarkArticleRead(db, article.ID)
	if err != nil {
		t.Fatalf("mark read: %v", err)
	}
	if read.IsRead {
		t.Fatalf("expected original state unread")
	}

	unread, err := MarkArticleUnread(db, article.ID)
	if err != nil {
		t.Fatalf("mark unread: %v", err)
	}
	if !unread.IsRead {
		t.Fatalf("expected original state read")
	}
}

func TestGetArticlesFilters(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	blog, err := AddBlog(db, "Test", "https://example.com", "", "")
	if err != nil {
		t.Fatalf("add blog: %v", err)
	}
	_, err = db.AddArticle(model.Article{BlogID: blog.ID, Title: "Title", URL: "https://example.com/1"})
	if err != nil {
		t.Fatalf("add article: %v", err)
	}

	articles, blogNames, err := GetArticles(db, false, "", false)
	if err != nil {
		t.Fatalf("get articles: %v", err)
	}
	if len(articles) != 1 {
		t.Fatalf("expected article")
	}
	if blogNames[blog.ID] != blog.Name {
		t.Fatalf("expected blog name")
	}

	if _, _, err := GetArticles(db, false, "Missing", false); err == nil {
		t.Fatalf("expected blog not found error")
	}
}

func openTestDB(t *testing.T) *storage.Database {
	t.Helper()
	path := filepath.Join(t.TempDir(), "blogwatcher.db")
	db, err := storage.OpenDatabase(path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	return db
}

func TestListCandidatesAndRatingFilters(t *testing.T) {
	db := openTestDB(t)
	defer db.Close()

	blog, err := AddBlog(db, "Test", "https://example.com", "", "")
	if err != nil {
		t.Fatalf("add blog: %v", err)
	}
	older := time.Date(2024, 1, 1, 10, 0, 0, 0, time.UTC)
	newer := time.Date(2024, 1, 1, 11, 0, 0, 0, time.UTC)
	a1, _ := db.AddArticle(model.Article{BlogID: blog.ID, Title: "Older", URL: "https://example.com/1", DiscoveredDate: &older})
	a2, _ := db.AddArticle(model.Article{BlogID: blog.ID, Title: "Newer", URL: "https://example.com/2", DiscoveredDate: &newer})
	if _, err := RateArticle(db, a2.ID, intPtr(8), nil, "good", "", "", ""); err != nil {
		t.Fatalf("rate article 2: %v", err)
	}
	if _, err := RateArticle(db, a1.ID, intPtr(2), intPtr(8), "", "", "", ""); err != nil {
		t.Fatalf("rate article 1: %v", err)
	}

	candidates, err := ListCandidates(db, 10, "", true, true)
	if err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	if len(candidates) != 0 {
		t.Fatalf("expected no unrated candidates, got %d", len(candidates))
	}

	allCandidates, err := ListCandidates(db, 1, "", false, true)
	if err != nil {
		t.Fatalf("list all candidates: %v", err)
	}
	if len(allCandidates) != 1 || allCandidates[0].Article.ID != a2.ID {
		t.Fatalf("expected newest candidate first, got %+v", allCandidates)
	}

	missingUser, _, _, err := ListRatings(db, RatingListOptions{MissingUserScore: true})
	if err != nil {
		t.Fatalf("list ratings missing user: %v", err)
	}
	if len(missingUser) != 1 || missingUser[0].ArticleID != a2.ID {
		t.Fatalf("expected only assistant-only rating, got %+v", missingUser)
	}

	assistantOnly, _, _, err := ListRatings(db, RatingListOptions{AssistantOnly: true})
	if err != nil {
		t.Fatalf("list ratings assistant only: %v", err)
	}
	if len(assistantOnly) != 1 || assistantOnly[0].ArticleID != a2.ID {
		t.Fatalf("expected assistant-only rating, got %+v", assistantOnly)
	}

	minDelta := 5
	disagreements, _, _, err := ListRatings(db, RatingListOptions{MinDisagreement: &minDelta})
	if err != nil {
		t.Fatalf("list ratings disagreement: %v", err)
	}
	if len(disagreements) != 1 || disagreements[0].ArticleID != a1.ID {
		t.Fatalf("expected only disagreement rating, got %+v", disagreements)
	}
}

func TestEnrichMissingSummaries(t *testing.T) {
	feed := `<?xml version="1.0" encoding="UTF-8" ?>
<rss version="2.0"><channel><title>Example Feed</title>
<item><title>One</title><link>https://example.com/1</link><description>summary one</description></item>
<item><title>Two</title><link>https://example.com/2</link><description>summary two</description></item>
</channel></rss>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(feed))
	}))
	defer server.Close()

	db := openTestDB(t)
	defer db.Close()

	blog, err := AddBlog(db, "Test", "https://example.com", server.URL, "")
	if err != nil {
		t.Fatalf("add blog: %v", err)
	}
	a1, _ := db.AddArticle(model.Article{BlogID: blog.ID, Title: "One", URL: "https://example.com/1"})
	_, _ = db.AddArticle(model.Article{BlogID: blog.ID, Title: "Has summary", URL: "https://example.com/3", Summary: "keep"})

	updated, err := EnrichMissingSummaries(db, "", 0)
	if err != nil {
		t.Fatalf("enrich summaries: %v", err)
	}
	if updated != 1 {
		t.Fatalf("expected 1 updated summary, got %d", updated)
	}
	fetched, err := db.GetArticle(a1.ID)
	if err != nil {
		t.Fatalf("get article: %v", err)
	}
	if fetched == nil || fetched.Summary != "summary one" {
		t.Fatalf("expected summary backfill, got %+v", fetched)
	}
}

func intPtr(value int) *int { return &value }
