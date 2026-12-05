// Package s3 — подключение к S3-совместимому хранилищу (SeaweedFS, MinIO, AWS), общее для сервисов.
// Операции над файлами — в адаптерах сервисов: у api и pipeline они разные.
package s3

import (
	"context"
	"errors"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

// Config — подключение к хранилищу.
type Config struct {
	Endpoint       string // внутренний адрес, например http://seaweedfs:8333
	PublicEndpoint string // адрес для подписанных URL, например http://192.168.1.10:8333; пусто — Endpoint
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
}

func options(cfg Config, endpoint string) s3.Options {
	return s3.Options{
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		BaseEndpoint: aws.String(endpoint),
		UsePathStyle: true,
		// Контрольные суммы только там, где их требует протокол: иначе подписанный URL части
		// потребует заголовок, которого телефон не пришлёт, а SeaweedFS их поддерживает не все.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
}

// NewClient — клиент для запросов сервера к хранилищу по внутреннему адресу.
func NewClient(cfg Config) *s3.Client { return s3.New(options(cfg, cfg.Endpoint)) }

// NewPresignClient — подпись URL на публичный адрес. Хост входит в подпись SigV4, поэтому
// для подписи нужен отдельный клиент с адресом, который видит телефон.
func NewPresignClient(cfg Config) *s3.PresignClient {
	public := cfg.PublicEndpoint
	if public == "" {
		public = cfg.Endpoint
	}
	return s3.NewPresignClient(s3.New(options(cfg, public)))
}

// EnsureBucket создаёт корзину, если её нет (для тестов и локального запуска).
func EnsureBucket(ctx context.Context, client *s3.Client, bucket string) error {
	if _, err := client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: &bucket}); err == nil {
		return nil
	}
	_, err := client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &bucket})
	var owned *types.BucketAlreadyOwnedByYou
	if errors.As(err, &owned) {
		return nil
	}
	return err
}

// IsCode сообщает, что хранилище вернуло ошибку с одним из кодов (NoSuchKey, NotFound и т. п.).
func IsCode(err error, codes ...string) bool {
	if err == nil {
		return false
	}
	var api smithy.APIError
	if !errors.As(err, &api) {
		return false
	}
	for _, c := range codes {
		if api.ErrorCode() == c {
			return true
		}
	}
	return false
}

// IsNotFound — объекта нет.
func IsNotFound(err error) bool { return IsCode(err, "NotFound", "NoSuchKey") }
