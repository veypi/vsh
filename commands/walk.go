package commands

import "context"

// WalkPolicy 是嵌入方对递归走查（rg / grep -r / find / du / chmod -R 等）的
// 资源闸门。零值 = 不限制。
//
// 走查在进程内执行且会读遍整棵子树，嵌入方用它限制同时进行的走查数。
// 走查能读到什么由注入的文件系统决定，WalkPolicy 不做路径授权。
type WalkPolicy struct {
	// Gate 发放并发走查名额：拿到名额返回非 nil 的 release（调用方必须调用
	// 一次），拿不到返回错误。nil = 不限制并发。
	Gate func(ctx context.Context) (release func(), err error)
}
