package dao

import (
	"context"
	"diploma-1/pkg/db"
	"strconv"
)

func GetUserIDByLogin(ctx context.Context, conn *db.SqlConnection, login string) (int64, error) {
	row, err := db.ExecuteDBQuery(ctx, conn, "SELECT id FROM logins WHERE login=$1 LIMIT 1", login)
	if err != nil || row == nil {
		return 0, err
	}
	switch v := row[0].(type) {
	case int64:
		return v, nil
	case int32:
		return int64(v), nil
	case int:
		return int64(v), nil
	case uint64:
		return int64(v), nil
	case string:
		x, e := strconv.ParseInt(v, 10, 64)
		if e == nil {
			return x, nil
		}
	}
	return 0, nil
}
