package storage

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"yingce/backend/internal/kernel"
	"yingce/backend/internal/outbound"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/aws/credentials"
	"github.com/aws/aws-sdk-go/aws/request"
	"github.com/aws/aws-sdk-go/aws/session"
	awsv4 "github.com/aws/aws-sdk-go/aws/signer/v4"
	awss3 "github.com/aws/aws-sdk-go/service/s3"
)

func ValidateStorageEndpoint(raw string) (*url.URL, error) {
	parsed, err := outbound.ValidateOutboundURL(raw)
	if err != nil {
		return nil, err
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" || strings.Trim(parsed.Path, "/") != "" {
		return nil, kernel.BadAuthRequest("对象存储 Endpoint 必须是服务根 URL，不能包含认证信息、路径、查询参数或片段")
	}
	if parsed.Scheme == "http" && !outbound.AllowedPrivateUpstreamHost(parsed.Hostname()) {
		return nil, kernel.BadAuthRequest("对象存储 HTTP Endpoint 仅允许访问 CANVAS_ALLOWED_PRIVATE_UPSTREAM_HOSTS 精确放行的主机")
	}
	return parsed, nil
}

func StandardAWSS3Endpoint(endpoint string) bool {
	parsed, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	return host == "s3.amazonaws.com" || strings.HasPrefix(host, "s3.") && (strings.HasSuffix(host, ".amazonaws.com") || strings.HasSuffix(host, ".amazonaws.com.cn")) || strings.HasPrefix(host, "s3-") && strings.HasSuffix(host, ".amazonaws.com")
}

func PublicHTTPSStorageEndpoint(endpoint string) bool {
	parsed, err := url.Parse(strings.TrimSpace(endpoint))
	if err != nil || parsed.Scheme != "https" || parsed.Hostname() == "" {
		return false
	}
	// Tencent COS public endpoints are safe browser destinations when they
	// match the provider-owned hostname shape. Some Tencent Cloud resolvers
	// return a link-local address for these names from the server network;
	// this function only decides whether the browser may use the signed URL,
	// so do not let that server-side DNS result misclassify a public COS host.
	host := parsed.Hostname()
	if privateTencentCOSHost(host) {
		return false
	}
	if publicTencentCOSHost(host) {
		return true
	}
	return outbound.ValidateOutboundHost(host) == nil && !outbound.AllowedPrivateUpstreamHost(host)
}

func publicTencentCOSHost(rawHost string) bool {
	label, ok := tencentCOSServiceLabel(rawHost)
	return ok && (label == "cos" || label == "cos-website")
}

func privateTencentCOSHost(rawHost string) bool {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawHost)), ".")
	if host == "" {
		return false
	}
	for _, suffix := range []string{".myqcloud.com", ".tencentcos.cn"} {
		if !strings.HasSuffix(host, suffix) {
			continue
		}
		prefix := strings.TrimSuffix(host, suffix)
		labels := strings.Split(prefix, ".")
		for index, label := range labels {
			if index <= 1 && (label == "cos-internal" || label == "cos-website-internal" || strings.HasPrefix(label, "cos-internal-")) {
				return true
			}
		}
	}
	return false
}

func tencentCOSServiceLabel(rawHost string) (string, bool) {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawHost)), ".")
	if host == "" {
		return "", false
	}
	for _, suffix := range []string{".myqcloud.com", ".tencentcos.cn"} {
		if !strings.HasSuffix(host, suffix) {
			continue
		}
		prefix := strings.TrimSuffix(host, suffix)
		labels := strings.Split(prefix, ".")
		for index, label := range labels {
			// The service label must be the first label (service endpoint) or
			// immediately follow one bucket label (bucket endpoint), and it
			// must be followed by exactly one non-empty region label.
			if index > 1 || len(labels)-index != 2 || label == "" || labels[index+1] == "" {
				continue
			}
			return label, true
		}
		return "", false
	}
	return "", false
}

func NewS3Client(setting Settings, timeout time.Duration) (*awss3.S3, error) {
	setting = NormalizeSettings(setting)
	endpoint, err := ValidateStorageEndpoint(setting.Endpoint)
	if err != nil {
		return nil, err
	}
	if setting.Region == "" || setting.Bucket == "" || setting.AccessKeyID == "" || setting.AccessKeySecret == "" {
		return nil, fmt.Errorf("%s Region、Bucket 或访问密钥不完整", s3ServiceName(setting))
	}
	forcePathStyle := setting.PathStyle || !StandardAWSS3Endpoint(endpoint.String())
	sessionToken := setting.SessionToken
	if setting.Provider == volcengineTOSProvider {
		// TOS 的 S3 兼容域名按 virtual-hosted 访问 Bucket；平台只保存长期 AK/SK。
		forcePathStyle = false
		sessionToken = ""
	}
	httpClient := outbound.OutboundHTTPClient(timeout)
	config := aws.NewConfig().
		WithRegion(setting.Region).
		WithEndpoint(endpoint.String()).
		WithCredentials(credentials.NewStaticCredentials(setting.AccessKeyID, setting.AccessKeySecret, sessionToken)).
		WithHTTPClient(httpClient).
		WithS3ForcePathStyle(forcePathStyle).
		WithDisableSSL(endpoint.Scheme == "http")
	sess, err := session.NewSession(config)
	if err != nil {
		return nil, err
	}
	return awss3.New(sess), nil
}

func PutS3Object(setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	return putS3Object(context.Background(), setting, objectKey, mimeType, size, body)
}

