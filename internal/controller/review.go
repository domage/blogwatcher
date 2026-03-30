package controller

import (
	"sort"
	"strings"
	"time"

	"github.com/Hyaxia/blogwatcher/internal/model"
	"github.com/Hyaxia/blogwatcher/internal/storage"
)

type RatingReviewItem struct {
	Article      model.Article
	Blog         string
	Rating       model.ArticleRating
	Diff         int
	Processed    bool
	HasAssistant bool
	HasUser      bool
}

type RatingReviewOptions struct {
	BlogName        string
	Limit           int
	OnlyProcessed   bool
	OnlyUnprocessed bool
	SortByDiff      bool
}

func ListRatingReviewItems(db *storage.Database, options RatingReviewOptions) ([]RatingReviewItem, error) {
	ratings, articlesByID, blogNames, err := ListRatings(db, RatingListOptions{BlogName: options.BlogName})
	if err != nil {
		return nil, err
	}

	items := make([]RatingReviewItem, 0, len(ratings))
	for _, rating := range ratings {
		article, ok := articlesByID[rating.ArticleID]
		if !ok {
			continue
		}
		hasAssistant := rating.AssistantScore != nil || strings.TrimSpace(rating.AssistantNote) != ""
		hasUser := rating.UserScore != nil || strings.TrimSpace(rating.UserComment) != ""
		processed := hasAssistant && hasUser
		if options.OnlyProcessed && !processed {
			continue
		}
		if options.OnlyUnprocessed && processed {
			continue
		}
		diff := 0
		if rating.AssistantScore != nil && rating.UserScore != nil {
			diff = *rating.AssistantScore - *rating.UserScore
			if diff < 0 {
				diff = -diff
			}
		}
		items = append(items, RatingReviewItem{
			Article:      article,
			Blog:         blogNames[article.BlogID],
			Rating:       rating,
			Diff:         diff,
			Processed:    processed,
			HasAssistant: hasAssistant,
			HasUser:      hasUser,
		})
	}

	sort.SliceStable(items, func(i, j int) bool {
		if options.SortByDiff {
			if items[i].Diff != items[j].Diff {
				return items[i].Diff > items[j].Diff
			}
		}
		left := articleSortTime(items[i].Article, items[i].Rating)
		right := articleSortTime(items[j].Article, items[j].Rating)
		if !left.Equal(right) {
			return left.After(right)
		}
		return items[i].Article.ID > items[j].Article.ID
	})

	if options.Limit > 0 && len(items) > options.Limit {
		items = items[:options.Limit]
	}
	return items, nil
}

func articleSortTime(article model.Article, rating model.ArticleRating) time.Time {
	if rating.UpdatedAt != nil {
		return *rating.UpdatedAt
	}
	if article.DiscoveredDate != nil {
		return *article.DiscoveredDate
	}
	if article.PublishedDate != nil {
		return *article.PublishedDate
	}
	return time.Time{}
}
