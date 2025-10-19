package services

import (
	"context"
	"diploma-1/pkg/db"
	"diploma-1/pkg/utils"
	"errors"
)

type BalanceOut struct {
	Current   float64 `json:"current"`
	Withdrawn float64 `json:"withdrawn"`
}

var ErrBalanceDBError = errors.New("db error")

func GetBalance(c context.Context, conn *db.SqlConnection, userID int64) (BalanceOut, error) {
	// Читаем баланс (если нет — считаем 0/0)

	out := BalanceOut{Current: 0, Withdrawn: 0}
	row, err := db.ExecuteDBQuery(
		c, conn,
		`SELECT current, withdrawn
		   FROM balances
		  WHERE user_id = $1
		  LIMIT 1`,
		userID,
	)
	if err != nil {
		return out, ErrBalanceDBError
	}

	if row != nil {
		out.Current = utils.AnyToFloat64(row[0])
		out.Withdrawn = utils.AnyToFloat64(row[1])
	}
	return out, nil

}
