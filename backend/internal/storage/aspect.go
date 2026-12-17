// Package storage 的切面声明：对象存储按「接口 + Noop 默认实现 + 宿主装配点」接入，
// 形态与 internal/billing 一致（D-15）。本包不认识宿主的任何类型。
package storage

import (
	"context"
	"io"
	"strings"
	"time"
)

// Aspect 是对象存储切面的稳定面：宿主只依赖这个接口，不依赖具体实现。
//
// 方法集与宿主 app 现有的函数变量 seam 一一对应（写入两个、读取两个、签名两个、按厂商删除），
// 宿主把 seam 改成经切面派发后调用面零改动。
type Aspect interface {
	// Put 写入一个对象，返回 ETag。
	Put(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error)
	// GetRange 按 Range 头读取对象；兼容入口（CDN 优先，缺省回源站）。
	GetRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error)
	// GetOriginRange 显式回源站读取对象（私有代理兜底用）。
	GetOriginRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error)
	// SignedURL 签发访问地址；兼容入口（CDN 优先，缺省回源站）。
	SignedURL(setting Settings, objectKey string, expiresAt time.Time) (string, error)
	// SignedOriginURL 签发源站直连地址。
	SignedOriginURL(setting Settings, objectKey string, expiresAt time.Time) (string, error)
	// Delete 按给定厂商删除对象；厂商由调用方给出（资源行记录的厂商优先于当前设置）。
	Delete(setting Settings, provider string, objectKey string) error
}

// Scenario 描述一次对象存储调用是否处于「存储切面已装配」的场景。
type Scenario struct {
	// Enabled 表示宿主是否装配了对象存储切面；关掉存储切面时为 false。
	Enabled bool
}

// Select 按「是否存在存储场景」选择切面实现：
// 宿主装配了对象存储 → 真实实现；宿主关掉存储切面 → Noop。
//
// 与 billing.Select 同一形态：选择只看场景，不看具体调用点，宿主调用面不变。
func Select(objects Aspect, scenario Scenario) Aspect {
	if !scenario.Enabled {
		return Noop{}
	}
	return objects
}

// Objects 是真实对象存储实现：逐个方法委托给本包既有的厂商派发入口，
// 行为与接入切面前逐字一致（不新增厂商分支、不改签名与错误语义）。
type Objects struct{}

// Put 写入对象：按设置里的厂商派发到 OSS / COS / 七牛 / S3 兼容实现。
func (Objects) Put(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	return PutOSSObjectContext(ctx, setting, objectKey, mimeType, size, body)
}

// GetRange 走兼容读取入口。
//
// 该入口历史上没有 ctx 变体（CDN 分支与源站分支都按现状执行），这里保持不变：
// 需要 ctx 约束的调用方用 GetOriginRange。
func (Objects) GetRange(_ context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	return GetOSSObjectRange(setting, objectKey, rangeHeader)
}

// GetOriginRange 显式回源站读取，整个读取受 ctx 约束。
func (Objects) GetOriginRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	return GetOriginObjectRangeContext(ctx, setting, objectKey, rangeHeader)
}

// SignedURL 走兼容签名入口。
func (Objects) SignedURL(setting Settings, objectKey string, expiresAt time.Time) (string, error) {
	return SignedOSSObjectURL(setting, objectKey, expiresAt)
}

// SignedOriginURL 签发源站直连地址。
func (Objects) SignedOriginURL(setting Settings, objectKey string, expiresAt time.Time) (string, error) {
	return SignedOriginObjectURL(setting, objectKey, expiresAt)
}

// Delete 按调用方给出的厂商删除对象；未知厂商按阿里云 OSS 处理（与宿主既有派发一致）。
func (Objects) Delete(setting Settings, provider string, objectKey string) error {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case tencentCOSProvider:
		return DeleteTencentCOSObject(setting, objectKey)
	case qiniuKodoProvider:
		return DeleteQiniuObject(setting, objectKey)
	case s3Provider, volcengineTOSProvider:
		return DeleteS3Object(setting, objectKey)
	default:
		return DeleteAliyunOSSObject(setting, objectKey)
	}
}