func putS3Object(ctx context.Context, setting Settings, objectKey string, mimeType string, size int64, body io.Reader) (string, error) {
	setting = NormalizeSettings(setting)
	client, err := NewS3Client(setting, transferTimeout(setting))
	if err != nil {
		return "", err
	}
	var seekable io.ReadSeeker
	if reader, ok := body.(io.ReadSeeker); ok {
		seekable = reader
	} else {
		limit := maxBufferedUploadSize(setting) + 1
		if size >= 0 && size < limit {
			limit = size + 1
		}
		data, readErr := io.ReadAll(io.LimitReader(body, limit))
		if readErr != nil {
			return "", readErr
		}
		if size >= 0 && int64(len(data)) != size {
			return "", fmt.Errorf("%s 上传内容长度与资源记录不一致", s3ServiceName(setting))
		}
		seekable = bytes.NewReader(data)
	}
	input := &awss3.PutObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/")), Body: seekable}
	if mimeType != "" {
		input.ContentType = aws.String(mimeType)
	}
	if size >= 0 {
		input.ContentLength = aws.Int64(size)
	}
	output, err := client.PutObjectWithContext(ctx, input)
	if err != nil {
		return "", fmt.Errorf("%s 上传失败：%w", s3ServiceName(setting), err)
	}
	return strings.Trim(aws.StringValue(output.ETag), `"`), nil
}

func GetS3ObjectRange(setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	return getS3ObjectRange(context.Background(), setting, objectKey, rangeHeader)
}

func getS3ObjectRange(ctx context.Context, setting Settings, objectKey string, rangeHeader string) (*ObjectStream, error) {
	setting = NormalizeSettings(setting)
	client, err := NewS3Client(setting, transferTimeout(setting))
	if err != nil {
		return nil, err
	}
	input := &awss3.GetObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	if rangeHeader != "" {
		input.Range = aws.String(rangeHeader)
	}
	output, err := client.GetObjectWithContext(ctx, input)
	if err != nil {
		if requestFailure, ok := err.(awserr.RequestFailure); ok && requestFailure.StatusCode() == http.StatusRequestedRangeNotSatisfiable {
			return &ObjectStream{Body: io.NopCloser(bytes.NewReader(nil)), StatusCode: http.StatusRequestedRangeNotSatisfiable, AcceptRanges: "bytes"}, nil
		}
		return nil, fmt.Errorf("%s 读取失败：%w", s3ServiceName(setting), err)
	}
	status := http.StatusOK
	if rangeHeader != "" && aws.StringValue(output.ContentRange) != "" {
		status = http.StatusPartialContent
	}
	return &ObjectStream{Body: output.Body, ETag: aws.StringValue(output.ETag), StatusCode: status, ContentLength: aws.Int64Value(output.ContentLength), ContentRange: aws.StringValue(output.ContentRange), AcceptRanges: kernel.FirstNonEmpty(aws.StringValue(output.AcceptRanges), "bytes")}, nil
}

func SignedS3ObjectURL(setting Settings, objectKey string, expiresAt time.Time) (string, error) {
	return signedS3ObjectURL(setting, objectKey, objectURLSigning{ExpiresAt: expiresAt})
}

func signedS3ObjectURL(setting Settings, objectKey string, signing objectURLSigning) (string, error) {
	setting = NormalizeSettings(setting)
	client, err := NewS3Client(setting, transferTimeout(setting))
	if err != nil {
		return "", err
	}
	if !signing.ExpiresAt.After(time.Now()) {
		return "", fmt.Errorf("%s 签名有效期必须晚于当前时间", s3ServiceName(setting))
	}
	input := &awss3.GetObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))}
	if signing.CacheControl != "" {
		input.ResponseCacheControl = aws.String(signing.CacheControl)
	}
	if signing.ContentDisposition != "" {
		input.ResponseContentDisposition = aws.String(signing.ContentDisposition)
	}
	req, _ := client.GetObjectRequest(input)
	signedAt := signingTime(signing.SignedAt)
	// SDK 默认以 time.Now 作为 X-Amz-Date；替换为对齐后的签名时间，保证同一窗口内地址稳定。
	// DisableURIPathEscaping 与 SDK 为 S3 注册的默认签名器保持一致。
	req.Handlers.Sign.Swap(awsv4.SignRequestHandler.Name, request.NamedHandler{Name: awsv4.SignRequestHandler.Name, Fn: func(r *request.Request) {
		awsv4.SignSDKRequestWithCurrentTime(r, func() time.Time { return signedAt }, func(s *awsv4.Signer) { s.DisableURIPathEscaping = true })
	}})
	value, err := req.Presign(sigV4PresignTTL(signedAt, signing.ExpiresAt))
	if err != nil {
		return "", fmt.Errorf("%s 下载地址签名失败：%w", s3ServiceName(setting), err)
	}
	return value, nil
}

func DeleteS3Object(setting Settings, objectKey string) error {
	setting = NormalizeSettings(setting)
	client, err := NewS3Client(setting, transferTimeout(setting))
	if err != nil {
		return err
	}
	_, err = client.DeleteObjectWithContext(context.Background(), &awss3.DeleteObjectInput{Bucket: aws.String(setting.Bucket), Key: aws.String(strings.TrimLeft(objectKey, "/"))})
	if requestFailure, ok := err.(awserr.RequestFailure); ok && requestFailure.StatusCode() == http.StatusNotFound {
		return nil
	}
	if err != nil {
		return fmt.Errorf("删除 %s 对象失败：%w", s3ServiceName(setting), err)
	}
	return nil
}
