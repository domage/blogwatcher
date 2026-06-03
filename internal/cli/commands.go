package cli

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/fatih/color"
	"github.com/spf13/cobra"

	"github.com/Hyaxia/blogwatcher/internal/controller"
	"github.com/Hyaxia/blogwatcher/internal/model"
	"github.com/Hyaxia/blogwatcher/internal/scanner"
	"github.com/Hyaxia/blogwatcher/internal/storage"
)

func newAddCommand() *cobra.Command {
	var feedURL string
	var scrapeSelector string

	cmd := &cobra.Command{
		Use:   "add <name> <url>",
		Short: "Add a new blog to track.",
		Args:  cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			url := args[1]
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()
			_, err = controller.AddBlog(db, name, url, feedURL, scrapeSelector)
			if err != nil {
				printError(err)
				return markError(err)
			}
			color.New(color.FgGreen).Printf("Added blog '%s'\n", name)
			return nil
		},
	}
	cmd.Flags().StringVar(&feedURL, "feed-url", "", "RSS/Atom feed URL (auto-discovered if not provided)")
	cmd.Flags().StringVar(&scrapeSelector, "scrape-selector", "", "CSS selector for HTML scraping fallback")
	return cmd
}

func newRemoveCommand() *cobra.Command {
	var yes bool
	cmd := &cobra.Command{
		Use:   "remove <name>",
		Short: "Remove a blog from tracking.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			if !yes {
				confirmed, err := confirm(fmt.Sprintf("Remove blog '%s' and all its articles?", name))
				if err != nil {
					return err
				}
				if !confirmed {
					return nil
				}
			}
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()
			if err := controller.RemoveBlog(db, name); err != nil {
				printError(err)
				return markError(err)
			}
			color.New(color.FgGreen).Printf("Removed blog '%s'\n", name)
			return nil
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	return cmd
}

func newBlogsCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "blogs",
		Short: "List all tracked blogs.",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()
			blogs, err := db.ListBlogs()
			if err != nil {
				return err
			}
			if len(blogs) == 0 {
				fmt.Println("No blogs tracked yet. Use 'blogwatcher add' to add one.")
				return nil
			}
			color.New(color.FgCyan, color.Bold).Printf("Tracked blogs (%d):\n\n", len(blogs))
			for _, blog := range blogs {
				color.New(color.FgWhite, color.Bold).Printf("  %s\n", blog.Name)
				fmt.Printf("    URL: %s\n", blog.URL)
				if blog.FeedURL != "" {
					fmt.Printf("    Feed: %s\n", blog.FeedURL)
				}
				if blog.ScrapeSelector != "" {
					fmt.Printf("    Selector: %s\n", blog.ScrapeSelector)
				}
				if blog.LastScanned != nil {
					fmt.Printf("    Last scanned: %s\n", blog.LastScanned.Format("2006-01-02 15:04"))
				}
				fmt.Println()
			}
			return nil
		},
	}
	return cmd
}

func newScanCommand() *cobra.Command {
	var silent bool
	var workers int

	cmd := &cobra.Command{
		Use:   "scan [blog_name]",
		Short: "Scan blogs for new articles.",
		Args:  cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			if len(args) == 1 {
				result, err := scanner.ScanBlogByName(db, args[0])
				if err != nil {
					return err
				}
				if result == nil {
					err := fmt.Errorf("Blog '%s' not found", args[0])
					printError(err)
					return markError(err)
				}
				if !silent {
					printScanResult(*result)
				}
			} else {
				blogs, err := db.ListBlogs()
				if err != nil {
					return err
				}
				if len(blogs) == 0 {
					fmt.Println("No blogs tracked yet. Use 'blogwatcher add' to add one.")
					return nil
				}
				if !silent {
					color.New(color.FgCyan).Printf("Scanning %d blog(s)...\n\n", len(blogs))
				}
				results, err := scanner.ScanAllBlogs(db, workers)
				if err != nil {
					return err
				}
				totalNew := 0
				for _, result := range results {
					if !silent {
						printScanResult(result)
					}
					totalNew += result.NewArticles
				}
				if !silent {
					fmt.Println()
					if totalNew > 0 {
						color.New(color.FgGreen, color.Bold).Printf("Found %d new article(s) total!\n", totalNew)
					} else {
						color.New(color.FgYellow).Println("No new articles found.")
					}
				}
			}

			if silent {
				fmt.Println("scan done")
			}
			return nil
		},
	}
	cmd.Flags().BoolVarP(&silent, "silent", "s", false, "Only output 'scan done' when complete")
	cmd.Flags().IntVarP(&workers, "workers", "w", 8, "Number of concurrent workers when scanning all blogs")
	return cmd
}

