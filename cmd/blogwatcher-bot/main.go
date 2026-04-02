package main

import (
	"context"
	"fmt"
	"log"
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
type batchState struct {
	ArticleIDs []int64
}

type app struct {
	bot    *tgbotapi.BotAPI
	db     *storage.Database
	mu     sync.Mutex
	batches map[int64]batchState
}

const telegramTokenSecretID = "c2fa64fa-65bc-4f03-b40d-b42000b1d176"
const allowedTelegramUserID int64 = 134228755

func main() {
	token, err := getTelegramToken()
	if err != nil {
		log.Fatalf("telegram token: %v", err)
	}

	db, err := storage.OpenDatabase("")
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	bot, err := tgbotapi.NewBotAPI(token)
	if err != nil {
		log.Fatalf("telegram bot init: %v", err)
	}

	app := &app{
		bot:     bot,
		db:      db,
		batches: make(map[int64]batchState),
	}

	log.Printf("blogwatcher-bot started as @%s", bot.Self.UserName)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 30
	updates := bot.GetUpdatesChan(u)

	for {
		select {
		case <-ctx.Done():
			return
		case update := <-updates:
			if update.Message != nil {
				app.handleMessage(update.Message)
			}
			if update.CallbackQuery != nil {
				app.handleCallback(update.CallbackQuery)
			}
		}
	}
}

func (a *app) handleMessage(msg *tgbotapi.Message) {
	if msg.From == nil || msg.From.ID != allowedTelegramUserID {
		a.sendText(msg.Chat.ID, "Unauthorized.")
		return
	}

	text := strings.TrimSpace(msg.Text)
	switch text {
	case "/start", "/menu":
		a.sendMenu(msg.Chat.ID)
	case "/new", "/top", "📰 Что нового":
		a.sendDigest(msg.Chat.ID, false)
	case "/next", "➡️ Следующие 10":
		a.sendDigest(msg.Chat.ID, true)
	case "/mark", "✅ Отметить текущие как прочитанные":
		a.markCurrentBatchRead(msg.Chat.ID)
	default:
		a.sendMenu(msg.Chat.ID)
	}
}

func (a *app) handleCallback(q *tgbotapi.CallbackQuery) {
	if q.From.ID != allowedTelegramUserID {
		a.answerCallback(q.ID, "Unauthorized")
		return
	}

	data := q.Data
	chatID := q.Message.Chat.ID

	if strings.HasPrefix(data, "mark_read:") {
		ids := parseIDs(strings.TrimPrefix(data, "mark_read:"))
		_ = a.markIDsRead(ids)
		a.answerCallback(q.ID, "Отмечено как прочитанное")
		return
	}

	if data == "digest_next" {
		a.answerCallback(q.ID, "Показываю дальше")
		a.sendDigest(chatID, true)
		return
	}

	if data == "digest_current" {
		a.answerCallback(q.ID, "Показываю новости")
		a.sendDigest(chatID, false)
		return
	}

	if data == "mark_current" {
		a.answerCallback(q.ID, "Текущий блок отмечен")
		a.markCurrentBatchRead(chatID)
		return
	}
}

func (a *app) sendMenu(chatID int64) {
	msg := tgbotapi.NewMessage(chatID, "donews_bot готов. Выбирай:")
	msg.ReplyMarkup = tgbotapi.NewReplyKeyboard(
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("📰 Что нового"),
			tgbotapi.NewKeyboardButton("➡️ Следующие 10"),
		),
		tgbotapi.NewKeyboardButtonRow(
			tgbotapi.NewKeyboardButton("✅ Отметить текущие как прочитанные"),
		),
	)
	_, _ = a.bot.Send(msg)
}

