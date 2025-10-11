package handlers

import (
	"bytes"
	"diploma-1/internal/auth"
	"diploma-1/internal/dao"
	"diploma-1/pkg/config"
	"diploma-1/pkg/db"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/gin-gonic/gin"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

func GetHealthCheck(ctx *gin.Context) {
	ctx.JSON(http.StatusOK, "OK")
}

type orderOut struct {
	Number     string   `json:"number"`
	Status     string   `json:"status"`
	Accrual    *float64 `json:"accrual,omitempty"` // отсутствует, если NULL
	UploadedAt string   `json:"uploaded_at"`       // RFC3339
}

func GetOrders(c *gin.Context) {
	// Авторизован ли пользователь (middleware проставляет login)
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	// user_id по login
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	// Выборка заказов пользователя: новые → старые
	rows, err := db.ExecuteDBQueryAll(
		c.Request.Context(),
		`SELECT number, status, accrual, uploaded_at
		   FROM orders
		  WHERE user_id = $1
		  ORDER BY uploaded_at DESC`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db error"})
		return
	}
	if len(rows) == 0 {
		c.Status(http.StatusNoContent) // 204
		return
	}

	out := make([]orderOut, 0, len(rows))
	for _, r := range rows {
		var item orderOut

		// number
		if v, ok := r[0].(string); ok {
			item.Number = v
		} else if b, ok := r[0].([]byte); ok {
			item.Number = string(b)
		}

		// status
		if v, ok := r[1].(string); ok {
			item.Status = v
		} else if b, ok := r[1].([]byte); ok {
			item.Status = string(b)
		}

		// accrual (NULL → omit)
		switch v := r[2].(type) {
		case nil:
			item.Accrual = nil
		case float64:
			item.Accrual = &v
		case float32:
			f := float64(v)
			item.Accrual = &f
		case int64:
			f := float64(v)
			item.Accrual = &f
		case int32:
			f := float64(v)
			item.Accrual = &f
		case []byte:
			if f, e := strconv.ParseFloat(string(v), 64); e == nil {
				item.Accrual = &f
			}
		case string:
			if f, e := strconv.ParseFloat(v, 64); e == nil {
				item.Accrual = &f
			}
		}

		// uploaded_at → RFC3339
		switch v := r[3].(type) {
		case time.Time:
			item.UploadedAt = v.Format(time.RFC3339)
		case string:
			// на всякий случай — парснём и приведём к RFC3339
			if t, e := time.Parse(time.RFC3339, v); e == nil {
				item.UploadedAt = t.Format(time.RFC3339)
			} else {
				// fallback — если БД вернула уже валидную строку
				item.UploadedAt = v
			}
		case []byte:
			s := string(v)
			if t, e := time.Parse(time.RFC3339, s); e == nil {
				item.UploadedAt = t.Format(time.RFC3339)
			} else {
				item.UploadedAt = s
			}
		default:
			// если тип неожиданный — текущее время как крайний fallback
			item.UploadedAt = time.Now().Format(time.RFC3339)
		}

		out = append(out, item)
	}

	c.JSON(http.StatusOK, out)
}

type balanceOut struct {
	Current   float64 `json:"current"`
	Withdrawn float64 `json:"withdrawn"`
}

func GetBalance(c *gin.Context) {
	// 1) Авторизация
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	// 2) user_id по login
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	// 3) Читаем баланс (если нет — считаем 0/0)
	row, err := db.ExecuteDBQuery(
		c.Request.Context(),
		`SELECT current, withdrawn
		   FROM balances
		  WHERE user_id = $1
		  LIMIT 1`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db error"})
		return
	}

	out := balanceOut{Current: 0, Withdrawn: 0}
	if row != nil {
		out.Current = anyToFloat64(row[0])
		out.Withdrawn = anyToFloat64(row[1])
	}

	c.JSON(http.StatusOK, out)
}

// универсальный парсер numeric → float64
func anyToFloat64(v any) float64 {
	switch t := v.(type) {
	case nil:
		return 0
	case float64:
		return t
	case float32:
		return float64(t)
	case int64:
		return float64(t)
	case int32:
		return float64(t)
	case int:
		return float64(t)
	case uint64:
		return float64(t)
	case uint32:
		return float64(t)
	case []byte:
		if f, err := strconv.ParseFloat(string(t), 64); err == nil {
			return f
		}
	case string:
		if f, err := strconv.ParseFloat(t, 64); err == nil {
			return f
		}
	}
	return 0
}

type withdrawalOut struct {
	Order       string  `json:"order"`
	Sum         float64 `json:"sum"`
	ProcessedAt string  `json:"processed_at"` // RFC3339
}

func GetWithdrawals(c *gin.Context) {
	// 1) Авторизация
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	// 2) user_id по login
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	// 3) Выборка списаний пользователя: новые → старые
	rows, err := db.ExecuteDBQueryAll(
		c.Request.Context(),
		`SELECT order_number, amount, processed_at
		   FROM withdrawals
		  WHERE user_id = $1
		  ORDER BY processed_at DESC`,
		userID,
	)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db error"})
		return
	}
	if len(rows) == 0 {
		c.Status(http.StatusNoContent) // 204
		return
	}

	// 4) Преобразование к ответу
	out := make([]withdrawalOut, 0, len(rows))
	for _, r := range rows {
		var item withdrawalOut

		// order
		switch v := r[0].(type) {
		case string:
			item.Order = v
		case []byte:
			item.Order = string(v)
		}

		// sum
		item.Sum = anyToFloat64(r[1])

		// processed_at -> RFC3339
		switch v := r[2].(type) {
		case time.Time:
			item.ProcessedAt = v.Format(time.RFC3339)
		case string:
			if t, e := time.Parse(time.RFC3339, v); e == nil {
				item.ProcessedAt = t.Format(time.RFC3339)
			} else {
				item.ProcessedAt = v
			}
		case []byte:
			s := string(v)
			if t, e := time.Parse(time.RFC3339, s); e == nil {
				item.ProcessedAt = t.Format(time.RFC3339)
			} else {
				item.ProcessedAt = s
			}
		default:
			item.ProcessedAt = time.Now().Format(time.RFC3339)
		}

		out = append(out, item)
	}

	c.JSON(http.StatusOK, out)
}