func newArticlesCommand() *cobra.Command {
	var showAll bool
	var blogName string
	var asJSON bool
	var sortByScore bool

	cmd := &cobra.Command{
		Use:   "articles",
		Short: "List articles.",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()
			articles, blogNames, err := controller.GetArticles(db, showAll, blogName, sortByScore)
			if err != nil {
				printError(err)
				return markError(err)
			}
			if asJSON {
				type ratingOutput struct {
					ID             int64  `json:"id"`
					ArticleID      int64  `json:"article_id"`
					AssistantScore *int   `json:"assistant_score"`
					UserScore      *int   `json:"user_score"`
					AssistantNote  string `json:"assistant_note,omitempty"`
					UserComment    string `json:"user_comment,omitempty"`
					Category       string `json:"category,omitempty"`
					Tags           string `json:"tags,omitempty"`
				}
				type articleOutput struct {
					ID             int64         `json:"id"`
					Title          string        `json:"title"`
					Blog           string        `json:"blog"`
					URL            string        `json:"url"`
					Summary        string        `json:"summary,omitempty"`
					AIAnnotation   string        `json:"ai_annotation,omitempty"`
					Published      *time.Time    `json:"published,omitempty"`
					Read           bool          `json:"read"`
					AssistantScore *int          `json:"assistant_score"`
					UserScore      *int          `json:"user_score"`
					Rating         *ratingOutput `json:"rating,omitempty"`
				}
				output := make([]articleOutput, 0, len(articles))
				for _, article := range articles {
					ao := articleOutput{
						ID:           article.ID,
						Title:        article.Title,
						Blog:         blogNames[article.BlogID],
						URL:          article.URL,
						Summary:      article.Summary,
						AIAnnotation: article.AIAnnotation,
						Published:    article.PublishedDate,
						Read:         article.IsRead,
					}
					rating, _ := db.GetArticleRatingByArticleID(article.ID)
					if rating != nil {
						ao.AssistantScore = rating.AssistantScore
						ao.UserScore = rating.UserScore
						ao.Rating = &ratingOutput{
							ID:             rating.ID,
							ArticleID:      rating.ArticleID,
							AssistantScore: rating.AssistantScore,
							UserScore:      rating.UserScore,
							AssistantNote:  rating.AssistantNote,
							UserComment:    rating.UserComment,
							Category:       rating.Category,
							Tags:           rating.Tags,
						}
					}
					output = append(output, ao)
				}
				encoder := json.NewEncoder(os.Stdout)
				encoder.SetIndent("", "  ")
				return encoder.Encode(output)
			}
			if len(articles) == 0 {
				if showAll {
					fmt.Println("No articles found.")
				} else {
					color.New(color.FgGreen).Println("No unread articles!")
				}
				return nil
			}

			label := "Unread articles"
			if showAll {
				label = "All articles"
			}
			color.New(color.FgCyan, color.Bold).Printf("%s (%d):\n\n", label, len(articles))
			for _, article := range articles {
				printArticle(article, blogNames[article.BlogID])
			}
			return nil
		},
	}

	cmd.Flags().BoolVarP(&showAll, "all", "a", false, "Show all articles (including read)")
	cmd.Flags().StringVarP(&blogName, "blog", "b", "", "Filter by blog name")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output articles as JSON")
	cmd.Flags().BoolVar(&sortByScore, "sort-by-score", false, "Sort by assistant score descending (unrated last)")
	return cmd
}

