package enum

// SystemUser 系统操作人占位符。
//
// ⚠ **临时方案**：本项目还没接鉴权，写操作拿不到登录用户，创建人一律记成它。
// 之前的做法是让前端在请求体里传 createdBy——那等于让调用方自己声明「我是谁」，
// 既不可信也没意义，所以改成后端兜底。
//
// 等 console 的 user 服务接进来：createdBy 改由 biz 从 auth.CurrentUser(c) 派生
// （见 internal/biz/agentplatform/agent.go 的注释），这个常量和用到它的 convert 一起删。
const SystemUser = "system"
