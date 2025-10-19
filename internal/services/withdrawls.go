package services

import (
	"context"
	"diploma-1/pkg/db"
	"diploma-1/pkg/utils"
	"errors"
	"net/http"
	"time"
)

type WithdrawIn struct {
	Order string  `json:"order" binding:"required"`
	Sum   float64 `json:"sum"   binding:"required"`
}

type withdrawalOut struct {
	Order       string  `json:"order"`
	Sum         float64 `json:"sum"`
	ProcessedAt string  `json:"processed_at"` // RFC3339
}

var (
	ErrWithdrawDBError   = errors.New("db error")
	ErrWithdrawNoContent = errors.New("no content")
)

func GetWithdrawals(c context.Context, conn *db.SqlConnection, userID int64) ([]withdrawalOut, error) {

	out := make([]withdrawalOut, 0)

	rows, err := db.ExecuteDBQueryAll(
		c, conn,
		`SELECT order_number, amount, processed_at
		   FROM withdrawals
		  WHERE user_id = $1
		  ORDER BY processed_at DESC`,
		userID,
	)
	if err != nil {
		return out, ErrWithdrawDBError
	}
	if len(rows) == 0 {
		return out, ErrWithdrawNoContent
	}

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
		item.Sum = utils.AnyToFloat64(r[1])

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
	return out, nil
}

func PostWithdraw(c context.Context, conn *db.SqlConnection, userID int64, in WithdrawIn) (int, error) {
	// начинаем транзакцию с таймаутом пула
	tx, err := conn.PgSql.Begin(c)
	if err != nil {
		return http.StatusInternalServerError, errors.New("tx begin failed")
	}
	defer func() { _ = tx.Rollback(c) }() // безопасный откат

	// Идемпотентность: если такой order уже списан этим же юзером — OK (200)
	row := tx.QueryRow(c,
		`SELECT user_id, amount FROM withdrawals WHERE order_number = $1`, in.Order)
	var existingUID int64
	var existingAmount float64
	scanErr := row.Scan(&existingUID, &existingAmount)
	if scanErr == nil {
		if existingUID == userID {
			// тот же пользователь уже регистрировал это списание — считаем успехом
			if commitErr := tx.Commit(c); commitErr != nil {
				return http.StatusInternalServerError, errors.New("tx commit failed")
			}
			return http.StatusOK, nil
		}
		// другой пользователь уже использовал этот номер заказа — по ТЗ ближайший код 422
		return http.StatusUnprocessableEntity, errors.New("order number already used")
	}

	// Гарантируем наличие строки в balances
	_, err = tx.Exec(c,
		`INSERT INTO balances(user_id, current, withdrawn)
		 VALUES ($1, 0, 0)
		 ON CONFLICT (user_id) DO NOTHING`,
		userID)
	if err != nil {
		return http.StatusInternalServerError, errors.New("ensure balance failed")
	}

	// Проверяем достаточность средств и сразу резервируем (UPDATE ... WHERE current >= sum)
	// Возвращаем новое значение для валидации/отладки при необходимости
	cmd, err := tx.Exec(c,
		`UPDATE balances
		    SET current = current - $2,
		        withdrawn = withdrawn + $2,
		        updated_at = $3
		  WHERE user_id = $1
		    AND current >= $2`,
		userID, in.Sum, time.Now())
	if err != nil {
		return http.StatusInternalServerError, errors.New("balance update failed")
	}
	if cmd.RowsAffected() == 0 {
		return http.StatusPaymentRequired, errors.New("insufficient funds") //402
	}

	// Пишем withdrawal (уникальный order_number защитит от дублей)
	_, err = tx.Exec(c,
		`INSERT INTO withdrawals(user_id, order_number, amount, processed_at)
		  VALUES ($1, $2, $3, $4)`,
		userID, in.Order, in.Sum, time.Now())
	if err != nil {
		// если тут конфликт уникальности (параллельная гонка):
		// достанем владельца и вернём 200, если это тот же юзер, либо 422 — если другой.
		var ownerID int64
		r := tx.QueryRow(c,
			`SELECT user_id FROM withdrawals WHERE order_number = $1`, in.Order)
		if e2 := r.Scan(&ownerID); e2 == nil {
			if ownerID == userID {
				// уже записали параллельно — ок
				if commitErr := tx.Commit(c); commitErr != nil {
					return http.StatusInternalServerError, errors.New("tx commit failed")
				}
				return http.StatusOK, nil
			}
			// откатываем списание, так как заказ оказался чужим
			_, _ = tx.Exec(c,
				`UPDATE balances
				    SET current = current + $2,
				        withdrawn = withdrawn - $2,
				        updated_at = $3
				  WHERE user_id = $1`,
				userID, in.Sum, time.Now())
			return http.StatusUnprocessableEntity, errors.New("order number already used")
		}
		return http.StatusInternalServerError, errors.New("withdraw insert failed")
	}

	// Коммит
	if err := tx.Commit(c); err != nil {
		return http.StatusInternalServerError, errors.New("tx commit failed")
	}
	return http.StatusOK, nil
}