func newRateCommand() *cobra.Command {
	var assistantScore int
	var userScore int
	var assistantScoreSet bool
	var userScoreSet bool
	var assistantNote string
	var userComment string
	var category string
	var tags string

	cmd := &cobra.Command{
		Use:                "rate <article_id>",
		Short:              "Store ratings and notes for an article.",
		Args:               cobra.ExactArgs(1),
		FParseErrWhitelist: cobra.FParseErrWhitelist{UnknownFlags: false},
		RunE: func(cmd *cobra.Command, args []string) error {
			articleID, err := parseID(args[0])
			if err != nil {
				return err
			}
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			var assistantScorePtr *int
			var userScorePtr *int
			if assistantScoreSet {
				assistantScorePtr = &assistantScore
			}
			if userScoreSet {
				userScorePtr = &userScore
			}

			rating, err := controller.RateArticle(db, articleID, assistantScorePtr, userScorePtr, assistantNote, userComment, category, tags)
			if err != nil {
				printError(err)
				return markError(err)
			}
			categoryHint := ""
			if rating.Category != "" {
				categoryHint = fmt.Sprintf(" [cat=%s]", rating.Category)
			}
			color.New(color.FgGreen).Printf("Stored rating for article %d%s\n", rating.ArticleID, categoryHint)
			return nil
		},
	}
	cmd.Flags().IntVar(&assistantScore, "assistant-score", 0, "Assistant score (0-10)")
	cmd.Flags().IntVar(&userScore, "user-score", 0, "User score (0-10)")
	cmd.Flags().StringVar(&assistantNote, "assistant-note", "", "Assistant note")
	cmd.Flags().StringVar(&userComment, "user-comment", "", "User comment")
	cmd.Flags().StringVar(&category, "category", "", fmt.Sprintf("Category (one of: %s)", strings.Join(model.ValidCategories, ", ")))
	cmd.Flags().StringVar(&tags, "tag", "", "Comma-separated tags (e.g. \"k8s,observability\")")
	cmd.PreRunE = func(cmd *cobra.Command, args []string) error {
		assistantScoreSet = cmd.Flags().Changed("assistant-score")
		userScoreSet = cmd.Flags().Changed("user-score")
		return nil
	}
	return cmd
}

