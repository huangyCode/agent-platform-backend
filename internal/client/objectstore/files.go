package objectstore

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"backend/internal/config"
)

// FileStore 上传 / 产出文件的对象存储（多模态）。
//
// 读写都走后端自己的凭证；**交给别人的只有预签名地址**：
//   - 浏览器下载、worker 取图：用 public 主机签的 GET 地址；
//   - 沙箱读文件：用 sandbox 主机（隔离网络里的容器名）签的 GET 地址。
//
// 预签名是本地计算（不发网络请求），但 Host 会算进签名，所以每个访问方的主机要各用一个
// 客户端来签。沙箱里没有任何存储凭证，地址过期就失效。
type FileStore struct {
	s3      *minio.Client
	public  *minio.Client
	sandbox *minio.Client
	bucket  string
}

func newMinio(cfg config.Config, endpoint string) (*minio.Client, error) {
	return minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.MinioAccessKey, cfg.MinioSecretKey, ""),
		Secure: cfg.MinioUseSSL,
		// 固定 region：否则预签名前 minio-go 会先向该主机发请求探测 region，
		// 沙箱主机在宿主机上解析不了，签名就失败了
		Region: "us-east-1",
	})
}

func NewFileStore(cfg config.Config) (*FileStore, error) {
	return newStore(cfg, cfg.MinioFileBucket)
}

// NewArtifactStore 运行产物桶（大工具结果归档），和文件桶同一套代码、不同的桶。
func NewArtifactStore(cfg config.Config) (*FileStore, error) {
	return newStore(cfg, cfg.MinioArtifactBucket)
}

func newStore(cfg config.Config, bucket string) (*FileStore, error) {
	s3, err := newMinio(cfg, cfg.MinioEndpoint)
	if err != nil {
		return nil, fmt.Errorf("objectstore: 初始化文件存储失败（endpoint=%s）: %w", cfg.MinioEndpoint, err)
	}
	pubEndpoint := cfg.MinioPublicEndpoint
	if pubEndpoint == "" {
		pubEndpoint = cfg.MinioEndpoint
	}
	pub, err := newMinio(cfg, pubEndpoint)
	if err != nil {
		return nil, err
	}
	sbx, err := newMinio(cfg, cfg.MinioSandboxEndpoint)
	if err != nil {
		return nil, err
	}
	return &FileStore{s3: s3, public: pub, sandbox: sbx, bucket: bucket}, nil
}

// EnsureBucket 桶不存在就建（启动时调一次）。
func (f *FileStore) EnsureBucket(ctx context.Context) error {
	ok, err := f.s3.BucketExists(ctx, f.bucket)
	if err != nil {
		return fmt.Errorf("objectstore: 检查桶 %s 失败: %w", f.bucket, err)
	}
	if ok {
		return nil
	}
	if err := f.s3.MakeBucket(ctx, f.bucket, minio.MakeBucketOptions{}); err != nil {
		return fmt.Errorf("objectstore: 创建桶 %s 失败: %w", f.bucket, err)
	}
	return nil
}

func (f *FileStore) Put(ctx context.Context, key string, r io.Reader, size int64, mime string) error {
	_, err := f.s3.PutObject(ctx, f.bucket, key, r, size, minio.PutObjectOptions{ContentType: mime})
	if err != nil {
		return fmt.Errorf("objectstore: 文件写入 %s/%s 失败: %w", f.bucket, key, err)
	}
	return nil
}

// Get 读整个对象（只用于小对象：归档的工具结果上限 32KB）。
func (f *FileStore) Get(ctx context.Context, key string) ([]byte, error) {
	obj, err := f.s3.GetObject(ctx, f.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("objectstore: 读取 %s/%s 失败: %w", f.bucket, key, err)
	}
	defer obj.Close()
	return io.ReadAll(io.LimitReader(obj, 4<<20))
}

func (f *FileStore) Remove(ctx context.Context, key string) error {
	if err := f.s3.RemoveObject(ctx, f.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		return fmt.Errorf("objectstore: 删除 %s/%s 失败: %w", f.bucket, key, err)
	}
	return nil
}

// PresignGet 给浏览器 / worker 的只读地址。filename 非空时下载另存为这个名字。
func (f *FileStore) PresignGet(ctx context.Context, key, filename string, ttl time.Duration) (string, error) {
	return presign(ctx, f.public, f.bucket, key, filename, ttl)
}

// PresignSandboxGet 给沙箱的只读地址（沙箱网络里的主机名）。
func (f *FileStore) PresignSandboxGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return presign(ctx, f.sandbox, f.bucket, key, "", ttl)
}

func presign(ctx context.Context, c *minio.Client, bucket, key, filename string, ttl time.Duration) (string, error) {
	params := url.Values{}
	if filename != "" {
		params.Set("response-content-disposition", "attachment; filename*=UTF-8''"+url.PathEscape(filename))
	}
	u, err := c.PresignedGetObject(ctx, bucket, key, ttl, params)
	if err != nil {
		return "", fmt.Errorf("objectstore: 预签名 %s/%s 失败: %w", bucket, key, err)
	}
	return u.String(), nil
}
