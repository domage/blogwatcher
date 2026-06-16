package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Hyaxia/blogwatcher/internal/controller"
	"github.com/Hyaxia/blogwatcher/internal/model"
	"github.com/Hyaxia/blogwatcher/internal/storage"
	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
)

type batchState struct { ArticleIDs []int64; Category string }

type app struct {
	bot     *tgbotapi.BotAPI
	db      *storage.Database
	mu      sync.Mutex
	batches map[int64]batchState
}

type digestArticle struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	URL   string `json:"url"`
	Score int    `json:"score"`
}

const telegramTokenSecretID = "c2fa64fa-65bc-4f03-b40d-b42000b1d176"
const allowedTelegramUserID int64 = 134228755

func main() {
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "send-audio-digest":
			if err := runSendAudioDigest(os.Args[2:]); err != nil {
				log.Fatal(err)
			}
			return
		}
	}

	token, err := getTelegramToken()
	if err != nil { log.Fatalf("telegram token: %v", err) }
	db, err := storage.OpenDatabase("")
	if err != nil { log.Fatalf("open db: %v", err) }
	defer db.Close()
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil { log.Fatalf("telegram bot init: %v", err) }

	app := &app{bot: bot, db: db, batches: make(map[int64]batchState)}
	log.Printf("blogwatcher-bot started as @%s", bot.Self.UserName)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := bot.GetUpdatesChan(u)
	for {
		select {
		case <-ctx.Done(): return
		case update := <-updates:
			if update.Message != nil { app.handleMessage(update.Message) }
			if update.CallbackQuery != nil { app.handleCallback(update.CallbackQuery) }
		}
	}
}

func runSendAudioDigest(args []string) error {
	fs := flag.NewFlagSet("send-audio-digest", flag.ContinueOnError)
	audioPath := fs.String("audio", "", "Path to OGG audio file")
	articlesPath := fs.String("articles-json", "", "Path to JSON array of digest articles")
	chatID := fs.Int64("chat-id", allowedTelegramUserID, "Telegram chat id")
	if err := fs.Parse(args); err != nil { return err }
	if *audioPath == "" || *articlesPath == "" { return fmt.Errorf("--audio and --articles-json are required") }

	token, err := getTelegramToken()
	if err != nil { return err }
	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil { return err }

	voice := tgbotapi.NewVoice(*chatID, tgbotapi.FilePath(*audioPath))
	if _, err := bot.Send(voice); err != nil { return fmt.Errorf("send voice: %w", err) }

	data, err := os.ReadFile(*articlesPath)
	if err != nil { return err }
	var articles []digestArticle
	if err := json.Unmarshal(data, &articles); err != nil { return err }
	if len(articles) == 0 { return fmt.Errorf("no articles in json") }

	lines := make([]string, 0, len(articles)+1)
	ids := make([]string, 0, len(articles))
	lines = append(lines, "Статьи из аудио-дайджеста:")
	for i, a := range articles {
		lines = append(lines, fmt.Sprintf("%d. %s — %s", i+1, a.Title, cleanURL(a.URL)))
		ids = append(ids, strconv.FormatInt(a.ID, 10))
	}
	msg := tgbotapi.NewMessage(*chatID, strings.Join(lines, "\n"))
	msg.DisableWebPagePreview = true
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("✅ Отметить все как прочитанные", "mark_read:"+strings.Join(ids, ",")),
	))
	_, err = bot.Send(msg)
	return err
}

func (a *app) handleMessage(msg *tgbotapi.Message) {
	if msg.From == nil || msg.From.ID != allowedTelegramUserID { a.sendText(msg.Chat.ID, "Unauthorized."); return }
	text := strings.TrimSpace(msg.Text)
	switch text {
	case "/start", "/menu": a.sendMenu(msg.Chat.ID)
	case "/new", "/top", "📰 Что нового": a.sendDigest(msg.Chat.ID, "", false)
	case "/next", "➡️ Следующие 10": a.sendDigest(msg.Chat.ID, "", true)
	case "/mark", "✅ Отметить текущие как прочитанные": _ = a.markCurrentBatchRead(msg.Chat.ID)
	case "/categories", "🗂 Категории": a.sendCategoryMenu(msg.Chat.ID)
	default:
		if strings.HasPrefix(text, "/cat ") {
			cat := strings.TrimSpace(strings.TrimPrefix(text, "/cat "))
			if !model.IsValidCategory(cat) {
				a.sendText(msg.Chat.ID, "Неизвестная категория. Нажми /categories.")
				return
			}
			a.sendDigest(msg.Chat.ID, cat, false)
			return
		}
		a.sendMenu(msg.Chat.ID)
	}
}

