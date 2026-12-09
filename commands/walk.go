package commands

import (
	"context"
	"path"
	"runtime"
	"strings"
)

// WalkPolicy 是嵌入方对递归走查（rg / grep -r / find / du / chmod -R 等）的策略。
// 零值 = 不限制。
//
// 走查在进程内执行且会读遍整棵子树，嵌入方需要两个闸门：拒绝过宽的根
// （DeniedRoots），以及限制同时进行的走查数（Gate）。
type WalkPolicy struct {
	// Gate 发放并发走查名额：拿到名额返回非 nil 的 release（调用方必须调用
	// 一次），拿不到返回错误。nil = 不限制并发。
	Gate func(ctx context.Context) (release func(), err error)

	// DeniedRoots 拒绝以这些根发起的递归走查（规范化后精确匹配；它们的子目录
	// 不受影响）。nil / 空 = 不拒绝。
	DeniedRoots []string
}

// Denies 报告以 root 为根的递归走查是否被策略拒绝。
func (p *WalkPolicy) Denies(root string) bool {
	if p == nil || len(p.DeniedRoots) == 0 || root == "" {
		return false
	}
	cleaned := path.Clean(root)
	for _, denied := range p.DeniedRoots {
		if strings.TrimSpace(denied) == "" {
			continue
		}
		candidate := path.Clean(denied)
		if candidate == cleaned {
			return true
		}
		if runtime.GOOS == "windows" && strings.EqualFold(candidate, cleaned) {
			return true
		}
	}
	return false
}
