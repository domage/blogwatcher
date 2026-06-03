package storage

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/Hyaxia/blogwatcher/internal/model"
)

const sqliteTimeLayout = time.RFC3339Nano

func DefaultDBPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".blogwatcher", "blogwatcher.db"), nil
}

type Database struct {
	path string
	conn *sql.DB
}

func OpenDatabase(path string) (*Database, error) {
	if path == "" {
		var err error
		path, err = DefaultDBPath()
		if err != nil {
			return nil, err
		}
	}

	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}

	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)", path)
	conn, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}

	db := &Database{path: path, conn: conn}
	if err := db.init(); err != nil {
		_ = conn.Close()
		return nil, err
	}
	return db, nil
}

func (db *Database) Path() string {
	return db.path
}

func (db *Database) Close() error {
	if db.conn == nil {
		return nil
	}
	return db.conn.Close()
}

func (db *Database) init() error {
	schema := `
		CREATE TABLE IF NOT EXISTS blogs (
			id INTEGER PRIMARY KEY,
			name TEXT NOT NULL,
			url TEXT NOT NULL UNIQUE,
			feed_url TEXT,
			scrape_selector TEXT,
			last_scanned TIMESTAMP
		);
		CREATE TABLE IF NOT EXISTS articles (
			id INTEGER PRIMARY KEY,
			blog_id INTEGER NOT NULL,
			title TEXT NOT NULL,
			url TEXT NOT NULL UNIQUE,
			summary TEXT,
			published_date TIMESTAMP,
			discovered_date TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			is_read BOOLEAN DEFAULT FALSE,
			FOREIGN KEY (blog_id) REFERENCES blogs(id)
		);
		CREATE TABLE IF NOT EXISTS article_ratings (
			id INTEGER PRIMARY KEY,
			article_id INTEGER NOT NULL UNIQUE,
			assistant_score INTEGER,
			user_score INTEGER,
			assistant_note TEXT,
			user_comment TEXT,
			created_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			updated_at TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (article_id) REFERENCES articles(id) ON DELETE CASCADE
		);
	`
	_, err := db.conn.Exec(schema)
	if err != nil {
		return err
	}
	return db.migrate()
}

func (db *Database) migrate() error {
	statements := []string{
		`ALTER TABLE articles ADD COLUMN summary TEXT`,
		`ALTER TABLE articles ADD COLUMN ai_annotation TEXT`,
		`ALTER TABLE article_ratings ADD COLUMN category TEXT`,
		`ALTER TABLE article_ratings ADD COLUMN tags TEXT`,
	}
	for _, stmt := range statements {
		if _, err := db.conn.Exec(stmt); err != nil {
			if strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
				continue
			}
			return err
		}
	}
	return nil
}

func (db *Database) AddBlog(blog model.Blog) (model.Blog, error) {
	result, err := db.conn.Exec(
		`INSERT INTO blogs (name, url, feed_url, scrape_selector, last_scanned)
		VALUES (?, ?, ?, ?, ?)`,
		blog.Name,
		blog.URL,
		nullIfEmpty(blog.FeedURL),
		nullIfEmpty(blog.ScrapeSelector),
		formatTimePtr(blog.LastScanned),
	)
	if err != nil {
		return blog, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return blog, err
	}
	blog.ID = id
	return blog, nil
}

func (db *Database) GetBlog(id int64) (*model.Blog, error) {
	row := db.conn.QueryRow(`SELECT id, name, url, feed_url, scrape_selector, last_scanned FROM blogs WHERE id = ?`, id)
	return scanBlog(row)
}

func (db *Database) GetBlogByName(name string) (*model.Blog, error) {
	row := db.conn.QueryRow(`SELECT id, name, url, feed_url, scrape_selector, last_scanned FROM blogs WHERE name = ?`, name)
	return scanBlog(row)
}

func (db *Database) GetBlogByURL(url string) (*model.Blog, error) {
	row := db.conn.QueryRow(`SELECT id, name, url, feed_url, scrape_selector, last_scanned FROM blogs WHERE url = ?`, url)
	return scanBlog(row)
}

