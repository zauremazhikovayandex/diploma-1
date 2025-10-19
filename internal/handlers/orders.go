package handlers

import (
	"bytes"
	"diploma-1/internal/auth"
	"diploma-1/internal/dao"
	"diploma-1/internal/services"
	"diploma-1/pkg/utils"
	"errors"
	"github.com/gin-gonic/gin"
	"net/http"
	"strings"
)

func (a *API) GetOrders(c *gin.Context) {
	// Авторизован ли пользователь (middleware проставляет login)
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

	out, err := services.GetOrders(c.Request.Context(), a.db, userID)

	if errors.Is(err, services.ErrOrdersDBError) {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "db error"})
	}

	if errors.Is(err, services.ErrOrdersNoContent) {
		c.Status(http.StatusNoContent) // 204
	}

	c.JSON(http.StatusOK, out)
}

func (a *API) PostOrders(c *gin.Context) {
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

	if !utils.IsAllDigits(order) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid order number format"}) // 422
		return
	}

	if !utils.LuhnValid(order) {
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": "invalid order number luhn"}) // 422
		return
	}

	userID, err := dao.GetUserIDByLogin(c.Request.Context(), a.db, login)
	if err != nil || userID == 0 {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to resolve user"})
		return
	}

	statusCode, err := services.PostOrders(c.Request.Context(), a.db, order, userID)

	if statusCode == http.StatusInternalServerError {
		c.JSON(statusCode, gin.H{"error": "failed to check existing order"})
	} else {
		c.Status(statusCode)
	}
}