func newShowCommand() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "show <article_id>",
		Short: "Show one article with stored rating metadata.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			articleID, err := parseID(args[0])
			if err != nil {
				return err
			}
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			article, rating, err := controller.GetArticleWithRating(db, articleID)
			if err != nil {
				printError(err)
				return markError(err)
			}
			blog, err := db.GetBlog(article.BlogID)
			if err != nil {
				return err
			}

			if asJSON {
				type out struct {
					ID             int64                `json:"id"`
					Title          string               `json:"title"`
					Blog           string               `json:"blog"`
					URL            string               `json:"url"`
					Summary        string               `json:"summary,omitempty"`
					AIAnnotation   string               `json:"ai_annotation,omitempty"`
					Published      *time.Time           `json:"published,omitempty"`
					Read           bool                 `json:"read"`
					AssistantScore *int                 `json:"assistant_score,omitempty"`
					UserScore      *int                 `json:"user_score,omitempty"`
					AssistantNote  string               `json:"assistant_note,omitempty"`
					UserComment    string               `json:"user_comment,omitempty"`
					Rating         *model.ArticleRating `json:"rating,omitempty"`
				}
				encoder := json.NewEncoder(os.Stdout)
				encoder.SetIndent("", "  ")
				return encoder.Encode(out{
					ID:             article.ID,
					Title:          article.Title,
					Blog:           blog.Name,
					URL:            article.URL,
					Summary:        article.Summary,
					AIAnnotation:   article.AIAnnotation,
					Published:      article.PublishedDate,
					Read:           article.IsRead,
					AssistantScore: nilIfNoRatingAssistant(rating),
					UserScore:      nilIfNoRatingUser(rating),
					AssistantNote:  stringIfRatingAssistantNote(rating),
					UserComment:    stringIfRatingUserComment(rating),
					Rating:         rating,
				})
			}

			printArticle(*article, blog.Name)
			if article.AIAnnotation != "" {
				fmt.Println("       AI Annotation:")
				fmt.Printf("         %s\n", article.AIAnnotation)
			}
			if rating != nil {
				fmt.Println("       Rating:")
				if rating.AssistantScore != nil {
					fmt.Printf("         Assistant score: %d\n", *rating.AssistantScore)
				}
				if rating.UserScore != nil {
					fmt.Printf("         User score: %d\n", *rating.UserScore)
				}
				if rating.Category != "" {
					emoji, _ := model.CategoryEmoji[rating.Category]
					label, _ := model.CategoryLabel[rating.Category]
					if emoji != "" && label != "" {
						fmt.Printf("         Category: %s %s (%s)\n", emoji, label, rating.Category)
					} else {
						fmt.Printf("         Category: %s\n", rating.Category)
					}
				}
				if rating.Tags != "" {
					fmt.Printf("         Tags: %s\n", rating.Tags)
				}
				if rating.AssistantNote != "" {
					fmt.Printf("         Assistant note: %s\n", rating.AssistantNote)
				}
				if rating.UserComment != "" {
					fmt.Printf("         User comment: %s\n", rating.UserComment)
				}
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output article as JSON")
	return cmd
}

func newNextCommand() *cobra.Command {
	var blogName string
	var unratedOnly bool
	var includeRead bool
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "next",
		Short: "Show the next article for deterministic review.",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			article, blog, rating, err := controller.GetNextArticle(db, blogName, unratedOnly, includeRead)
			if err != nil {
				printError(err)
				return markError(err)
			}
			if article == nil {
				fmt.Println("No matching article found.")
				return nil
			}

			if asJSON {
				type out struct {
					ID        int64                `json:"id"`
					Title     string               `json:"title"`
					Blog      string               `json:"blog"`
					URL       string               `json:"url"`
					Summary   string               `json:"summary,omitempty"`
					Published *time.Time           `json:"published,omitempty"`
					Read      bool                 `json:"read"`
					Rating    *model.ArticleRating `json:"rating,omitempty"`
				}
				encoder := json.NewEncoder(os.Stdout)
				encoder.SetIndent("", "  ")
				return encoder.Encode(out{
					ID:        article.ID,
					Title:     article.Title,
					Blog:      blog,
					URL:       article.URL,
					Summary:   article.Summary,
					Published: article.PublishedDate,
					Read:      article.IsRead,
					Rating:    rating,
				})
			}

			printArticle(*article, blog)
			if rating != nil {
				fmt.Println("       Rating already exists")
			}
			return nil
		},
	}
	cmd.Flags().StringVarP(&blogName, "blog", "b", "", "Filter by blog name")
	cmd.Flags().BoolVar(&unratedOnly, "unrated-only", true, "Only return unrated articles")
	cmd.Flags().BoolVar(&includeRead, "include-read", false, "Include read articles in the candidate set")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output article as JSON")
	return cmd
}

