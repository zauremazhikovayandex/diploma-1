package handlers

import (
	"diploma-1/internal/auth"
	"diploma-1/internal/dao"
	"diploma-1/internal/services"
	"diploma-1/pkg/utils"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ---- простейший глобальный minute-window rate limiter ----
var (
	rlMu       sync.Mutex
	rlWindowTs time.Time
	rlCount    int
)

func (a *API) GetWithdrawals(c *gin.Context) {
	// Авторизация
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}

	// User_id по login
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), a.db, login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	out, err := services.GetWithdrawals(c.Request.Context(), a.db, userID)

	if errors.Is(err, services.ErrWithdrawDBError) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db error"})
	}

	if errors.Is(err, services.ErrOrdersNoContent) {
		c.Status(http.StatusNoContent) // 204
	}

	c.JSON(http.StatusOK, out)
}

func (a *API) PostWithdraw(c *gin.Context) {
	// Авторизация
	login, ok := auth.GetLoginFromCtx(c)
	if !ok || login == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
		return
	}
	userID, err := dao.GetUserIDByLogin(c.Request.Context(), a.db, login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	// Вход
	var in services.WithdrawIn
	if err := c.ShouldBindJSON(&in); err != nil {
		// по ТЗ 422 только за номер заказа; за кривой JSON вернём 500/400?
		// В других эндпоинтах мы давали 400 за неверный формат — оставим 400.
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request"})
		return
	}
	in.Order = strings.TrimSpace(in.Order)
	if in.Order == "" || !utils.IsAllDigits(in.Order) || !utils.LuhnValid(in.Order) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid order number"})
		return
	}
	if in.Sum <= 0 {
		// формально ТЗ не описывает эту ветку, но отрицательные/нулевые суммы недопустимы
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid sum"})
		return
	}

	statusCode, err := services.PostWithdraw(c.Request.Context(), a.db, userID, in)

	if statusCode == http.StatusOK {
		c.JSON(statusCode, gin.H{"status": "ok"})
	} else {
		c.JSON(statusCode, gin.H{"error": err.Error()})
	}
}