func PostRegister(ctx *gin.Context) {
	var req auth.LoginRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	if err := auth.CreateUser(ctx.Request.Context(), req.Login, req.Password); err != nil {
		if errors.Is(err, auth.ErrLoginExists) {
			ctx.JSON(http.StatusConflict, gin.H{"error": "login already exists"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	if _, err := auth.SetTokenCookie(ctx, ctx.Writer, req.Login); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "token generation failed"})
		return
	}

	//  200 — «пользователь успешно зарегистрирован и аутентифицирован»
	ctx.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func PostLogin(ctx *gin.Context) {
	var req auth.LoginRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}

	// Проверяем логин/пароль
	if err := auth.AuthenticateUser(ctx.Request.Context(), req.Login, req.Password); err != nil {
		if errors.Is(err, auth.ErrInvalidCredentials) {
			ctx.JSON(http.StatusUnauthorized, gin.H{"error": "invalid login or password"})
			return
		}
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
		return
	}

	// Устанавливаем cookie и дублируем токен в Authorization ответа
	if _, err := auth.SetTokenCookie(ctx, ctx.Writer, req.Login); err != nil {
		ctx.JSON(http.StatusInternalServerError, gin.H{"error": "token generation failed"})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{"status": "OK"})
}

func PostOrders(c *gin.Context) {
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || strings.TrimSpace(login) == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	ct := c.GetHeader("Content-Type")
	if ct == "" || !strings.HasPrefix(strings.ToLower(ct), "text/plain") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid content type"})
		return
	}

	raw, err := c.GetRawData()
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}

	order := strings.TrimSpace(string(bytes.TrimSpace(raw)))
	if order == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "empty order number"})
		return
	}

	if !isAllDigits(order) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid order number format"}) // 422
		return
	}

	if !luhnValid(order) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid order number luhn"}) // 422
		return
	}

	userID, err := dao.GetUserIDByLogin(c.Request.Context(), login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	_, err = db.ExecuteDBExec(c.Request.Context(),
		"INSERT INTO orders (number, user_id, status) VALUES ($1, $2, 'NEW')",
		order, userID,
	)
	if err == nil {
		c.Status(http.StatusAccepted) // 202
		return
	}

	row, selErr := db.ExecuteDBQuery(c.Request.Context(),
		"SELECT user_id FROM orders WHERE number = $1",
		order,
	)
	if selErr != nil || row == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to check existing order"})
		return
	}
	existingUID := anyToInt64(row[0])

	if existingUID == userID {
		c.Status(http.StatusOK) // 200
		return
	}
	c.Status(http.StatusConflict) // 409
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return true
}

