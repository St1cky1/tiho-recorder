package testenv

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/wait"

	s3store "github.com/St1cky1/tiho-recorder/backend/internal/api/adapter/s3"
)

// Те же образы, что в deploy/compose.yml.
const (
	SeaweedImage  = "chrislusf/seaweedfs:4.56"
	RabbitMQImage = "rabbitmq:4.4.1-management-alpine"
)

// Ключи S3 только для тестового контейнера.
const (
	s3AccessKey = "tiho-test-access-key"
	s3SecretKey = "tiho-test-secret-key"
)

const s3Config = `{"identities":[{"name":"tiho-test","credentials":[{"accessKey":"` + s3AccessKey +
	`","secretKey":"` + s3SecretKey + `"}],"actions":["Read","Write","List","Tagging","Admin"]}]}`

type lazy[T any] struct {
	once sync.Once
	val  T
	err  error
}

func (l *lazy[T]) get(t testing.TB, start func(context.Context) (T, error)) T {
	t.Helper()
	if testing.Short() {
		t.Skip("integration test: needs Docker")
	}
	l.once.Do(func() { l.val, l.err = start(context.Background()) })
	if l.err != nil {
		t.Fatalf("testenv: %v", l.err)
	}
	return l.val
}

var seaweed lazy[string] // адрес S3

func startSeaweed(ctx context.Context) (string, error) {
	c, err := testcontainers.Run(ctx, SeaweedImage,
		testcontainers.WithCmd("server", "-dir=/data", "-ip.bind=0.0.0.0", "-s3", "-s3.config=/etc/s3.json",
			"-master.volumeSizeLimitMB=64", "-volume.max=0"),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			Reader: strings.NewReader(s3Config), ContainerFilePath: "/etc/s3.json", FileMode: 0o644,
		}),
		testcontainers.WithExposedPorts("8333/tcp"),
		testcontainers.WithWaitStrategyAndDeadline(2*time.Minute, wait.ForHTTP("/healthz").WithPort("8333/tcp")),
	)
	if err != nil {
		return "", fmt.Errorf("start seaweedfs: %w", err)
	}
	ep, err := c.PortEndpoint(ctx, "8333/tcp", "http")
	if err != nil {
		return "", err
	}
	// Хранилище принимает запросы чуть позже, чем отвечает /healthz: ждём, пока создастся корзина.
	probe := s3store.New(S3Config(ep, "tiho-probe"))
	deadline := time.Now().Add(60 * time.Second)
	for {
		if err = probe.EnsureBucket(ctx); err == nil {
			return ep, nil
		}
		if time.Now().After(deadline) {
			return "", fmt.Errorf("seaweedfs not ready: %w", err)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// S3Config — настройки подключения к тестовому хранилищу.
func S3Config(endpoint, bucket string) s3store.Config {
	return s3store.Config{
		Endpoint: endpoint, PublicEndpoint: endpoint, Region: "us-east-1", Bucket: bucket,
		AccessKey: s3AccessKey, SecretKey: s3SecretKey,
	}
}

// S3 возвращает хранилище с новой пустой корзиной для теста (SeaweedFS, один контейнер на бинарник).
func S3(t testing.TB) (*s3store.Store, s3store.Config) {
	t.Helper()
	ep := seaweed.get(t, startSeaweed)
	cfg := S3Config(ep, fmt.Sprintf("tiho-test-%d", counter.Add(1)))
	store := s3store.New(cfg)
	if err := store.EnsureBucket(t.Context()); err != nil {
		t.Fatalf("testenv: create bucket: %v", err)
	}
	return store, cfg
}

type rabbit struct {
	ctr testcontainers.Container
	url *url.URL
}

var rabbitmq lazy[rabbit]

func startRabbit(ctx context.Context) (rabbit, error) {
	c, err := testcontainers.Run(ctx, RabbitMQImage,
		testcontainers.WithEnv(map[string]string{"RABBITMQ_DEFAULT_USER": "tiho", "RABBITMQ_DEFAULT_PASS": "tiho-test"}),
		testcontainers.WithExposedPorts("5672/tcp"),
		// Холодный старт RabbitMQ рядом с другими контейнерами бывает дольше минуты (лимит по умолчанию).
		testcontainers.WithWaitStrategyAndDeadline(3*time.Minute, wait.ForLog("Server startup complete")),
	)
	if err != nil {
		return rabbit{}, fmt.Errorf("start rabbitmq: %w", err)
	}
	ep, err := c.PortEndpoint(ctx, "5672/tcp", "amqp")
	if err != nil {
		return rabbit{}, err
	}
	u, err := url.Parse(ep)
	if err != nil {
		return rabbit{}, err
	}
	u.User = url.UserPassword("tiho", "tiho-test")
	return rabbit{ctr: c, url: u}, nil
}

// RabbitMQ возвращает адрес брокера с отдельным vhost для теста: очереди тестов не пересекаются.
func RabbitMQ(t testing.TB) string {
	t.Helper()
	r := rabbitmq.get(t, startRabbit)
	vhost := fmt.Sprintf("test-%d", counter.Add(1))
	for _, cmd := range [][]string{
		{"rabbitmqctl", "add_vhost", vhost},
		{"rabbitmqctl", "set_permissions", "-p", vhost, "tiho", ".*", ".*", ".*"},
	} {
		code, _, err := r.ctr.Exec(t.Context(), cmd)
		if err != nil || code != 0 {
			t.Fatalf("testenv: %s: exit %d, %v", strings.Join(cmd[:2], " "), code, err)
		}
	}
	u := *r.url
	u.Path = "/" + vhost
	return u.String()
}
