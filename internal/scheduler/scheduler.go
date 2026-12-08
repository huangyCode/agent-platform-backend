// Package scheduler 统一收口 console 的定时任务：临时用本地 ticker 驱动，后续整体切 XXL-Job
// 时只替换这一层触发（job 本体是「单趟执行」的 func(ctx) error，原样挂到执行器即可），
// 见 docs/训练平台/多集群训练平台与训练可观测性设计.md §2.4「工程落位」。
package scheduler

import (
	"context"
	"log"
	"time"
)

type job struct {
	name  string
	every time.Duration
	run   func(context.Context) error
}

type Runner struct {
	jobs []job
}

func New() *Runner { return &Runner{} }

// Register 注册一个单趟 job：一次调用 = 完整扫一遍，不得在内部自循环——周期性由 Runner 负责。
// 这是后续迁移 XXL-Job（调度中心触发单次执行）的关键结构约束。
func (r *Runner) Register(name string, every time.Duration, run func(context.Context) error) {
	r.jobs = append(r.jobs, job{name: name, every: every, run: run})
}

// Start 阻塞运行全部 job（每个 job 一个 goroutine 定时触发），调用方用 `go runner.Start(ctx)` 启动。
// 单实例假设：多 console 进程会重复执行（job 均幂等，无副作用但浪费）；XXL-Job 接入后由其
// 单机路由策略解决，不自建分布式锁。
func (r *Runner) Start(ctx context.Context) {
	for _, j := range r.jobs {
		go func(j job) {
			ticker := time.NewTicker(j.every)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if err := j.run(ctx); err != nil {
						log.Printf("scheduler: job %s failed: %v", j.name, err)
					}
				}
			}
		}(j)
	}
	<-ctx.Done()
}