func (a *app) sendDigest(chatID int64, advance bool) {
	if advance {
		_ = a.markCurrentBatchRead(chatID)
	}

	articles, blogNames, err := controller.GetArticles(a.db, false, "", true)
	if err != nil {
		a.sendText(chatID, fmt.Sprintf("Ошибка чтения статей: %v", err))
		return
	}

	unread := make([]model.Article, 0, len(articles))
	for _, article := range articles {
		if !article.IsRead {
			unread = append(unread, article)
		}
	}

	if len(unread) == 0 {
		a.sendText(chatID, "Новых статей нет.")
		return
	}

	batch := unread
	if len(batch) > 10 {
		batch = batch[:10]
	}

	ids := make([]int64, 0, len(batch))
	lines := make([]string, 0, len(batch)+2)
	lines = append(lines, fmt.Sprintf("📰 Дайджест — %d из %d", len(batch), len(unread)), "")
	for _, article := range batch {
		rating, _ := a.db.GetArticleRatingByArticleID(article.ID)
		score := "?"
		if rating != nil {
			if rating.UserScore != nil {
				score = strconv.Itoa(*rating.UserScore)
			} else if rating.AssistantScore != nil {
				score = strconv.Itoa(*rating.AssistantScore)
			}
		}
		lines = append(lines, fmt.Sprintf("#%d [%s/10] %s — %s", article.ID, score, article.Title, cleanURL(article.URL)))
		ids = append(ids, article.ID)
		_ = blogNames
	}

	a.mu.Lock()
	a.batches[chatID] = batchState{ArticleIDs: ids}
	a.mu.Unlock()

	msg := tgbotapi.NewMessage(chatID, strings.Join(lines, "\n"))
	buttons := [][]tgbotapi.InlineKeyboardButton{tgbotapi.NewInlineKeyboardRow(
		tgbotapi.NewInlineKeyboardButtonData("✅ Отметить все как прочитанные", "mark_read:"+joinIDs(ids)),
		tgbotapi.NewInlineKeyboardButtonData("➡️ Следующие 10", "digest_next"),
	)}
	msg.ReplyMarkup = tgbotapi.NewInlineKeyboardMarkup(buttons...)
	_, _ = a.bot.Send(msg)
}

func (a *app) markCurrentBatchRead(chatID int64) error {
	a.mu.Lock()
	state, ok := a.batches[chatID]
	a.mu.Unlock()
	if !ok || len(state.ArticleIDs) == 0 {
		return nil
	}
	return a.markIDsRead(state.ArticleIDs)
}

func (a *app) markIDsRead(ids []int64) error {
	for _, id := range ids {
		_, err := controller.MarkArticleRead(a.db, id)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *app) sendText(chatID int64, text string) {
	msg := tgbotapi.NewMessage(chatID, text)
	_, _ = a.bot.Send(msg)
}

func (a *app) answerCallback(id, text string) {
	cfg := tgbotapi.NewCallback(id, text)
	_, _ = a.bot.Request(cfg)
}

func parseIDs(s string) []int64 {
	parts := strings.Split(s, ",")
	out := make([]int64, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.ParseInt(strings.TrimSpace(p), 10, 64)
		if err == nil {
			out = append(out, v)
		}
	}
	return out
}

func joinIDs(ids []int64) string {
	parts := make([]string, 0, len(ids))
	for _, id := range ids {
		parts = append(parts, strconv.FormatInt(id, 10))
	}
	return strings.Join(parts, ",")
}

func cleanURL(u string) string {
	if idx := strings.Index(u, "?"); idx >= 0 {
		return u[:idx]
	}
	return u
}

func getTelegramToken() (string, error) {
	if token := strings.TrimSpace(os.Getenv("BLOGWATCHER_TELEGRAM_TOKEN")); token != "" {
		return token, nil
	}

	cmd := exec.Command("bash", "-lc", fmt.Sprintf("export $(cat ~/.config/openclaw/env) >/dev/null 2>&1; bws secret get %s --output json", telegramTokenSecretID))
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("failed to read token from bws secret %s: %w", telegramTokenSecretID, err)
	}

	text := string(out)
	marker := "\"value\":"
	idx := strings.Index(text, marker)
	if idx < 0 {
		return "", fmt.Errorf("bws output missing value field")
	}
	valuePart := text[idx+len(marker):]
	firstQuote := strings.Index(valuePart, "\"")
	if firstQuote < 0 {
		return "", fmt.Errorf("bws output malformed (opening quote)")
	}
	valuePart = valuePart[firstQuote+1:]
	secondQuote := strings.Index(valuePart, "\"")
	if secondQuote < 0 {
		return "", fmt.Errorf("bws output malformed (closing quote)")
	}
	token := strings.TrimSpace(valuePart[:secondQuote])
	if token == "" {
		return "", fmt.Errorf("empty token from bws")
	}
	return token, nil
}

func init() {
	// Ensure deterministic sort of map-iteration-adjacent behavior if expanded later.
	time.Local = time.UTC
	sort.Ints([]int{})
}
