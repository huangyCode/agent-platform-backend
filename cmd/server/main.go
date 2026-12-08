package main

import (
	"context"
	"fmt"
	"log"
	"os"
	_ "time/tzdata"

	"github.com/joho/godotenv"

	"backend/internal/api"
	"backend/internal/client/llm"
	mcpclient "backend/internal/client/mcp"
	"backend/internal/client/objectstore"
	"backend/internal/config"
	"backend/internal/dao/entity"
	"backend/internal/dao/mapper"
	dbinit "backend/internal/init"
	"backend/internal/scheduler"
	"backend/internal/service"
)

func main() {
	// APP_ENV 必须显式指定 dev / prod（加载对应的 .env.dev / .env.prod，区分数据库连接），
	// 不指定直接启动失败——否则会静默落到 config.go 的开发默认值（127.0.0.1），在生产机上连错库。
	env := os.Getenv("APP_ENV")
	if env != config.EnvDev && env != config.EnvProd {
		log.Fatalf("APP_ENV 必须设置为 dev 或 prod（当前为 %q），例：APP_ENV=dev ./server", env)
	}
	if err := godotenv.Load(".env." + env); err != nil {
		// 文件缺失不算致命：K8s 部署时配置由 manifest 的环境变量直接注入，不带 .env 文件。
		log.Printf("warn: .env.%s not found, using environment variables only", env)
	}
	cfg := config.Load()

	db, err := dbinit.NewDB(cfg)
	if err != nil {
		log.Fatalf("init db: %v", err)
	}
	// ⚠ 目前没有 dbinit.Seed——身份权限子系统还没接进来，没有需要幂等灌入的种子数据。
	// 接进来之后照 console 的写法在这里补一行 `dbinit.Seed(db, cfg)`。

	// 手工 DI：按 mapper → service 的依赖顺序建，有依赖关系的 service 之间直接传指针。
	// **不引入 DI 框架**——依赖关系全在这一个函数里，从上往下读就是这个服务的全部依赖清单。
	txm := mapper.NewTransactionManager(db)
	toolMapper := mapper.NewToolMapper(db)                 // tool、skill、agent 三个 service 共用：skill/agent 校验或展示依赖的工具要查它
	skillMapper := mapper.NewSkillMapper(db)               // skill、agent 两个 service 共用：agent 展示绑定的技能要查它
	skillReqMapper := mapper.NewSkillRequirementMapper(db) // skill、agent 两个 service 共用：agent 展示技能自己的依赖清单要查它
	agentMapper := mapper.NewAgentMapper(db)               // agent、model 两个 service 共用：model 删除前要查有没有智能体把它设成默认模型
	capMapper := mapper.NewAgentCapabilityMapper(db)       // agent、model 两个 service 共用：model 删除前要查有没有智能体绑了它
	agentSvc := service.NewAgentService(agentMapper, capMapper, toolMapper, skillMapper, skillReqMapper, txm)
	toolSvc := service.NewToolService(toolMapper)
	modelSvc := service.NewModelService(
		mapper.NewModelMapper(db),
		capMapper,
		agentMapper,
		txm,
	)
	// 技能正文的对象存储出口（MinIO ap-skills 桶）。这里只校验 endpoint 格式不发网络请求，
	// 连不上的问题留到第一次保存技能时报出来，不拦启动。
	skillStore, err := objectstore.New(cfg)
	if err != nil {
		log.Fatalf("init objectstore: %v", err)
	}
	skillSvc := service.NewSkillService(
		skillMapper,
		skillReqMapper,
		toolMapper,
		txm,
		skillStore,
	)
	// MCP 的探测客户端进程内共用一个：内部的 http.Client 并发安全，
	// 每次探测新建一个等于每次都新开一套连接池。
	mcpSvc := service.NewMcpService(mapper.NewMcpMapper(db), capMapper, mcpclient.New())
	gatewayMapper := mapper.NewGatewayMapper(db)
	gatewaySvc := service.NewGatewayService(gatewayMapper)

	// 事件账本：worker 上报 → 五张表（会话/消息/运行/工具步骤/摘要）。
	ledgerMapper := mapper.NewRunLedgerMapper(db)
	ledgerSvc := service.NewRunLedgerService(ledgerMapper, txm)
	runEventsAPI := api.NewRunEventsAPI(ledgerSvc, cfg.InternalToken)
	// 任务卡（会话记忆）：run 结束触发起草；网关编译期注入；每日抽查。
	// 后台作业用的模型：APP_SUMMARY_MODEL 指定的平台模型名优先，否则平台默认模型。
	resolveSummaryModel := func(ctx context.Context) (*llm.Endpoint, error) {
		var m *entity.Model
		var err error
		if cfg.SummaryModel != "" {
			m, err = gatewayMapper.FindEnabledModelByName(ctx, cfg.SummaryModel)
		} else {
			m, err = gatewayMapper.FindDefaultModel(ctx)
		}
		if err != nil {
			return nil, err
		}
		if m == nil {
			return nil, fmt.Errorf("后台作业没有可用模型（APP_SUMMARY_MODEL=%q）", cfg.SummaryModel)
		}
		return &llm.Endpoint{BaseURL: m.Endpoint, APIKey: m.APIKey, ModelID: m.ModelID}, nil
	}
	taskCardSvc := service.NewTaskCardService(ledgerMapper, llm.New(), resolveSummaryModel)
	ledgerSvc.OnRunFinished(taskCardSvc.OnRunFinished)

	// 多模态文件：桶不存在就建；建不了只告警，不挡启动（文件功能不可用，其余照常）
	fileStore, err := objectstore.NewFileStore(cfg)
	if err != nil {
		log.Fatalf("init file store: %v", err)
	}
	if err := fileStore.EnsureBucket(context.Background()); err != nil {
		log.Printf("WARN 文件桶不可用，上传会失败: %v", err)
	}
	fileSvc := service.NewFileService(mapper.NewFileMapper(db), fileStore)
	filesAPI := api.NewFilesAPI(fileSvc, gatewaySvc, cfg.InternalToken)

	// 上下文压缩（二期 P2）：大工具结果归档桶 + 组装器
	artifactStore, err := objectstore.NewArtifactStore(cfg)
	if err != nil {
		log.Fatalf("init artifact store: %v", err)
	}
	if err := artifactStore.EnsureBucket(context.Background()); err != nil {
		log.Printf("WARN 产物桶不可用，大工具结果不归档: %v", err)
	} else {
		ledgerSvc.SetArtifacts(artifactStore)
	}
	compactor := service.NewContextCompactor(ledgerMapper, mapper.NewContextShadowMapper(db), artifactStore)
	runEventsAPI.SetCompactor(compactor)

	chatAPI := api.NewChatAPI(gatewaySvc, cfg.WorkerURL, taskCardSvc, fileSvc)
	chatAPI.SetCompactor(compactor)
	// 语义压缩（二期 P3）：阶段摘要（run 结束异步）、长期记忆（摘要作业提候选、开场注入）、主旨检测（消息到达异步）
	memoryMapper := mapper.NewMemoryMapper(db)
	memorySvc := service.NewMemoryService(memoryMapper, ledgerMapper, llm.New(), resolveSummaryModel)
	semantic := &service.SemanticServices{
		Memory: memorySvc,
		Stage:  service.NewStageSummaryService(ledgerMapper, llm.New(), resolveSummaryModel),
		Topic:  service.NewTopicDetector(ledgerMapper, memoryMapper, llm.New(), resolveSummaryModel),
	}
	ledgerSvc.OnRunFinished(semantic.Stage.OnRunFinished)
	ledgerSvc.OnRunFinished(memorySvc.OnRunFinished)
	chatAPI.SetSemantic(semantic)

	// 定时任务统一收口 internal/scheduler（本地 ticker，后续整体切调度中心只换触发层）。
	sched := scheduler.New()
	scheduler.RegisterAll(sched, taskCardSvc)
	go sched.Start(context.Background())

	r := api.NewRouter(agentSvc, toolSvc, modelSvc, skillSvc, mcpSvc, gatewaySvc, chatAPI, runEventsAPI, ledgerSvc, taskCardSvc, compactor, fileSvc, semantic, filesAPI)

	log.Printf("backend listening on %s (env=%s)", cfg.Addr, cfg.Env)
	if err := r.Run(cfg.Addr); err != nil {
		log.Fatalf("server: %v", err)
	}
}
