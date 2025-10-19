package services

import (
	"context"
	"diploma-1/pkg/db"
	"errors"
	"net/http"
	"strconv"
	"time"
)

type orderOut struct {
	Number     string   `json:"number"`
	Status     string   `json:"status"`
	Accrual    *float64 `json:"accrual,omitempty"` // отсутствует, если NULL
	UploadedAt string   `json:"uploaded_at"`       // RFC3339
}

var (
	ErrOrdersDBError   = errors.New("db error")
	ErrOrdersNoContent = errors.New("no content")
)

func GetOrders(c context.Context, conn *db.SqlConnection, userID int64) ([]orderOut, error) {

	out := make([]orderOut, 0)

	// Выборка заказов пользователя: новые → старые
	rows, err := db.ExecuteDBQueryAll(
		c, conn,
		`SELECT number, status, accrual, uploaded_at
		   FROM orders
		  WHERE user_id = $1
		  ORDER BY uploaded_at DESC`,
		userID,
	)
	if err != nil {
		return out, ErrOrdersDBError
	}
	if len(rows) == 0 {
		return out, ErrOrdersNoContent
	}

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
	return out, nil
}

func PostOrders(c context.Context, conn *db.SqlConnection, order string, userID int64) (int, error) {

	_, err := db.ExecuteDBExec(c, conn,
		"INSERT INTO orders (number, user_id, status) VALUES ($1, $2, 'NEW')",
		order, userID,
	)
	if err == nil {
		return http.StatusAccepted, nil
	}

	row, selErr := db.ExecuteDBQuery(c, conn,
		"SELECT user_id FROM orders WHERE number = $1",
		order,
	)
	if selErr != nil || row == nil {
		return http.StatusInternalServerError, selErr
	}
	existingUID := anyToInt64(row[0])

	if existingUID == userID {
		return http.StatusOK, nil
	}
	return http.StatusConflict, nil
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
