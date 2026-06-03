package controller

import (
	"fmt"
	"strings"
	"time"

	"github.com/Hyaxia/blogwatcher/internal/model"
	"github.com/Hyaxia/blogwatcher/internal/rss"
	"github.com/Hyaxia/blogwatcher/internal/storage"
)

type Candidate struct {
	Article model.Article
	Blog    string
	Rating  *model.ArticleRating
}

type RatingListOptions struct {
	BlogName         string
	MissingUserScore bool
	AssistantOnly    bool
	MinDisagreement  *int
}

type BlogNotFoundError struct {
	Name string
}

func (e BlogNotFoundError) Error() string {
	return fmt.Sprintf("Blog '%s' not found", e.Name)
}

type BlogAlreadyExistsError struct {
	Field string
	Value string
}

func (e BlogAlreadyExistsError) Error() string {
	return fmt.Sprintf("Blog with %s '%s' already exists", e.Field, e.Value)
}

type ArticleNotFoundError struct {
	ID int64
}

func (e ArticleNotFoundError) Error() string {
	return fmt.Sprintf("Article %d not found", e.ID)
}

func AddBlog(db *storage.Database, name string, url string, feedURL string, scrapeSelector string) (model.Blog, error) {
	if existing, err := db.GetBlogByName(name); err != nil {
		return model.Blog{}, err
	} else if existing != nil {
		return model.Blog{}, BlogAlreadyExistsError{Field: "name", Value: name}
	}
	if existing, err := db.GetBlogByURL(url); err != nil {
		return model.Blog{}, err
	} else if existing != nil {
		return model.Blog{}, BlogAlreadyExistsError{Field: "URL", Value: url}
	}

	blog := model.Blog{
		Name:           name,
		URL:            url,
		FeedURL:        feedURL,
		ScrapeSelector: scrapeSelector,
	}
	return db.AddBlog(blog)
}

func RemoveBlog(db *storage.Database, name string) error {
	blog, err := db.GetBlogByName(name)
	if err != nil {
		return err
	}
	if blog == nil {
		return BlogNotFoundError{Name: name}
	}
	_, err = db.RemoveBlog(blog.ID)
	return err
}

func GetArticles(db *storage.Database, showAll bool, blogName string, sortByScore bool) ([]model.Article, map[int64]string, error) {
	var blogID *int64
	if blogName != "" {
		blog, err := db.GetBlogByName(blogName)
		if err != nil {
			return nil, nil, err
		}
		if blog == nil {
			return nil, nil, BlogNotFoundError{Name: blogName}
		}
		blogID = &blog.ID
	}

	articles, err := db.ListArticles(!showAll, blogID)
	if sortByScore && err == nil {
		articles, err = db.ListArticlesSortedByScore(!showAll, blogID)
	}
	if err != nil {
		return nil, nil, err
	}
	blogs, err := db.ListBlogs()
	if err != nil {
		return nil, nil, err
	}
	blogNames := make(map[int64]string)
	for _, blog := range blogs {
		blogNames[blog.ID] = blog.Name
	}

	return articles, blogNames, nil
}

func MarkArticleRead(db *storage.Database, articleID int64) (model.Article, error) {
	article, err := db.GetArticle(articleID)
	if err != nil {
		return model.Article{}, err
	}
	if article == nil {
		return model.Article{}, ArticleNotFoundError{ID: articleID}
	}
	if !article.IsRead {
		_, err = db.MarkArticleRead(articleID)
		if err != nil {
			return model.Article{}, err
		}
	}
	return *article, nil
}

func MarkAllArticlesRead(db *storage.Database, blogName string) ([]model.Article, error) {
	var blogID *int64
	if blogName != "" {
		blog, err := db.GetBlogByName(blogName)
		if err != nil {
			return nil, err
		}
		if blog == nil {
			return nil, BlogNotFoundError{Name: blogName}
		}
		blogID = &blog.ID
	}

	articles, err := db.ListArticles(true, blogID)
	if err != nil {
		return nil, err
	}

	for _, article := range articles {
		_, err := db.MarkArticleRead(article.ID)
		if err != nil {
			return nil, err
		}
	}

	return articles, nil
}