func newCandidatesCommand() *cobra.Command {
	var limit int
	var blogName string
	var unratedOnly bool
	var includeRead bool
	var includeRated bool
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "candidates",
		Short: "List deterministic review candidates.",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			// --include-rated overrides --unrated-only (use for re-scoring)
			effectiveUnratedOnly := unratedOnly && !includeRated
			candidates, err := controller.ListCandidates(db, limit, blogName, effectiveUnratedOnly, includeRead)
			if err != nil {
				printError(err)
				return markError(err)
			}
			if asJSON {
				encoder := json.NewEncoder(os.Stdout)
				encoder.SetIndent("", "  ")
				return encoder.Encode(candidates)
			}
			if len(candidates) == 0 {
				fmt.Println("No matching candidates found.")
				return nil
			}
			for _, candidate := range candidates {
				printArticle(candidate.Article, candidate.Blog)
				printRatingSummary(candidate.Rating, "       ")
			}
			return nil
		},
	}
	cmd.Flags().IntVar(&limit, "limit", 10, "Maximum number of candidates to return (0 = all)")
	cmd.Flags().StringVarP(&blogName, "blog", "b", "", "Filter by blog name")
	cmd.Flags().BoolVar(&unratedOnly, "unrated-only", true, "Only return unrated articles")
	cmd.Flags().BoolVar(&includeRead, "include-read", false, "Include read articles in the candidate set")
	cmd.Flags().BoolVar(&includeRated, "include-rated", false, "Include already-rated articles (overrides --unrated-only; use for re-scoring)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output candidates as JSON")
	return cmd
}

func newEnrichCommand() *cobra.Command {
	var blogName string
	var limit int
	cmd := &cobra.Command{
		Use:   "enrich",
		Short: "Backfill missing article summaries from feed sources.",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			updated, err := controller.EnrichMissingSummaries(db, blogName, limit)
			if err != nil {
				printError(err)
				return markError(err)
			}
			color.New(color.FgGreen).Printf("Updated %d article summary/s\n", updated)
			return nil
		},
	}
	cmd.Flags().StringVarP(&blogName, "blog", "b", "", "Only enrich articles from this blog")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of missing-summary articles to inspect (0 = all)")
	return cmd
}

func newAnnotateCommand() *cobra.Command {
	var text string

	cmd := &cobra.Command{
		Use:   "annotate <article_id>",
		Short: "Store an AI-generated annotation for an article.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			articleID, err := parseID(args[0])
			if err != nil {
				return err
			}
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			article, err := controller.AnnotateArticle(db, articleID, text)
			if err != nil {
				printError(err)
				return markError(err)
			}
			color.New(color.FgGreen).Printf("Stored AI annotation for article %d\n", article.ID)
			return nil
		},
	}
	cmd.Flags().StringVar(&text, "text", "", "AI annotation text")
	_ = cmd.MarkFlagRequired("text")
	return cmd
}

