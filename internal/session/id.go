package session

import (
	"crypto/rand"
	"encoding/hex"
)

// randSuffix 返回 4 位十六进制后缀，降低同秒并发 ID 冲突概率。
func randSuffix() string {
	var b [2]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 极端情况下退回固定后缀（时间戳已保证基本可区分）。
		return "0000"
	}
	return hex.EncodeToString(b[:])
}
