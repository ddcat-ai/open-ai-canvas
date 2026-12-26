package storage

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"yingce/backend/internal/outbound"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	awss3 "github.com/aws/aws-sdk-go/service/s3"
	qiniuAuth "github.com/qiniu/go-sdk/v7/auth"
	qiniuStorage "github.com/qiniu/go-sdk/v7/storage"
)

// DeleteOSSObjectContext 只删除指定对象，供可取消的备份保留任务使用。
func DeleteOSSObjectContext(ctx context.Context, setting Settings, objectKey string) error {
	setting = NormalizeSettings(setting)
	if strings.TrimSpace(objectKey) == "" {
		return errors.New("对象路径为空")
	}
	ctx, cancel := context.WithTimeout(ctx, transferTimeout(setting))
	defer cancel()
	if usesS3Protocol(setting.Provider) {
		client, err := NewS3Client(setting, transferTimeout(setting))
		if err != nil {
			return err
		}
		_, err = client.DeleteObjectWithContext(ctx, &awss3.DeleteObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(objectKey)})
		if failure, ok := err.(awserr.RequestFailure); ok && isObjectNotFound(setting.Provider, failure.StatusCode()) {
			return nil
		}
		return err
	}
	if setting.Provider == tencentCOSProvider {
		client, err := NewCOSClient(setting, transferTimeout(setting))
		if err != nil {
			return err
		}
		response, err := client.Object.Delete(ctx, objectKey)
		if response != nil && response.Body != nil {
			defer response.Body.Close()
		}
		if response != nil && isObjectNotFound(setting.Provider, response.StatusCode) {
			return nil
		}
		return err
	}
	var req *http.Request
	var err error
	if setting.Provider == qiniuKodoProvider {
		if setting.AccessKeyID == "" || setting.AccessKeySecret == "" || setting.Bucket == "" {
			return errors.New("七牛云备份存储凭据不完整")
		}
		host := QiniuRegion(setting.Region).GetRsHost(true)
		req, err = http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(host, "/")+qiniuStorage.URIDelete(setting.Bucket, objectKey), nil)
		if err == nil {
			err = qiniuAuth.New(setting.AccessKeyID, setting.AccessKeySecret).AddToken(qiniuAuth.TokenQBox, req)
		}
	} else {
		req, err = NewOSSRequest(http.MethodDelete, setting, objectKey, "", nil)
		if err == nil {
			req = req.WithContext(ctx)
		}
	}
	if err != nil {
		return err
	}
	response, err := outbound.OutboundHTTPClient(transferTimeout(setting)).Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if isObjectNotFound(setting.Provider, response.StatusCode) {
		return nil
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("对象删除失败（HTTP %d）", response.StatusCode)
	}
	return nil
}

// isObjectNotFound 统一各厂商删除响应的“对象已不存在”判定：HTTP 404 对所有厂商
// 都视为已删除，七牛 Kodo 另外用 612 表示对象不存在。
func isObjectNotFound(provider string, statusCode int) bool {
	return statusCode == http.StatusNotFound || (provider == qiniuKodoProvider && statusCode == 612)
}