func newRatingsCommand() *cobra.Command {
	var asJSON bool
	var blogName string
	var missingUserScore bool
	var assistantOnly bool
	var minDisagreement int
	var minDisagreementSet bool
	var sortByDiff bool
	var onlyProcessed bool
	var onlyUnprocessed bool
	var limit int
	cmd := &cobra.Command{
		Use:   "ratings",
		Short: "List stored article ratings.",
		PreRunE: func(cmd *cobra.Command, args []string) error {
			minDisagreementSet = cmd.Flags().Changed("min-disagreement")
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			var minDisagreementPtr *int
			if minDisagreementSet {
				minDisagreementPtr = &minDisagreement
			}
			if sortByDiff || onlyProcessed || onlyUnprocessed || limit > 0 {
				items, err := controller.ListRatingReviewItems(db, controller.RatingReviewOptions{
					BlogName:        blogName,
					Limit:           limit,
					OnlyProcessed:   onlyProcessed,
					OnlyUnprocessed: onlyUnprocessed,
					SortByDiff:      sortByDiff,
				})
				if err != nil {
					printError(err)
					return markError(err)
				}
				if asJSON {
					type out struct {
						ArticleID      int64      `json:"article_id"`
						Title          string     `json:"title"`
						Blog           string     `json:"blog"`
						URL            string     `json:"url"`
						Summary        string     `json:"summary,omitempty"`
						Published      *time.Time `json:"published,omitempty"`
						Read           bool       `json:"read"`
						AssistantScore *int       `json:"assistant_score,omitempty"`
						UserScore      *int       `json:"user_score,omitempty"`
						AssistantNote  string     `json:"assistant_note,omitempty"`
						UserComment    string     `json:"user_comment,omitempty"`
						Category       string     `json:"category,omitempty"`
						Tags           string     `json:"tags,omitempty"`
						Diff           int        `json:"diff"`
						Processed      bool       `json:"processed"`
						UpdatedAt      *time.Time `json:"updated_at,omitempty"`
					}
					output := make([]out, 0, len(items))
					for _, item := range items {
						output = append(output, out{
							ArticleID:      item.Article.ID,
							Title:          item.Article.Title,
							Blog:           item.Blog,
							URL:            item.Article.URL,
							Summary:        item.Article.Summary,
							Published:      item.Article.PublishedDate,
							Read:           item.Article.IsRead,
							AssistantScore: item.Rating.AssistantScore,
							UserScore:      item.Rating.UserScore,
							AssistantNote:  item.Rating.AssistantNote,
							UserComment:    item.Rating.UserComment,
							Category:       item.Rating.Category,
							Tags:           item.Rating.Tags,
							Diff:           item.Diff,
							Processed:      item.Processed,
							UpdatedAt:      item.Rating.UpdatedAt,
						})
					}
					encoder := json.NewEncoder(os.Stdout)
					encoder.SetIndent("", "  ")
					return encoder.Encode(output)
				}

				if len(items) == 0 {
					fmt.Println("No ratings stored.")
					return nil
				}
				for _, item := range items {
					fmt.Printf("[%d] %s\n", item.Article.ID, item.Article.Title)
					fmt.Printf("  Blog: %s\n", item.Blog)
					fmt.Printf("  URL: %s\n", item.Article.URL)
					if item.Article.Summary != "" {
						fmt.Printf("  Summary: %s\n", item.Article.Summary)
					}
					fmt.Printf("  Diff: %d\n", item.Diff)
					if item.Processed {
						fmt.Printf("  Processed: yes\n")
					} else {
						fmt.Printf("  Processed: no\n")
					}
					printRatingSummary(&item.Rating, "  ")
					fmt.Println()
				}
				return nil
			}
			ratings, articlesByID, blogNames, err := controller.ListRatings(db, controller.RatingListOptions{
				BlogName:         blogName,
				MissingUserScore: missingUserScore,
				AssistantOnly:    assistantOnly,
				MinDisagreement:  minDisagreementPtr,
			})
			if err != nil {
				printError(err)
				return markError(err)
			}
			if asJSON {
				type out struct {
					ArticleID      int64      `json:"article_id"`
					Title          string     `json:"title"`
					Blog           string     `json:"blog"`
					URL            string     `json:"url"`
					AssistantScore *int       `json:"assistant_score,omitempty"`
					UserScore      *int       `json:"user_score,omitempty"`
					AssistantNote  string     `json:"assistant_note,omitempty"`
					UserComment    string     `json:"user_comment,omitempty"`
					Category       string     `json:"category,omitempty"`
					Tags           string     `json:"tags,omitempty"`
					UpdatedAt      *time.Time `json:"updated_at,omitempty"`
				}
				output := make([]out, 0, len(ratings))
				for _, rating := range ratings {
					article := articlesByID[rating.ArticleID]
					output = append(output, out{
						ArticleID:      rating.ArticleID,
						Title:          article.Title,
						Blog:           blogNames[article.BlogID],
						URL:            article.URL,
						AssistantScore: rating.AssistantScore,
						UserScore:      rating.UserScore,
						AssistantNote:  rating.AssistantNote,
						UserComment:    rating.UserComment,
						Category:       rating.Category,
						Tags:           rating.Tags,
						UpdatedAt:      rating.UpdatedAt,
					})
				}
				encoder := json.NewEncoder(os.Stdout)
				encoder.SetIndent("", "  ")
				return encoder.Encode(output)
			}

			for _, rating := range ratings {
				article := articlesByID[rating.ArticleID]
				fmt.Printf("[%d] %s\n", rating.ArticleID, article.Title)
				fmt.Printf("  Blog: %s\n", blogNames[article.BlogID])
				fmt.Printf("  URL: %s\n", article.URL)
				printRatingSummary(&rating, "  ")
				fmt.Println()
			}
			if len(ratings) == 0 {
				fmt.Println("No ratings stored.")
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Output ratings as JSON")
	cmd.Flags().StringVarP(&blogName, "blog", "b", "", "Filter ratings by blog name")
	cmd.Flags().BoolVar(&missingUserScore, "missing-user-score", false, "Only show ratings with no user score")
	cmd.Flags().BoolVar(&assistantOnly, "assistant-only", false, "Only show items with assistant data and no user feedback")
	cmd.Flags().IntVar(&minDisagreement, "min-disagreement", 0, "Only show ratings where |assistant-user| >= N")
	cmd.Flags().BoolVar(&sortByDiff, "sort-by-diff", false, "Sort by absolute difference between assistant and user scores")
	cmd.Flags().BoolVar(&onlyProcessed, "processed-only", false, "Only show items with both assistant and user ratings/comments")
	cmd.Flags().BoolVar(&onlyUnprocessed, "unprocessed-only", false, "Only show items that still need either assistant or user processing")
	cmd.Flags().IntVar(&limit, "limit", 0, "Maximum number of rating rows to return (0 = all)")
	return cmd
}

func newReadCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "read <article_id>",
		Short: "Mark an article as read.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			articleID, err := parseID(args[0])
			if err != nil {
				return err
			}
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()
			article, err := controller.MarkArticleRead(db, articleID)
			if err != nil {
				printError(err)
				return markError(err)
			}
			if article.IsRead {
				fmt.Printf("Article %d is already marked as read.\n", articleID)
			} else {
				color.New(color.FgGreen).Printf("Marked article %d as read\n", articleID)
			}
			return nil
		},
	}
	return cmd
}