func (a *app) handleCallback(q *tgbotapi.CallbackQuery) {
	if q.From.ID != allowedTelegramUserID { a.answerCallback(q.ID, "Unauthorized"); return }
	data := q.Data
	chatID := q.Message.Chat.ID
	if data == "mark_read:current" { _ = a.markCurrentBatchRead(chatID); a.answerCallback(q.ID, "Отмечено как прочитанное"); return }
	if strings.HasPrefix(data, "mark_read:") { _ = a.markIDsRead(parseIDs(strings.TrimPrefix(data, "mark_read:"))); a.answerCallback(q.ID, "Отмечено как прочитанное"); return }
	if data == "digest_next" { a.answerCallback(q.ID, "Показываю дальше"); a.sendDigest(chatID, a.currentCategory(chatID), true); return }
	if data == "go_categories" { _ = a.markCurrentBatchRead(chatID); a.answerCallback(q.ID, "Категории"); a.sendCategoryMenu(chatID); return }
	if data == "digest_current" { a.answerCallback(q.ID, "Показываю новости"); a.sendDigest(chatID, a.currentCategory(chatID), false); return }
	if data == "mark_current" { a.answerCallback(q.ID, "Текущий блок отмечен"); _ = a.markCurrentBatchRead(chatID); return }
	if data == "cat_all" { a.answerCallback(q.ID, "Все категории"); a.sendDigest(chatID, "", false); return }
	if strings.HasPrefix(data, "cat:") {
		cat := strings.TrimPrefix(data, "cat:")
		if !model.IsValidCategory(cat) { a.answerCallback(q.ID, "Неизвестная категория"); return }
		label, _ := model.CategoryLabel[cat]
		emoji, _ := model.CategoryEmoji[cat]
		a.answerCallback(q.ID, emoji+" "+label)
		a.sendDigest(chatID, cat, false)
		return
	}
}

func (a *app) currentCategory(chatID int64) string {
	a.mu.Lock(); defer a.mu.Unlock()
	if s, ok := a.batches[chatID]; ok { return s.Category }
	return ""
}

func (a *app) sendMenu(chatID int64) {
	msg := tgbotapi.NewMessage(chatID, "donews_bot готов. Выбирай:")
	msg.ReplyMarkup = tgbotapi.NewReplyKeyboard(
		tgbotapi.NewKeyboardButtonRow(tgbotapi.NewKeyboardButton("📰 Что нового"), tgbotapi.NewKeyboardButton("🗂 Категории")),
		tgbotapi.NewKeyboardButtonRow(tgbotapi.NewKeyboardButton("➡️ Следующие 10"), tgbotapi.NewKeyboardButton("✅ Отметить текущие как прочитанные")),
	)
	_, _ = a.bot.Send(msg)
}

func (a *app) sendCategoryMenu(chatID int64) {
	counts, err := a.db.CountUnreadByCategory()
	if err != nil { a.sendText(chatID, fmt.Sprintf("Ошибка подсчёта: %v", err)); return }
	totalUnread := 0
	for _, n := range counts { totalUnread += n }
	rows := make([][]tgbotapi.InlineKeyboardButton, 0, len(model.ValidCategories)/2+1)
	for _, c := range model.ValidCategories {
		emoji, _ := model.CategoryEmoji[c]
		label, _ := model.CategoryLabel[c]
		n := counts[c]
		text := fmt.Sprintf("%s (%d) %s", emoji, n, label)
		btn := tgbotapi.NewInlineKeyboardButtonData(text, "cat:"+c)
		// Pair with the previous row when we have an odd one to balance
		if n := len(rows); n > 0 && len(rows[n-1]) == 1 {
			rows[n-1] = append(rows[n-1], btn)
			continue
		}
		rows = append(rows, []tgbotapi.InlineKeyboardButton{btn})
	}
	rows = append(rows, tgbotapi.NewInlineKeyboardRow(tgbotapi.NewInlineKeyboardButtonData(fmt.Sprintf("📰 Все категории (%d)", totalUnread), "cat_all")))
	header := fmt.Sprintf("🗂 Выбери категорию (непрочитанных: %d):", totalUnread)
	msg := tgbotapi.NewMessage(chatID, header)
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(rows...)
	_, _ = a.bot.Send(msg)
}

