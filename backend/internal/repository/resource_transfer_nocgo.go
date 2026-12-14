//go:build !cgo

package repository

func transferSQLiteBusy(error) bool { return false }
