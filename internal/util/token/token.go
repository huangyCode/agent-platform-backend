// Package token 生成网关鉴权凭证。
//
// **不要跟 util/generateNoUtil 混用**：那个是业务编号生成器，内部用 math/rand——
// 业务编号只是身份标识，可预测不构成安全问题，撞车了也只是唯一索引报错。这里生成的是
// 一个真正会被拿去当 Bearer token / API Key 用的秘密凭证，可预测性本身就是漏洞，
// 必须用密码学安全的随机源。
package token

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
)

// Prefix 凭证前缀，与 agent-platform-frontend 展示的格式（"ak-" + 32 位十六进制）对齐。
const Prefix = "ak-"

// New 生成一个新凭证："ak-" + 16 字节 CSPRNG 的十六进制编码。
func New() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate token: %w", err)
	}
	return Prefix + hex.EncodeToString(b), nil
}