func (db *Database) ListBlogs() ([]model.Blog, error) {
	rows, err := db.conn.Query(`SELECT id, name, url, feed_url, scrape_selector, last_scanned FROM blogs ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var blogs []model.Blog
	for rows.Next() {
		blog, err := scanBlog(rows)
		if err != nil {
			return nil, err
		}
		if blog != nil {
			blogs = append(blogs, *blog)
		}
	}
	return blogs, rows.Err()
}

func (db *Database) UpdateBlog(blog model.Blog) error {
	_, err := db.conn.Exec(
		`UPDATE blogs SET name = ?, url = ?, feed_url = ?, scrape_selector = ?, last_scanned = ? WHERE id = ?`,
		blog.Name,
		blog.URL,
		nullIfEmpty(blog.FeedURL),
		nullIfEmpty(blog.ScrapeSelector),
		formatTimePtr(blog.LastScanned),
		blog.ID,
	)
	return err
}

func (db *Database) UpdateBlogLastScanned(id int64, lastScanned time.Time) error {
	_, err := db.conn.Exec(`UPDATE blogs SET last_scanned = ? WHERE id = ?`, lastScanned.Format(sqliteTimeLayout), id)
	return err
}

func (db *Database) RemoveBlog(id int64) (bool, error) {
	_, err := db.conn.Exec(`DELETE FROM articles WHERE blog_id = ?`, id)
	if err != nil {
		return false, err
	}
	result, err := db.conn.Exec(`DELETE FROM blogs WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

func (db *Database) AddArticle(article model.Article) (model.Article, error) {
	result, err := db.conn.Exec(
		`INSERT INTO articles (blog_id, title, url, summary, published_date, discovered_date, is_read)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		article.BlogID,
		article.Title,
		article.URL,
		nullIfEmpty(article.Summary),
		formatTimePtr(article.PublishedDate),
		formatTimePtr(article.DiscoveredDate),
		article.IsRead,
	)
	if err != nil {
		return article, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return article, err
	}
	article.ID = id
	return article, nil
}

func (db *Database) AddArticlesBulk(articles []model.Article) (int, error) {
	if len(articles) == 0 {
		return 0, nil
	}
	_tx, err := db.conn.Begin()
	if err != nil {
		return 0, err
	}
	stmt, err := _tx.Prepare(`INSERT INTO articles (blog_id, title, url, summary, published_date, discovered_date, is_read) VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		_ = _tx.Rollback()
		return 0, err
	}
	defer stmt.Close()

	for _, article := range articles {
		_, err := stmt.Exec(
			article.BlogID,
			article.Title,
			article.URL,
			nullIfEmpty(article.Summary),
			formatTimePtr(article.PublishedDate),
			formatTimePtr(article.DiscoveredDate),
			article.IsRead,
		)
		if err != nil {
			_ = _tx.Rollback()
			return 0, err
		}
	}
	if err := _tx.Commit(); err != nil {
		return 0, err
	}
	return len(articles), nil
}

func (db *Database) GetArticle(id int64) (*model.Article, error) {
	row := db.conn.QueryRow(`SELECT id, blog_id, title, url, summary, ai_annotation, published_date, discovered_date, is_read FROM articles WHERE id = ?`, id)
	return scanArticle(row)
}

func (db *Database) GetArticleByURL(url string) (*model.Article, error) {
	row := db.conn.QueryRow(`SELECT id, blog_id, title, url, summary, ai_annotation, published_date, discovered_date, is_read FROM articles WHERE url = ?`, url)
	return scanArticle(row)
}

func (db *Database) ArticleExists(url string) (bool, error) {
	row := db.conn.QueryRow(`SELECT 1 FROM articles WHERE url = ?`, url)
	var one int
	switch err := row.Scan(&one); {
	case err == nil:
		return true, nil
	case errors.Is(err, sql.ErrNoRows):
		return false, nil
	default:
		return false, err
	}
}

func (db *Database) GetExistingArticleURLs(urls []string) (map[string]struct{}, error) {
	result := make(map[string]struct{})
	if len(urls) == 0 {
		return result, nil
	}

	chunkSize := 900
	for start := 0; start < len(urls); start += chunkSize {
		end := start + chunkSize
		if end > len(urls) {
			end = len(urls)
		}
		chunk := urls[start:end]
		placeholders := strings.TrimRight(strings.Repeat("?,", len(chunk)), ",")
		query := fmt.Sprintf("SELECT url FROM articles WHERE url IN (%s)", placeholders)
		rows, err := db.conn.Query(query, interfaceSlice(chunk)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var url string
			if err := rows.Scan(&url); err != nil {
				rows.Close()
				return nil, err
			}
			result[url] = struct{}{}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return result, nil
}

func (db *Database) ListArticles(unreadOnly bool, blogID *int64) ([]model.Article, error) {
	query := `SELECT id, blog_id, title, url, summary, ai_annotation, published_date, discovered_date, is_read FROM articles WHERE 1=1`
	var args []interface{}
	if unreadOnly {
		query += " AND is_read = 0"
	}
	if blogID != nil {
		query += " AND blog_id = ?"
		args = append(args, *blogID)
	}
	query += " ORDER BY discovered_date DESC"

	rows, err := db.conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []model.Article
	for rows.Next() {
		article, err := scanArticle(rows)
		if err != nil {
			return nil, err
		}
		if article != nil {
			articles = append(articles, *article)
		}
	}
	return articles, rows.Err()
}

func (db *Database) ListArticlesSortedByScore(unreadOnly bool, blogID *int64) ([]model.Article, error) {
	query := `
		SELECT a.id, a.blog_id, a.title, a.url, a.summary, a.ai_annotation, a.published_date, a.discovered_date, a.is_read
		FROM articles a
		LEFT JOIN article_ratings r ON r.article_id = a.id
		WHERE 1=1`
	var args []interface{}
	if unreadOnly {
		query += " AND a.is_read = 0"
	}
	if blogID != nil {
		query += " AND a.blog_id = ?"
		args = append(args, *blogID)
	}
	query += " ORDER BY r.assistant_score DESC NULLS LAST, a.discovered_date DESC"

	rows, err := db.conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []model.Article
	for rows.Next() {
		article, err := scanArticle(rows)
		if err != nil {
			return nil, err
		}
		if article != nil {
			articles = append(articles, *article)
		}
	}
	return articles, rows.Err()
}

func (db *Database) ListArticlesMissingSummary(blogID *int64, limit int) ([]model.Article, error) {
	query := `SELECT id, blog_id, title, url, summary, ai_annotation, published_date, discovered_date, is_read FROM articles WHERE (summary IS NULL OR TRIM(summary) = '')`
	var args []interface{}
	if blogID != nil {
		query += " AND blog_id = ?"
		args = append(args, *blogID)
	}
	query += " ORDER BY discovered_date DESC, id DESC"
	if limit > 0 {
		query += " LIMIT ?"
		args = append(args, limit)
	}

	rows, err := db.conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var articles []model.Article
	for rows.Next() {
		article, err := scanArticle(rows)
		if err != nil {
			return nil, err
		}
		if article != nil {
			articles = append(articles, *article)
		}
	}
	return articles, rows.Err()
}

func (db *Database) UpdateArticleSummary(id int64, summary string) error {
	_, err := db.conn.Exec(`UPDATE articles SET summary = ? WHERE id = ?`, nullIfEmpty(strings.TrimSpace(summary)), id)
	return err
}

func (db *Database) UpdateArticleAIAnnotation(id int64, annotation string) error {
	_, err := db.conn.Exec(`UPDATE articles SET ai_annotation = ? WHERE id = ?`, nullIfEmpty(strings.TrimSpace(annotation)), id)
	return err
}

func (db *Database) MarkArticleRead(id int64) (bool, error) {
	result, err := db.conn.Exec(`UPDATE articles SET is_read = 1 WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

func (db *Database) UpsertArticleRating(rating model.ArticleRating) (model.ArticleRating, error) {
	_, err := db.conn.Exec(
		`INSERT INTO article_ratings (article_id, assistant_score, user_score, assistant_note, user_comment, category, tags, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		 ON CONFLICT(article_id) DO UPDATE SET
		   assistant_score = excluded.assistant_score,
		   user_score = excluded.user_score,
		   assistant_note = excluded.assistant_note,
		   user_comment = excluded.user_comment,
		   category = excluded.category,
		   tags = excluded.tags,
		   updated_at = CURRENT_TIMESTAMP`,
		rating.ArticleID,
		nullIfNilInt(rating.AssistantScore),
		nullIfNilInt(rating.UserScore),
		nullIfEmpty(rating.AssistantNote),
		nullIfEmpty(rating.UserComment),
		nullIfEmpty(rating.Category),
		nullIfEmpty(rating.Tags),
	)
	if err != nil {
		return rating, err
	}
	stored, err := db.GetArticleRatingByArticleID(rating.ArticleID)
	if err != nil {
		return rating, err
	}
	if stored != nil {
		return *stored, nil
	}
	return rating, nil
}

func (db *Database) GetArticleRatingByArticleID(articleID int64) (*model.ArticleRating, error) {
	row := db.conn.QueryRow(`SELECT id, article_id, assistant_score, user_score, assistant_note, user_comment, category, tags, created_at, updated_at FROM article_ratings WHERE article_id = ?`, articleID)
	return scanArticleRating(row)
}

func (db *Database) ListArticleRatings() ([]model.ArticleRating, error) {
	rows, err := db.conn.Query(`SELECT id, article_id, assistant_score, user_score, assistant_note, user_comment, category, tags, created_at, updated_at FROM article_ratings ORDER BY updated_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ratings []model.ArticleRating
	for rows.Next() {
		rating, err := scanArticleRating(rows)
		if err != nil {
			return nil, err
		}
		if rating != nil {
			ratings = append(ratings, *rating)
		}
	}
	return ratings, rows.Err()
}

// CountUnreadByCategory returns a map[category_slug]count of unread
// articles that have been classified. Articles without a category are
// not counted (use the "all" path for those).
func (db *Database) CountUnreadByCategory() (map[string]int, error) {
	rows, err := db.conn.Query(`
		SELECT r.category, COUNT(a.id)
		FROM articles a
		JOIN article_ratings r ON r.article_id = a.id
		WHERE a.is_read = 0 AND r.category IS NOT NULL AND r.category != ''
		GROUP BY r.category
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := make(map[string]int)
	for rows.Next() {
		var cat string
		var n int
		if err := rows.Scan(&cat, &n); err != nil {
			return nil, err
		}
		counts[cat] = n
	}
	return counts, rows.Err()
}

func (db *Database) MarkArticleUnread(id int64) (bool, error) {
	result, err := db.conn.Exec(`UPDATE articles SET is_read = 0 WHERE id = ?`, id)
	if err != nil {
		return false, err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return false, err
	}
	return rows > 0, nil
}

func scanBlog(scanner interface{ Scan(dest ...any) error }) (*model.Blog, error) {
	var (
		id             int64
		name           string
		url            string
		feedURL        sql.NullString
		scrapeSelector sql.NullString
		lastScanned    sql.NullString
	)
	if err := scanner.Scan(&id, &name, &url, &feedURL, &scrapeSelector, &lastScanned); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	blog := &model.Blog{
		ID:             id,
		Name:           name,
		URL:            url,
		FeedURL:        feedURL.String,
		ScrapeSelector: scrapeSelector.String,
	}
	if lastScanned.Valid {
		if parsed, err := parseTime(lastScanned.String); err == nil {
			blog.LastScanned = &parsed
		}
	}
	return blog, nil
}

func scanArticle(scanner interface{ Scan(dest ...any) error }) (*model.Article, error) {
	var (
		id            int64
		blogID        int64
		title         string
		url           string
		summary       sql.NullString
		aiAnnotation  sql.NullString
		publishedDate sql.NullString
		discovered    sql.NullString
		isRead        bool
	)
	if err := scanner.Scan(&id, &blogID, &title, &url, &summary, &aiAnnotation, &publishedDate, &discovered, &isRead); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	article := &model.Article{
		ID:           id,
		BlogID:       blogID,
		Title:        title,
		URL:          url,
		Summary:      summary.String,
		AIAnnotation: aiAnnotation.String,
		IsRead:       isRead,
	}
	if publishedDate.Valid {
		if parsed, err := parseTime(publishedDate.String); err == nil {
			article.PublishedDate = &parsed
		}
	}
	if discovered.Valid {
		if parsed, err := parseTime(discovered.String); err == nil {
			article.DiscoveredDate = &parsed
		}
	}

	return article, nil
}

func scanArticleRating(scanner interface{ Scan(dest ...any) error }) (*model.ArticleRating, error) {
	var (
		id             int64
		articleID      int64
		assistantScore sql.NullInt64
		userScore      sql.NullInt64
		assistantNote  sql.NullString
		userComment    sql.NullString
		category       sql.NullString
		tags           sql.NullString
		createdAt      sql.NullString
		updatedAt      sql.NullString
	)
	if err := scanner.Scan(&id, &articleID, &assistantScore, &userScore, &assistantNote, &userComment, &category, &tags, &createdAt, &updatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	rating := &model.ArticleRating{
		ID:            id,
		ArticleID:     articleID,
		AssistantNote: assistantNote.String,
		UserComment:   userComment.String,
		Category:      category.String,
		Tags:          tags.String,
	}
	if assistantScore.Valid {
		value := int(assistantScore.Int64)
		rating.AssistantScore = &value
	}
	if userScore.Valid {
		value := int(userScore.Int64)
		rating.UserScore = &value
	}
	if createdAt.Valid {
		if parsed, err := parseTime(createdAt.String); err == nil {
			rating.CreatedAt = &parsed
		}
	}
	if updatedAt.Valid {
		if parsed, err := parseTime(updatedAt.String); err == nil {
			rating.UpdatedAt = &parsed
		}
	}
	return rating, nil
}

func formatTimePtr(value *time.Time) *string {
	if value == nil {
		return nil
	}
	formatted := value.Format(sqliteTimeLayout)
	return &formatted
}

func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, errors.New("empty time")
	}
	parsed, err := time.Parse(sqliteTimeLayout, value)
	if err == nil {
		return parsed, nil
	}
	return time.Parse("2006-01-02 15:04:05", value)
}

func nullIfEmpty(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func nullIfNilInt(value *int) interface{} {
	if value == nil {
		return nil
	}
	return *value
}

func interfaceSlice(values []string) []interface{} {
	result := make([]interface{}, len(values))
	for i, value := range values {
		result[i] = value
	}
	return result
}