func newReadAllCommand() *cobra.Command {
	var blogName string
	var yes bool

	cmd := &cobra.Command{
		Use:   "read-all",
		Short: "Mark all unread articles as read.",
		RunE: func(cmd *cobra.Command, args []string) error {
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()

			articles, blogNames, err := controller.GetArticles(db, false, blogName, false)
			if err != nil {
				printError(err)
				return markError(err)
			}
			if len(articles) == 0 {
				color.New(color.FgGreen).Println("No unread articles to mark as read.")
				return nil
			}

			if !yes {
				scope := "all blogs"
				if blogName != "" {
					scope = fmt.Sprintf("from '%s'", blogName)
				}
				confirmed, err := confirm(fmt.Sprintf("Mark %d article(s) %s as read?", len(articles), scope))
				if err != nil {
					return err
				}
				if !confirmed {
					return nil
				}
			}

			marked, err := controller.MarkAllArticlesRead(db, blogName)
			if err != nil {
				printError(err)
				return markError(err)
			}

			_ = blogNames
			color.New(color.FgGreen).Printf("Marked %d article(s) as read\n", len(marked))
			return nil
		},
	}

	cmd.Flags().StringVarP(&blogName, "blog", "b", "", "Only mark articles from this blog")
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Skip confirmation prompt")
	return cmd
}

func newUnreadCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "unread <article_id>",
		Short: "Mark an article as unread.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			articleID, err := parseID(args[0])
			if err != nil {
				return err
			}
			db, err := storage.OpenDatabase("")
			if err != nil {
				return err
			}
			defer db.Close()
			article, err := controller.MarkArticleUnread(db, articleID)
			if err != nil {
				printError(err)
				return markError(err)
			}
			if !article.IsRead {
				fmt.Printf("Article %d is already marked as unread.\n", articleID)
			} else {
				color.New(color.FgGreen).Printf("Marked article %d as unread\n", articleID)
			}
			return nil
		},
	}
	return cmd
}

