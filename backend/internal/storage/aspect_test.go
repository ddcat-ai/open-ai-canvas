package storage

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"sort"
	"testing"
	"time"
)

// TestStorageAspect 断言存储切面的形态（接口 + Noop 默认实现 + 按场景选实现）与语义边界：
// 关掉切面时对象操作必须明确报错，绝不静默成功；真实实现必须逐字委托既有厂商入口。
//
// 反例：若 Noop 改成返回 nil / 空串（静默吞掉对象操作），或 Objects 自己另写一套厂商派发，
// 本用例会失败。
func TestStorageAspect(t *testing.T) {
	t.Run("aspect_method_set", func(t *testing.T) {
		want := []string{"Delete", "GetOriginRange", "GetRange", "Put", "SignedOriginURL", "SignedURL"}
		aspectType := reflect.TypeOf((*Aspect)(nil)).Elem()
		got := make([]string, 0, aspectType.NumMethod())
		for i := 0; i < aspectType.NumMethod(); i++ {
			got = append(got, aspectType.Method(i).Name)
		}
		sort.Strings(got)
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("storage.Aspect 方法集 = %v, want %v", got, want)
		}
		var _ Aspect = Noop{}
		var _ Aspect = Objects{}
	})

	t.Run("select_by_scenario", func(t *testing.T) {
		objects := Objects{}
		if selected := Select(objects, Scenario{Enabled: true}); selected != Aspect(objects) {
			t.Fatalf("装配场景选出的实现 = %T, want storage.Objects", selected)
		}
		selected := Select(objects, Scenario{Enabled: false})
		if _, ok := selected.(Noop); !ok {
			t.Fatalf("无存储场景选出的实现 = %T, want storage.Noop", selected)
		}
	})

	t.Run("noop_reports_explicit_error", func(t *testing.T) {
		noop := Noop{}
		setting := Settings{Provider: tencentCOSProvider}
		ctx := context.Background()
		expiresAt := time.Now().Add(time.Hour)

		if _, err := noop.Put(ctx, setting, "key", "text/plain", 1, bytes.NewReader([]byte("x"))); !errors.Is(err, ErrAspectDisabled) {
			t.Fatalf("Noop.Put = %v, want ErrAspectDisabled", err)
		}
		if _, err := noop.GetRange(ctx, setting, "key", ""); !errors.Is(err, ErrAspectDisabled) {
			t.Fatalf("Noop.GetRange = %v, want ErrAspectDisabled", err)
		}
		if _, err := noop.GetOriginRange(ctx, setting, "key", ""); !errors.Is(err, ErrAspectDisabled) {
			t.Fatalf("Noop.GetOriginRange = %v, want ErrAspectDisabled", err)
		}
		if _, err := noop.SignedURL(setting, "key", expiresAt); !errors.Is(err, ErrAspectDisabled) {
			t.Fatalf("Noop.SignedURL = %v, want ErrAspectDisabled", err)
		}
		if _, err := noop.SignedOriginURL(setting, "key", expiresAt); !errors.Is(err, ErrAspectDisabled) {
			t.Fatalf("Noop.SignedOriginURL = %v, want ErrAspectDisabled", err)
		}
		if err := noop.Delete(setting, tencentCOSProvider, "key"); !errors.Is(err, ErrAspectDisabled) {
			t.Fatalf("Noop.Delete = %v, want ErrAspectDisabled", err)
		}
	})

	t.Run("objects_delegates_to_existing_entry_points", func(t *testing.T) {
		// 用「端点为空的腾讯云设置」触发确定性的本地错误（不发出网络请求），
		// 逐个方法比对切面实现与既有入口的错误文本，证明真实实现只是委托、没有另写一套派发。
		setting := Settings{Provider: tencentCOSProvider}
		ctx := context.Background()
		objects := Objects{}
		body := bytes.NewReader([]byte("x"))

		_, wantPut := PutCOSObject(setting, "key", "text/plain", 1, body)
		_, gotPut := objects.Put(ctx, setting, "key", "text/plain", 1, bytes.NewReader([]byte("x")))
		if errorText(gotPut) != errorText(wantPut) || gotPut == nil {
			t.Fatalf("Objects.Put 错误 = %v, want 与既有入口一致 %v", gotPut, wantPut)
		}

		_, wantOrigin := GetOriginObjectRangeContext(ctx, setting, "key", "")
		_, gotOrigin := objects.GetOriginRange(ctx, setting, "key", "")
		if errorText(gotOrigin) != errorText(wantOrigin) || gotOrigin == nil {
			t.Fatalf("Objects.GetOriginRange 错误 = %v, want 与既有入口一致 %v", gotOrigin, wantOrigin)
		}

		_, wantRange := GetOSSObjectRange(setting, "key", "")
		_, gotRange := objects.GetRange(ctx, setting, "key", "")
		if errorText(gotRange) != errorText(wantRange) || gotRange == nil {
			t.Fatalf("Objects.GetRange 错误 = %v, want 与既有入口一致 %v", gotRange, wantRange)
		}

		wantDelete := DeleteTencentCOSObject(setting, "key")
		gotDelete := objects.Delete(setting, tencentCOSProvider, "key")
		if errorText(gotDelete) != errorText(wantDelete) || gotDelete == nil {
			t.Fatalf("Objects.Delete 错误 = %v, want 与既有入口一致 %v", gotDelete, wantDelete)
		}

		// 签名入口用阿里云空密钥触发确定性错误。
		aliyun := Settings{Provider: aliyunOSSProvider}
		expiresAt := time.Now().Add(time.Hour)
		_, wantSigned := SignedOriginObjectURL(aliyun, "key", expiresAt)
		_, gotSigned := objects.SignedOriginURL(aliyun, "key", expiresAt)
		if errorText(gotSigned) != errorText(wantSigned) || gotSigned == nil {
			t.Fatalf("Objects.SignedOriginURL 错误 = %v, want 与既有入口一致 %v", gotSigned, wantSigned)
		}
		_, wantCompat := SignedOSSObjectURL(aliyun, "key", expiresAt)
		_, gotCompat := objects.SignedURL(aliyun, "key", expiresAt)
		if errorText(gotCompat) != errorText(wantCompat) || gotCompat == nil {
			t.Fatalf("Objects.SignedURL 错误 = %v, want 与既有入口一致 %v", gotCompat, wantCompat)
		}
	})
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
