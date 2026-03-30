package controller

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/Hyaxia/blogwatcher/internal/model"
	"github.com/Hyaxia/blogwatcher/internal/storage"
)

func TestListRatingReviewItemsSortByDiff(t *testing.T) {
	db, err := storage.OpenDatabase(filepath.Join(t.TempDir(), "blogwatcher.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer db.Close()

	blog, err := db.AddBlog(model.Blog{Name: "Test", URL: "https://example.com"})
	if err != nil {
		t.Fatalf("add blog: %v", err)
	}
	now := time.Now().UTC()
	for _, article := range []model.Article{
		{BlogID: blog.ID, Title: "A", URL: "https://example.com/a", Summary: "a", DiscoveredDate: &now},
		{BlogID: blog.ID, Title: "B", URL: "https://example.com/b", Summary: "b", DiscoveredDate: &now},
		{BlogID: blog.ID, Title: "C", URL: "https://example.com/c", Summary: "c", DiscoveredDate: &now},
	} {
		if _, err := db.AddArticle(article); err != nil {
			t.Fatalf("add article: %v", err)
		}
	}

	assistant := 8
	userLow := 2
	userNear := 7
	if _, err := db.UpsertArticleRating(model.ArticleRating{ArticleID: 1, AssistantScore: &assistant, UserScore: &userLow}); err != nil {
		t.Fatalf("rate article 1: %v", err)
	}
	if _, err := db.UpsertArticleRating(model.ArticleRating{ArticleID: 2, AssistantScore: &assistant, UserScore: &userNear}); err != nil {
		t.Fatalf("rate article 2: %v", err)
	}
	if _, err := db.UpsertArticleRating(model.ArticleRating{ArticleID: 3, AssistantScore: &assistant}); err != nil {
		t.Fatalf("rate article 3: %v", err)
	}

	items, err := ListRatingReviewItems(db, RatingReviewOptions{SortByDiff: true})
	if err != nil {
		t.Fatalf("list review items: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 items, got %d", len(items))
	}
	if items[0].Article.ID != 1 || items[0].Diff != 6 {
		t.Fatalf("expected article 1 first with diff 6, got id=%d diff=%d", items[0].Article.ID, items[0].Diff)
	}
	if items[1].Article.ID != 2 || items[1].Diff != 1 {
		t.Fatalf("expected article 2 second with diff 1, got id=%d diff=%d", items[1].Article.ID, items[1].Diff)
	}
	if items[2].Article.ID != 3 || items[2].Diff != 0 {
		t.Fatalf("expected article 3 last with diff 0, got id=%d diff=%d", items[2].Article.ID, items[2].Diff)
	}

	processed, err := ListRatingReviewItems(db, RatingReviewOptions{OnlyProcessed: true})
	if err != nil {
		t.Fatalf("list processed: %v", err)
	}
	if len(processed) != 2 {
		t.Fatalf("expected 2 processed items, got %d", len(processed))
	}

	unprocessed, err := ListRatingReviewItems(db, RatingReviewOptions{OnlyUnprocessed: true})
	if err != nil {
		t.Fatalf("list unprocessed: %v", err)
	}
	if len(unprocessed) != 1 || unprocessed[0].Article.ID != 3 {
		t.Fatalf("expected only article 3 unprocessed, got %+v", unprocessed)
	}
}