func MarkArticleUnread(db *storage.Database, articleID int64) (model.Article, error) {
	article, err := db.GetArticle(articleID)
	if err != nil {
		return model.Article{}, err
	}
	if article == nil {
		return model.Article{}, ArticleNotFoundError{ID: articleID}
	}
	if article.IsRead {
		_, err = db.MarkArticleUnread(articleID)
		if err != nil {
			return model.Article{}, err
		}
	}
	return *article, nil
}

func RateArticle(db *storage.Database, articleID int64, assistantScore *int, userScore *int, assistantNote string, userComment string, category string, tags string) (model.ArticleRating, error) {
	article, err := db.GetArticle(articleID)
	if err != nil {
		return model.ArticleRating{}, err
	}
	if article == nil {
		return model.ArticleRating{}, ArticleNotFoundError{ID: articleID}
	}

	if err := validateScore(assistantScore); err != nil {
		return model.ArticleRating{}, err
	}
	if err := validateScore(userScore); err != nil {
		return model.ArticleRating{}, err
	}

	category = strings.TrimSpace(category)
	if category != "" && !model.IsValidCategory(category) {
		return model.ArticleRating{}, fmt.Errorf("invalid category %q: must be one of %v", category, model.ValidCategories)
	}

	// Preserve existing category/tags when caller passes an empty string
	// (so re-rating without --category does not wipe the classification).
	finalCategory := category
	finalTags := strings.TrimSpace(tags)
	if category == "" || tags == "" {
		existing, _ := db.GetArticleRatingByArticleID(articleID)
		if existing != nil {
			if category == "" {
				finalCategory = existing.Category
			}
			if tags == "" {
				finalTags = existing.Tags
			}
		}
	}

	rating := model.ArticleRating{
		ArticleID:      articleID,
		AssistantScore: assistantScore,
		UserScore:      userScore,
		AssistantNote:  strings.TrimSpace(assistantNote),
		UserComment:    strings.TrimSpace(userComment),
		Category:       finalCategory,
		Tags:           finalTags,
	}
	return db.UpsertArticleRating(rating)
}

func GetArticleWithRating(db *storage.Database, articleID int64) (*model.Article, *model.ArticleRating, error) {
	article, err := db.GetArticle(articleID)
	if err != nil {
		return nil, nil, err
	}
	if article == nil {
		return nil, nil, ArticleNotFoundError{ID: articleID}
	}
	rating, err := db.GetArticleRatingByArticleID(articleID)
	if err != nil {
		return nil, nil, err
	}
	return article, rating, nil
}

func GetNextArticle(db *storage.Database, blogName string, unratedOnly bool, includeRead bool) (*model.Article, string, *model.ArticleRating, error) {
	candidates, err := ListCandidates(db, 1, blogName, unratedOnly, includeRead)
	if err != nil {
		return nil, "", nil, err
	}
	if len(candidates) == 0 {
		return nil, "", nil, nil
	}
	return &candidates[0].Article, candidates[0].Blog, candidates[0].Rating, nil
}

func ListCandidates(db *storage.Database, limit int, blogName string, unratedOnly bool, includeRead bool) ([]Candidate, error) {
	articles, blogNames, err := GetArticles(db, includeRead, blogName, false)
	if err != nil {
		return nil, err
	}
	candidates := make([]Candidate, 0, len(articles))
	for _, article := range articles {
		rating, err := db.GetArticleRatingByArticleID(article.ID)
		if err != nil {
			return nil, err
		}
		// "Unrated" now means: no score yet. A row in article_ratings with
		// only a category (no assistant_score, no user_score) is still
		// unrated and should be picked up by the news-ranker.
		if unratedOnly && rating != nil && (rating.AssistantScore != nil || rating.UserScore != nil) {
			continue
		}
		candidates = append(candidates, Candidate{Article: article, Blog: blogNames[article.BlogID], Rating: rating})
		if limit > 0 && len(candidates) >= limit {
			break
		}
	}
	return candidates, nil
}

