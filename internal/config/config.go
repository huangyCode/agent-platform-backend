package config

import (
	"fmt"
	"os"
	"strconv"
)

// Config 后端运行配置，全部从环境变量读取，缺省走开发默认值。
//
// 新增配置项前先想一遍：**启动期就要确定、不会热改**的（连接串、密钥、监听地址）才走环境变量；
// 运行期可能变的参数走配置表（本项目目前没有——system 域接进来之后会有 SettingService，
// 参考 console 的写法），不要往这里堆。
//
// ⚠ 本项目目前不做鉴权，所以这里没有 JWT 密钥 / 初始管理员密码这类字段。等 console 的
// user/system 服务接进来，照那边的 Config 补上（JWTSecret、AdminPassword）。
type Config struct {
	Env  string // 运行环境，dev / prod，由 main.go 在加载 .env 之前校验
	Addr string // HTTP 监听地址

	// MySQL / TiDB 连接参数
	DBHost     string
	DBPort     string
	DBUser     string
	DBPassword string
	DBName     string

	// WorkerURL Runtime Worker 地址（网关执行链路转发目标，协议见 agent-platform-work/PROTOCOL.md）。
	WorkerURL string

	// MinIO 对象存储连接参数（技能正文存 ap-skills 桶，key 规则 {skill_no}/{version}.md）。
	MinioEndpoint    string // host:port，不带协议前缀，走不走 https 由 MinioUseSSL 决定
	MinioAccessKey   string
	MinioSecretKey   string
	MinioUseSSL      bool
	MinioSkillBucket string // 技能正文所在的桶
	MinioFileBucket  string // 上传/产出文件所在的桶
	// MinioArtifactBucket 运行产物所在的桶（大工具结果归档等，二期 P2）
	MinioArtifactBucket string
	// MinioPublicEndpoint 签给浏览器 / worker 用的预签名地址的主机（预签名把 Host 算进签名，
	// 签出来的地址只能用这个主机访问）；空=同 MinioEndpoint。
	MinioPublicEndpoint string
	// MinioSandboxEndpoint 签给沙箱用的预签名地址的主机：沙箱在隔离网络里，只认容器名。
	MinioSandboxEndpoint string

	// InternalToken 内部接口（/internal/*，worker 上报事件等）的共享口令，空 = 不校验（本地开发）。
	InternalToken string

	// SummaryModel 后台作业（任务卡起草、摘要抽查）用的模型，填 ap_model 的平台名；空 = 用平台默认模型。
	SummaryModel string
}

// IsProd 是否生产环境。**只用于判定「这台机器上不允许自动改表结构」**，
// 不要拿它做业务开关——业务差异应该走配置项，否则两个环境跑的是两套逻辑，开发库测不出生产的问题。
func (c Config) IsProd() bool { return c.Env == EnvProd }

const (
	EnvDev  = "dev"
	EnvProd = "prod"
)

// MySQLDSN 拼接 MySQL DSN。
func (c Config) MySQLDSN() string {
	return fmt.Sprintf("%s:%s@tcp(%s:%s)/%s?charset=utf8mb4&parseTime=True&loc=Asia%%2FShanghai&time_zone=%%27%%2B08%%3A00%%27&interpolateParams=true",
		c.DBUser, c.DBPassword, c.DBHost, c.DBPort, c.DBName)
}

func Load() Config {
	return Config{
		Env:        env("APP_ENV", EnvDev),
		Addr:       env("APP_ADDR", ":8080"),
		DBHost:     env("APP_DB_HOST", "127.0.0.1"),
		DBPort:     env("APP_DB_PORT", "3306"),
		DBUser:     env("APP_DB_USER", "root"),
		DBPassword: env("APP_DB_PASSWORD", ""),
		DBName:     env("APP_DB_NAME", "agent_platform"),
		WorkerURL:  env("APP_WORKER_URL", "http://127.0.0.1:8100"),

		MinioEndpoint:        env("APP_MINIO_ENDPOINT", "127.0.0.1:9000"),
		MinioAccessKey:       env("APP_MINIO_ACCESS_KEY", ""),
		MinioSecretKey:       env("APP_MINIO_SECRET_KEY", ""),
		MinioUseSSL:          envBool("APP_MINIO_USE_SSL", false),
		MinioSkillBucket:     env("APP_MINIO_SKILL_BUCKET", "ap-skills"),
		MinioFileBucket:      env("APP_MINIO_FILE_BUCKET", "ap-files"),
		MinioArtifactBucket:  env("APP_MINIO_ARTIFACT_BUCKET", "ap-artifacts"),
		MinioPublicEndpoint:  env("APP_MINIO_PUBLIC_ENDPOINT", ""),
		MinioSandboxEndpoint: env("APP_MINIO_SANDBOX_ENDPOINT", "agent-demo-minio:9000"),

		InternalToken: env("APP_INTERNAL_TOKEN", ""),
		SummaryModel:  env("APP_SUMMARY_MODEL", ""),
	}
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envBool 布尔环境变量：认 strconv.ParseBool 的取值（true/false/1/0 等），
// 没设或写了个不认识的值都落到缺省——配置错字不该把服务带到意料外的分支。
func envBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