func (a *app) sendDigest(chatID int64, category string, advance bool) {
	if advance { _ = a.markCurrentBatchRead(chatID) }
	articles, _, err := controller.GetArticles(a.db, false, "", true)
	if err != nil { a.sendText(chatID, fmt.Sprintf("Ошибка чтения статей: %v", err)); return }
	unread := make([]model.Article, 0, len(articles))
	for _, article := range articles {
		if !article.IsRead { unread = append(unread, article) }
	}
	if category != "" {
		filtered := unread[:0]
		for _, article := range unread {
			r, _ := a.db.GetArticleRatingByArticleID(article.ID)
			if r != nil && r.Category == category { filtered = append(filtered, article) }
		}
		unread = filtered
	}
	if len(unread) == 0 {
		if category != "" {
			label, _ := model.CategoryLabel[category]
			emoji, _ := model.CategoryEmoji[category]
			a.sendText(chatID, fmt.Sprintf("В категории %s %s нет непрочитанных.", emoji, label))
		} else {
			a.sendText(chatID, "Новых статей нет.")
		}
		return
	}
	batch := unread
	if len(batch) > 10 { batch = batch[:10] }
	ids := make([]int64, 0, len(batch))
	lines := make([]string, 0, len(batch)+2)
	header := fmt.Sprintf("📰 Дайджест — %d из %d", len(batch), len(unread))
	if category != "" {
		emoji, _ := model.CategoryEmoji[category]
		label, _ := model.CategoryLabel[category]
		header = fmt.Sprintf("📰 %s %s — %d из %d", emoji, label, len(batch), len(unread))
	}
	lines = append(lines, header, "")
	for i := len(batch) - 1; i >= 0; i-- {
		article := batch[i]
		rating, _ := a.db.GetArticleRatingByArticleID(article.ID)
		score := "?"
		if rating != nil {
			if rating.UserScore != nil { score = strconv.Itoa(*rating.UserScore) } else if rating.AssistantScore != nil { score = strconv.Itoa(*rating.AssistantScore) }
		}
		catHint := ""
		if rating != nil && rating.Category != "" {
			e, _ := model.CategoryEmoji[rating.Category]
			catHint = fmt.Sprintf(" %s", e)
		}
		lines = append(lines, fmt.Sprintf("#%d [%s/10]%s %s — %s", article.ID, score, catHint, article.Title, cleanURL(article.URL)))
		ids = append(ids, article.ID)
	}
	a.mu.Lock(); a.batches[chatID] = batchState{ArticleIDs: ids, Category: category}; a.mu.Unlock()
	msg := tgbotapi.NewMessage(chatID, strings.Join(lines, "\n"))
	msg.DisableWebPagePreview = true
	var row []tgbotapi.InlineKeyboardButton
	if len(unread) > 10 {
		row = []tgbotapi.InlineKeyboardButton{
			tgbotapi.NewInlineKeyboardButtonData("✅ Отметить все как прочитанные", "mark_read:current"),
			tgbotapi.NewInlineKeyboardButtonData("➡️ Следующие 10", "digest_next"),
		}
	} else {
		row = []tgbotapi.InlineKeyboardButton{
			tgbotapi.NewInlineKeyboardButtonData("✅ Отметить все как прочитанные", "mark_read:current"),
			tgbotapi.NewInlineKeyboardButtonData("🗂 Перейти к категориям", "go_categories"),
		}
	}
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(row)
	_, _ = a.bot.Send(msg)
}

func (a *app) markCurrentBatchRead(chatID int64) error { a.mu.Lock(); state, ok := a.batches[chatID]; a.mu.Unlock(); if !ok || len(state.ArticleIDs) == 0 { return nil }; return a.markIDsRead(state.ArticleIDs) }
func (a *app) markIDsRead(ids []int64) error { for _, id := range ids { if _, err := controller.MarkArticleRead(a.db, id); err != nil { return err } }; return nil }
func (a *app) sendText(chatID int64, text string) { _, _ = a.bot.Send(tgbotapi.NewMessage(chatID, text)) }
func (a *app) answerCallback(id, text string) { _, _ = a.bot.Request(tgbotapi.NewCallback(id, text)) }

func parseIDs(s string) []int64 { parts := strings.Split(s, ","); out := make([]int64, 0, len(parts)); for _, p := range parts { if v, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64); err == nil { out = append(out, v) } }; return out }
func joinIDs(ids []int64) string { parts := make([]string, 0, len(ids)); for _, id := range ids { parts = append(parts, strconv.FormatInt(id, 10)) }; return strings.Join(parts, ",") }
func cleanURL(u string) string { if parsed, err := url.Parse(u); err == nil { parsed.RawQuery = ""; return parsed.String() }; if idx := strings.Index(u, "?"); idx >= 0 { return u[:idx] }; return u }

func getTelegramToken() (string, error) {
	if token := strings.TrimSpace(os.Getenv("BLOGWATCHER_TELEGRAM_TOKEN")); token != "" { return token, nil }
	cmd := exec.Command("bash", "-lc", fmt.Sprintf("export $(cat ~/.config/openclaw/env) >/dev/null 2>&1; bws secret get %s --output json", telegramTokenSecretID))
	out, err := cmd.Output(); if err != nil { return "", fmt.Errorf("failed to read token from bws secret %s: %w", telegramTokenSecretID, err) }
	var payload struct{ Value string `json:"value"` }
	if err := json.Unmarshal(out, &payload); err != nil { return "", fmt.Errorf("parse bws json: %w", err) }
	if strings.TrimSpace(payload.Value) == "" { return "", fmt.Errorf("empty token from bws") }
	return strings.TrimSpace(payload.Value), nil
}

func init() { time.Local = time.UTC; sort.Ints([]int{}) }