func printScanResult(result scanner.ScanResult) {
	statusColor := color.FgWhite
	if result.NewArticles > 0 {
		statusColor = color.FgGreen
	}
	color.New(color.FgWhite, color.Bold).Printf("  %s\n", result.BlogName)
	if result.Error != "" {
		color.New(color.FgRed).Printf("    Error: %s\n", result.Error)
		return
	}
	if result.Source == "none" {
		color.New(color.FgYellow).Println("    No feed or scraper configured")
		return
	}
	sourceLabel := "HTML"
	if result.Source == "rss" {
		sourceLabel = "RSS"
	}
	fmt.Printf("    Source: %s | Found: %d | ", sourceLabel, result.TotalFound)
	color.New(statusColor).Printf("New: %d\n", result.NewArticles)
}

func printArticle(article model.Article, blogName string) {
	status := color.New(color.FgYellow).Sprint("[new]")
	if article.IsRead {
		status = color.New(color.FgHiBlack).Sprint("[read]")
	}
	idStr := color.New(color.FgCyan).Sprintf("[%d]", article.ID)
	fmt.Printf("  %s %s %s\n", idStr, status, article.Title)
	fmt.Printf("       Blog: %s\n", blogName)
	fmt.Printf("       URL: %s\n", article.URL)
	if article.Summary != "" {
		fmt.Printf("       Summary: %s\n", article.Summary)
	}
	if article.PublishedDate != nil {
		fmt.Printf("       Published: %s\n", article.PublishedDate.Format("2006-01-02"))
	}
	fmt.Println()
}

func printRatingSummary(rating *model.ArticleRating, indent string) {
	if rating == nil {
		return
	}
	if rating.AssistantScore != nil {
		fmt.Printf("%sAssistant score: %d\n", indent, *rating.AssistantScore)
	}
	if rating.UserScore != nil {
		fmt.Printf("%sUser score: %d\n", indent, *rating.UserScore)
	}
	if rating.Category != "" {
		emoji, ok := model.CategoryEmoji[rating.Category]
		label, labelOK := model.CategoryLabel[rating.Category]
		if ok && labelOK {
			fmt.Printf("%sCategory: %s %s (%s)\n", indent, emoji, label, rating.Category)
		} else {
			fmt.Printf("%sCategory: %s\n", indent, rating.Category)
		}
	}
	if rating.Tags != "" {
		fmt.Printf("%sTags: %s\n", indent, rating.Tags)
	}
	if rating.AssistantNote != "" {
		fmt.Printf("%sAssistant note: %s\n", indent, rating.AssistantNote)
	}
	if rating.UserComment != "" {
		fmt.Printf("%sUser comment: %s\n", indent, rating.UserComment)
	}
}

func nilIfNoRatingAssistant(rating *model.ArticleRating) *int {
	if rating == nil {
		return nil
	}
	return rating.AssistantScore
}

func nilIfNoRatingUser(rating *model.ArticleRating) *int {
	if rating == nil {
		return nil
	}
	return rating.UserScore
}

func stringIfRatingAssistantNote(rating *model.ArticleRating) string {
	if rating == nil {
		return ""
	}
	return rating.AssistantNote
}

func stringIfRatingUserComment(rating *model.ArticleRating) string {
	if rating == nil {
		return ""
	}
	return rating.UserComment
}

func printError(err error) {
	color.New(color.FgRed).Printf("Error: %s\n", err.Error())
}

func parseID(value string) (int64, error) {
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid article id: %s", value)
	}
	return parsed, nil
}

func confirm(prompt string) (bool, error) {
	reader := bufio.NewReader(os.Stdin)
	fmt.Printf("%s [y/N]: ", prompt)
	response, err := reader.ReadString('\n')
	if err != nil {
		return false, err
	}
	response = strings.TrimSpace(strings.ToLower(response))
	return response == "y" || response == "yes", nil
}

func init() {
	cobra.EnableCommandSorting = false
	cobra.AddTemplateFunc("now", func() string { return time.Now().Format(time.RFC3339) })
}