// Luhn check: true если корректен
func luhnValid(s string) bool {
	var sum int
	alt := false
	// справа налево
	for i := len(s) - 1; i >= 0; i-- {
		d := int(s[i] - '0')
		if d < 0 || d > 9 {
			return false
		}
		if alt {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		alt = !alt
	}
	return sum%10 == 0
}

func anyToInt64(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int32:
		return int64(t)
	case int:
		return int64(t)
	case uint64:
		return int64(t)
	case uint32:
		return int64(t)
	case string:
		if x, err := strconv.ParseInt(t, 10, 64); err == nil {
			return x
		}
	}
	return 0
}

type withdrawIn struct {
	Order string  `json:"order" binding:"required"`
	Sum   float64 `json:"sum"   binding:"required"`
}

func PostWithdraw(c *gin.Context) {
	// 1) Авторизация
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	// 2) Вход
	var in withdrawIn
	if err := c.ShouldBindJSON(&in); err != nil {
		// по ТЗ 422 только за номер заказа; за кривой JSON вернём 500/400?
		// В других эндпоинтах мы давали 400 за неверный формат — оставим 400.
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	in.Order = strings.TrimSpace(in.Order)
	if in.Order == "" || !isAllDigits(in.Order) || !luhnValid(in.Order) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid order number"})
		return
	}
	if in.Sum <= 0 {
		// формально ТЗ не описывает эту ветку, но отрицательные/нулевые суммы недопустимы
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid sum"})
		return
	}

	// 3) Транзакция: проверка средств, списание, запись в withdrawals
	conn, err := db.SqlInstance()
	if err != nil || conn == nil || conn.PgSql == nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db not ready"})
		return
	}

	// начинаем транзакцию с таймаутом пула
	tx, err := conn.PgSql.Begin(c.Request.Context())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "tx begin failed"})
		return
	}
	defer func() { _ = tx.Rollback(c.Request.Context()) }() // безопасный откат

	// 3.1) Идемпотентность: если такой order уже списан этим же юзером — OK (200)
	row := tx.QueryRow(c.Request.Context(),
		`SELECT user_id, amount FROM withdrawals WHERE order_number = $1`, in.Order)
	var existingUID int64
	var existingAmount float64
	scanErr := row.Scan(&existingUID, &existingAmount)
	if scanErr == nil {
		if existingUID == userID {
			// тот же пользователь уже регистрировал это списание — считаем успехом
			if commitErr := tx.Commit(c.Request.Context()); commitErr != nil {
				c.JSON(http.StatusInternalServerError, gin.H{"error": "tx commit failed"})
				return
			}
			c.JSON(http.StatusOK, gin.H{"status": "ok"})
			return
		}
		// другой пользователь уже использовал этот номер заказа — по ТЗ ближайший код 422
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "order number already used"})
		return
	}

	// 3.2) Гарантируем наличие строки в balances
	_, err = tx.Exec(c.Request.Context(),
		`INSERT INTO balances(user_id, current, withdrawn)
		 VALUES ($1, 0, 0)
		 ON CONFLICT (user_id) DO NOTHING`,
		userID)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "ensure balance failed"})
		return
	}

	// 3.3) Проверяем достаточность средств и сразу резервируем (UPDATE ... WHERE current >= sum)
	// Возвращаем новое значение для валидации/отладки при необходимости
	cmd, err := tx.Exec(c.Request.Context(),
		`UPDATE balances
		    SET current = current - $2,
		        withdrawn = withdrawn + $2,
		        updated_at = $3
		  WHERE user_id = $1
		    AND current >= $2`,
		userID, in.Sum, time.Now())
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "balance update failed"})
		return
	}
	if cmd.RowsAffected() == 0 {
		c.JSON(http.StatusPaymentRequired, gin.H{"error": "insufficient funds"}) // 402
		return
	}

	// 3.4) Пишем withdrawal (уникальный order_number защитит от дублей)
	_, err = tx.Exec(c.Request.Context(),
		`INSERT INTO withdrawals(user_id, order_number, amount, processed_at)
		  VALUES ($1, $2, $3, $4)`,
		userID, in.Order, in.Sum, time.Now())
	if err != nil {
		// если тут конфликт уникальности (параллельная гонка):
		// достанем владельца и вернём 200, если это тот же юзер, либо 422 — если другой.
		var ownerID int64
		r := tx.QueryRow(c.Request.Context(),
			`SELECT user_id FROM withdrawals WHERE order_number = $1`, in.Order)
		if e2 := r.Scan(&ownerID); e2 == nil {
			if ownerID == userID {
				// уже записали параллельно — ок
				if commitErr := tx.Commit(c.Request.Context()); commitErr != nil {
					c.JSON(http.StatusInternalServerError, gin.H{"error": "tx commit failed"})
					return
				}
				c.JSON(http.StatusOK, gin.H{"status": "ok"})
				return
			}
			// откатываем списание, так как заказ оказался чужим
			_, _ = tx.Exec(c.Request.Context(),
				`UPDATE balances
				    SET current = current + $2,
				        withdrawn = withdrawn - $2,
				        updated_at = $3
				  WHERE user_id = $1`,
				userID, in.Sum, time.Now())
			c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "order number already used"})
			return
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": "withdraw insert failed"})
		return
	}

	// 3.5) Коммит
	if err := tx.Commit(c.Request.Context()); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "tx commit failed"})
		return
	}

	// 4) Успех
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// ---- простейший глобальный minute-window rate limiter ----
var (
	rlMu       sync.Mutex
	rlWindowTs time.Time
	rlCount    int
)

