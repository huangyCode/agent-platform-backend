package scheduler

import (
	"time"

	"backend/internal/service"
)

// RegisterAll 集中登记全部定时任务。**新增定时任务只能加在这里**，不要在 service 里
// 自己起 goroutine 循环——那样任务清单散在代码各处，出问题时没人说得清「现在到底有几个循环在跑」。
//
// job 本体写成「单趟执行」的 func(ctx) error（一次调用 = 完整扫一遍），周期性由 Runner 负责；
// 后续整体切 XXL-Job 时只替换触发层，job 原样挂到执行器。
//
// 形参按需追加（`RegisterAll(r *Runner, agents *service.AgentService)`），照下面的注释写：
//
//	r.Register("agent-retire-scan", time.Hour, agents.RetireExpiredScan)
func RegisterAll(r *Runner, taskCards *service.TaskCardService) {
	// 护栏④：每天抽查一批任务卡（编造/遗漏/错引打分），不合格的标记失效，下次会话结束自动重算。
	r.Register("task-card-audit", 24*time.Hour, taskCards.AuditJob)
}
