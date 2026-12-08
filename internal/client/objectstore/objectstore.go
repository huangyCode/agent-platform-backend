// Package objectstore 是对象存储（MinIO，S3 协议）的最小客户端，**只服务于技能正文的
// 存取**：管理面保存技能时把 SKILL.md 全文 PUT 进 ap-skills 桶，快照下发的是提货单
// （objectKey + sha256 + sizeBytes），worker 侧凭 key 自取。
//
// key 规则定死：{skill_no}/{version}.md——两端（这里和 worker）都按这条规则拼，
// 不要改，改了存量对象全部找不到。
//
// 分层上它属于 internal/client/<name>（外部系统的出口），由 service 调用；
// 见 docs/开发规范/后端Go开发规范.md §一。
package objectstore

import (
	"context"
	"fmt"
	"strings"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"backend/internal/config"
)

// skillContentType 技能正文固定按 markdown 下发，worker/浏览器直读时不用猜类型。
const skillContentType = "text/markdown"

// Client 技能对象存储客户端，进程内共用一个即可（minio-go 的 Client 并发安全）。
type Client struct {
	s3     *minio.Client
	bucket string
}

// New 按配置建客户端。这里只校验 endpoint 格式，**不发网络请求**——桶已在部署时建好
// （本地 docker agent-demo-minio），连不上的问题留到第一次 PUT 时带着上下文报出来。
func New(cfg config.Config) (*Client, error) {
	s3, err := minio.New(cfg.MinioEndpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.MinioAccessKey, cfg.MinioSecretKey, ""),
		Secure: cfg.MinioUseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("objectstore: 初始化 MinIO 客户端失败（endpoint=%s）: %w", cfg.MinioEndpoint, err)
	}
	return &Client{s3: s3, bucket: cfg.MinioSkillBucket}, nil
}

// SkillObjectKey 技能正文的对象 key：{skill_no}/{version}.md。规则定死，见包注释。
func SkillObjectKey(skillNo, version string) string {
	return skillNo + "/" + version + ".md"
}

// PutSkillContent 技能正文整篇 PUT（同 key 覆盖写——原地更新版本时正文以最后一次保存为准）。
// 失败时带着桶和 key 报错，调用方（SkillService）拿它让整个保存事务回滚。
func (c *Client) PutSkillContent(ctx context.Context, key, content string) error {
	_, err := c.s3.PutObject(ctx, c.bucket, key, strings.NewReader(content), int64(len(content)),
		minio.PutObjectOptions{ContentType: skillContentType})
	if err != nil {
		return fmt.Errorf("objectstore: 技能正文写入 %s/%s 失败: %w", c.bucket, key, err)
	}
	return nil
}
