package storage

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/aws/aws-sdk-go/aws"
	"github.com/aws/aws-sdk-go/aws/awserr"
	"github.com/aws/aws-sdk-go/aws/request"
	awss3 "github.com/aws/aws-sdk-go/service/s3"
)

type S3ObjectProbe struct {
	Size     int64
	ETag     string
	SHA256   string
	Readable bool
}

type S3ObjectProbeErrorKind string

const (
	S3ObjectProbeNotFound    S3ObjectProbeErrorKind = "not_found"
	S3ObjectProbeForbidden   S3ObjectProbeErrorKind = "forbidden"
	S3ObjectProbeTimeout     S3ObjectProbeErrorKind = "timeout"
	S3ObjectProbeUnavailable S3ObjectProbeErrorKind = "unavailable"
)

type S3ObjectProbeError struct {
	Kind       S3ObjectProbeErrorKind
	StatusCode int
	Err        error
}

func (e *S3ObjectProbeError) Error() string {
	switch e.Kind {
	case S3ObjectProbeNotFound:
		return "目标对象不存在"
	case S3ObjectProbeForbidden:
		return "目标对象访问被拒绝"
	case S3ObjectProbeTimeout:
		return "目标对象读取超时"
	default:
		return "目标对象暂时不可读取"
	}
}

func (e *S3ObjectProbeError) Unwrap() error {
	return e.Err
}

type s3ObjectGetter interface {
	GetObjectWithContext(ctx aws.Context, input *awss3.GetObjectInput, opts ...request.Option) (*awss3.GetObjectOutput, error)
}

// ProbeS3Object 只读取单个精确对象键；使用 GET 而非 HEAD 以区分 404 与 403，
// 不列举桶、不读取正文。仅返回服务端校验的 x-amz-checksum-sha256，绝不把 ETag 当作 SHA-256。
// objectKey 必须按持久化的原始完整键发送：前导斜杠也是键的一部分，裁剪会探测到另一份对象。
func ProbeS3Object(ctx context.Context, setting Settings, objectKey string) (*S3ObjectProbe, error) {
	setting = NormalizeSettings(setting)
	if setting.Provider != s3Provider {
		return nil, &S3ObjectProbeError{Kind: S3ObjectProbeUnavailable}
	}
	if !validS3ObjectProbeKey(objectKey) {
		return nil, &S3ObjectProbeError{Kind: S3ObjectProbeUnavailable}
	}
	client, err := NewS3Client(setting, transferTimeout(setting))
	if err != nil {
		return nil, &S3ObjectProbeError{Kind: S3ObjectProbeUnavailable, Err: err}
	}
	// SDK 默认用 path.Clean 折叠重复斜杠；探测必须按持久化 object_key 原样请求，
	// 否则前导斜杠或重复斜杠会被改写成另一个对象键。
	client.Config.DisableRestProtocolURICleaning = aws.Bool(true)
	return probeS3Object(ctx, client, setting.Bucket, objectKey)
}

func validS3ObjectProbeKey(objectKey string) bool {
	trimmed := strings.TrimSpace(objectKey)
	if trimmed == "" {
		return false
	}
	return strings.Trim(trimmed, "/") != ""
}

func probeS3Object(ctx context.Context, client s3ObjectGetter, bucket string, key string) (*S3ObjectProbe, error) {
	input := &awss3.GetObjectInput{
		Bucket:       aws.String(bucket),
		Key:          aws.String(key),
		ChecksumMode: aws.String(awss3.ChecksumModeEnabled),
	}
	output, err := client.GetObjectWithContext(ctx, input)
	if err != nil {
		if errors.Is(err, context.Canceled) || (ctx != nil && errors.Is(ctx.Err(), context.Canceled)) {
			return nil, context.Canceled
		}
		return nil, classifyS3ObjectProbeError(ctx, err)
	}
	if output == nil {
		return nil, &S3ObjectProbeError{Kind: S3ObjectProbeUnavailable}
	}
	if output.Body != nil {
		_ = output.Body.Close()
	}
	if aws.BoolValue(output.DeleteMarker) {
		return nil, &S3ObjectProbeError{Kind: S3ObjectProbeNotFound}
	}
	size := aws.Int64Value(output.ContentLength)
	if size < 0 {
		return nil, &S3ObjectProbeError{Kind: S3ObjectProbeUnavailable}
	}
	return &S3ObjectProbe{
		Size:     size,
		ETag:     strings.Trim(aws.StringValue(output.ETag), `"`),
		SHA256:   normalizeS3ChecksumSHA256(aws.StringValue(output.ChecksumSHA256)),
		Readable: true,
	}, nil
}

func normalizeS3ChecksumSHA256(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	data, err := base64.StdEncoding.DecodeString(value)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(value)
	}
	if err != nil || len(data) != sha256Size {
		return ""
	}
	return hex.EncodeToString(data)
}

const sha256Size = 32

func classifyS3ObjectProbeError(ctx context.Context, err error) error {
	kind := S3ObjectProbeUnavailable
	status := 0
	var requestFailure awserr.RequestFailure
	if errors.As(err, &requestFailure) {
		status = requestFailure.StatusCode()
		switch status {
		case http.StatusNotFound:
			kind = S3ObjectProbeNotFound
		case http.StatusUnauthorized, http.StatusForbidden:
			kind = S3ObjectProbeForbidden
		case http.StatusRequestTimeout, http.StatusGatewayTimeout:
			kind = S3ObjectProbeTimeout
		}
	}
	if kind == S3ObjectProbeUnavailable {
		var awsErr awserr.Error
		if errors.As(err, &awsErr) {
			switch awsErr.Code() {
			case "NoSuchKey", "NoSuchBucket", "NotFound":
				kind = S3ObjectProbeNotFound
			case "AccessDenied", "AllAccessDisabled", "InvalidAccessKeyId", "SignatureDoesNotMatch":
				kind = S3ObjectProbeForbidden
			case "RequestTimeout":
				kind = S3ObjectProbeTimeout
			}
		}
	}
	if kind == S3ObjectProbeUnavailable {
		if errors.Is(err, context.DeadlineExceeded) || (ctx != nil && errors.Is(ctx.Err(), context.DeadlineExceeded)) {
			kind = S3ObjectProbeTimeout
		}
		var netErr net.Error
		if errors.As(err, &netErr) && netErr.Timeout() {
			kind = S3ObjectProbeTimeout
		}
	}
	return &S3ObjectProbeError{Kind: kind, StatusCode: status, Err: err}
}
