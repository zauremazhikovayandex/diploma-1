package handlers

import (
	"diploma-1/internal/auth"
	"diploma-1/internal/dao"
	"diploma-1/internal/services"
	"diploma-1/pkg/config"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// --- ответ внешнего сервиса ---
type accrualResp struct {
	Order   string   `json:"order"`
	Status  string   `json:"status"`
	Accrual *float64 `json:"accrual,omitempty"`
}

// return true if allowed, else false and retryAfter seconds
func allowRequest(cfg *config.Config) (bool, int) {
	rlMu.Lock()
	defer rlMu.Unlock()

	now := time.Now().UTC()
	window := now.Truncate(time.Minute)
	if rlWindowTs.IsZero() || !window.Equal(rlWindowTs) {
		rlWindowTs = window
		rlCount = 0
	}
	limit := cfg.AccrualRPM
	if limit <= 0 {
		limit = 60
	}
	if rlCount >= limit {
		// seconds until next minute
		retry := int(time.Until(rlWindowTs.Add(time.Minute)).Seconds())
		if retry < 1 {
			retry = 60
		}
		return false, retry
	}
	rlCount++
	return true, 0
}

// GetAccrualByNumber GET /api/orders/:number
func (a *API) GetAccrualByNumber(c *gin.Context) {
	// 1) лимитирование
	if ok, retry := allowRequest(a.cfg); !ok {
		c.Header("Retry-After", strconv.Itoa(retry))
		c.Data(http.StatusTooManyRequests, "text/plain; charset=utf-8",
			[]byte(fmt.Sprintf("No more than %d requests per minute allowed", a.cfg.AccrualRPM)))
		return
	}

	number := strings.TrimSpace(c.Param("number"))
	if number == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "empty order number"})
		return
	}
	// по ТЗ валидация формального формата здесь не обязательна; при желании можно включить проверку цифр/Luhn.

	// 2) запрос во внешний сервис
	base := strings.TrimRight(a.cfg.AccrualBaseURL, "/")
	if base == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "accrual base url not configured"})
		return
	}
	url := fmt.Sprintf("%s/api/orders/%s", base, number)

	client := &http.Client{Timeout: a.cfg.AccrualHTTPTimeout}
	req, err := http.NewRequestWithContext(c.Request.Context(), http.MethodGet, url, nil)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "request build failed"})
		return
	}
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "accrual service request failed"})
		return
	}
	defer resp.Body.Close()

	// 3) разбор статусов
	switch resp.StatusCode {
	case http.StatusNoContent: // 204 — заказ не зарегистрирован
		c.Status(http.StatusNoContent)
		return
	case http.StatusTooManyRequests: // 429 — пробрасываем
		retry := resp.Header.Get("Retry-After")
		if retry == "" {
			retry = "60"
		}
		c.Header("Retry-After", retry)
		b, _ := io.ReadAll(resp.Body)
		if len(b) == 0 {
			b = []byte("Too Many Requests")
		}
		c.Data(http.StatusTooManyRequests, "text/plain; charset=utf-8", b)
		return
	case http.StatusOK:
		// ok — читаем JSON
		var out accrualResp
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "read body failed"})
			return
		}
		if err := json.Unmarshal(body, &out); err != nil {
			c.JSON(http.StatusInternalServerError, gin.H{"error": "json decode failed"})
			return
		}
		// нормализуем: если ID в ответе пуст, подставим из запроса
		if strings.TrimSpace(out.Order) == "" {
			out.Order = number
		}
		// статус должен быть один из: REGISTERED/INVALID/PROCESSING/PROCESSED — доверяем внешнему сервису
		c.JSON(http.StatusOK, out)
		return
	default:
		// некоторые реализации отдают 404 вместо 204 — трактуем как 204 по смыслу
		if resp.StatusCode == http.StatusNotFound {
			c.Status(http.StatusNoContent)
			return
		}
		// Остальное — 500
		b, _ := io.ReadAll(resp.Body)
		msg := strings.TrimSpace(string(b))
		if msg == "" {
			msg = "accrual service error"
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": msg, "code": resp.StatusCode})
		return
	}
}

func (a *API) GetBalance(c *gin.Context) {
	// Авторизация
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	// user_id по login
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), a.db, login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	balanceOut, err := services.GetBalance(c.Request.Context(), a.db, userID)
	if errors.Is(err, services.ErrBalanceDBError) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db error"})
	} else {
		c.JSON(http.StatusOK, balanceOut)
	}
}