func ListRatings(db *storage.Database, options RatingListOptions) ([]model.ArticleRating, map[int64]model.Article, map[int64]string, error) {
	ratings, err := db.ListArticleRatings()
	if err != nil {
		return nil, nil, nil, err
	}
	filtered := make([]model.ArticleRating, 0, len(ratings))
	articlesByID := make(map[int64]model.Article)
	blogNames := make(map[int64]string)
	var filterBlogID *int64
	if options.BlogName != "" {
		blog, err := db.GetBlogByName(options.BlogName)
		if err != nil {
			return nil, nil, nil, err
		}
		if blog == nil {
			return nil, nil, nil, BlogNotFoundError{Name: options.BlogName}
		}
		filterBlogID = &blog.ID
	}
	blogs, err := db.ListBlogs()
	if err != nil {
		return nil, nil, nil, err
	}
	for _, blog := range blogs {
		blogNames[blog.ID] = blog.Name
	}
	for _, rating := range ratings {
		article, err := db.GetArticle(rating.ArticleID)
		if err != nil {
			return nil, nil, nil, err
		}
		if article == nil {
			continue
		}
		if filterBlogID != nil && article.BlogID != *filterBlogID {
			continue
		}
		if options.MissingUserScore && rating.UserScore != nil {
			continue
		}
		if options.AssistantOnly && !isAssistantOnly(rating) {
			continue
		}
		if options.MinDisagreement != nil {
			if rating.AssistantScore == nil || rating.UserScore == nil {
				continue
			}
			delta := *rating.AssistantScore - *rating.UserScore
			if delta < 0 {
				delta = -delta
			}
			if delta < *options.MinDisagreement {
				continue
			}
		}
		articlesByID[article.ID] = *article
		filtered = append(filtered, rating)
	}
	return filtered, articlesByID, blogNames, nil
}

func EnrichMissingSummaries(db *storage.Database, blogName string, limit int) (int, error) {
	var blogID *int64
	blogs, err := blogsForEnrichment(db, blogName)
	if err != nil {
		return 0, err
	}
	if len(blogs) == 1 {
		blogID = &blogs[0].ID
	}
	articles, err := db.ListArticlesMissingSummary(blogID, limit)
	if err != nil {
		return 0, err
	}
	if len(articles) == 0 {
		return 0, nil
	}

	missingByBlog := make(map[int64]map[string]model.Article)
	for _, article := range articles {
		if _, ok := missingByBlog[article.BlogID]; !ok {
			missingByBlog[article.BlogID] = make(map[string]model.Article)
		}
		missingByBlog[article.BlogID][article.URL] = article
	}

	updated := 0
	for _, blog := range blogs {
		missing := missingByBlog[blog.ID]
		if len(missing) == 0 {
			continue
		}
		feedURL := blog.FeedURL
		if feedURL == "" {
			discovered, err := rss.DiscoverFeedURL(blog.URL, 30*time.Second)
			if err == nil && discovered != "" {
				feedURL = discovered
				blog.FeedURL = discovered
				_ = db.UpdateBlog(blog)
			}
		}
		if feedURL == "" {
			continue
		}
		feedArticles, err := rss.ParseFeed(feedURL, 30*time.Second)
		if err != nil {
			continue
		}
		for _, feedArticle := range feedArticles {
			article, ok := missing[feedArticle.URL]
			if !ok || strings.TrimSpace(feedArticle.Summary) == "" {
				continue
			}
			if err := db.UpdateArticleSummary(article.ID, feedArticle.Summary); err != nil {
				return updated, err
			}
			updated++
			delete(missing, feedArticle.URL)
		}
	}

	return updated, nil
}

func blogsForEnrichment(db *storage.Database, blogName string) ([]model.Blog, error) {
	if blogName != "" {
		blog, err := db.GetBlogByName(blogName)
		if err != nil {
			return nil, err
		}
		if blog == nil {
			return nil, BlogNotFoundError{Name: blogName}
		}
		return []model.Blog{*blog}, nil
	}
	return db.ListBlogs()
}

func isAssistantOnly(rating model.ArticleRating) bool {
	return (rating.AssistantScore != nil || strings.TrimSpace(rating.AssistantNote) != "") && rating.UserScore == nil && strings.TrimSpace(rating.UserComment) == ""
}

func validateScore(score *int) error {
	if score == nil {
		return nil
	}
	if *score < 0 || *score > 10 {
		return fmt.Errorf("score must be between 0 and 10")
	}
	return nil
}

func AnnotateArticle(db *storage.Database, articleID int64, annotation string) (*model.Article, error) {
	article, err := db.GetArticle(articleID)
	if err != nil {
		return nil, err
	}
	if article == nil {
		return nil, ArticleNotFoundError{ID: articleID}
	}
	if err := db.UpdateArticleAIAnnotation(articleID, annotation); err != nil {
		return nil, err
	}
	return db.GetArticle(articleID)
}