// return true if allowed, else false and retryAfter seconds
func allowRequest() (bool, int) {
	rlMu.Lock()
	defer rlMu.Unlock()

	now := time.Now().UTC()
	window := now.Truncate(time.Minute)
	if rlWindowTs.IsZero() || !window.Equal(rlWindowTs) {
		rlWindowTs = window
		rlCount = 0
	}
	limit := config.AppConfig.AccrualRPM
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

// --- ответ внешнего сервиса ---
type accrualResp struct {
	Order   string   `json:"order"`
	Status  string   `json:"status"`
	Accrual *float64 `json:"accrual,omitempty"`
}

// GET /api/orders/:number
func GetAccrualByNumber(c *gin.Context) {
	// 1) лимитирование
	if ok, retry := allowRequest(); !ok {
		c.Header("Retry-After", strconv.Itoa(retry))
		c.Data(http.StatusTooManyRequests, "text/plain; charset=utf-8",
			[]byte(fmt.Sprintf("No more than %d requests per minute allowed", config.AppConfig.AccrualRPM)))
		return
	}

	number := strings.TrimSpace(c.Param("number"))
	if number == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "empty order number"})
		return
	}
	// по ТЗ валидация формального формата здесь не обязательна; при желании можно включить проверку цифр/Luhn.

	// 2) запрос во внешний сервис
	base := strings.TrimRight(config.AppConfig.AccrualBaseURL, "/")
	if base == "" {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "accrual base url not configured"})
		return
	}
	url := fmt.Sprintf("%s/api/orders/%s", base, number)

	client := &http.Client{Timeout: config.AppConfig.AccrualHTTPTimeout}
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
