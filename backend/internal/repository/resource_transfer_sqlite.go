//go:build cgo

package repository

import (
	"errors"

	"github.com/mattn/go-sqlite3"
)

func transferSQLiteBusy(err error) bool {
	var busy sqlite3.Error
	return errors.As(err, &busy) && (busy.Code == sqlite3.ErrBusy || busy.Code == sqlite3.ErrLocked)
}
