package storage

import (
	"context"
	"errors"
	"io"
	"time"
)

// ErrAspectDisabled 是存储切面关闭时对象操作返回的明确错误。
//
// 关掉存储切面 = 本次部署没有对象存储场景：对象操作一律报错，
// 由宿主既有的本地兜底接管（生成作品转存本地并登记补传），绝不静默成功。
var ErrAspectDisabled = errors.New("对象存储切面未装配：本次部署没有对象存储场景")

// Noop 是无存储场景下的默认实现：所有对象操作都明确报错。
type Noop struct{}

// Put 没有对象存储场景，不写入任何对象。
func (Noop) Put(context.Context, Settings, string, string, int64, io.Reader) (string, error) {
	return "", ErrAspectDisabled
}

// GetRange 没有对象存储场景，无对象可读。
func (Noop) GetRange(context.Context, Settings, string, string) (*ObjectStream, error) {
	return nil, ErrAspectDisabled
}

// GetOriginRange 没有对象存储场景，无对象可读。
func (Noop) GetOriginRange(context.Context, Settings, string, string) (*ObjectStream, error) {
	return nil, ErrAspectDisabled
}

// SignedURL 没有对象存储场景，签不出对象地址。
func (Noop) SignedURL(Settings, string, time.Time) (string, error) {
	return "", ErrAspectDisabled
}

// SignedOriginURL 没有对象存储场景，签不出源站地址。
func (Noop) SignedOriginURL(Settings, string, time.Time) (string, error) {
	return "", ErrAspectDisabled
}

// Delete 没有对象存储场景，无对象可删。
func (Noop) Delete(Settings, string, string) error { return ErrAspectDisabled }
