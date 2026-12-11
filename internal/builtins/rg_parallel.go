package builtins

// rg_parallel.go：rg 的并发设施——ReadDir 预取 + 流水式并行扫描。
//
// 形态选择（2026-12-12，取代最初的「并行目录走查 + 全量收集后重排」）：
//   - 走查保持单线程深度优先：产出顺序确定（并行/顺序输出逐字节一致），
//     且随时可提前终止——平台 fs 工具要求「达到 limit 不再遍历后续目录」，
//     全量收集再扫描在大树上会把有匹配的搜索也拖成全树走查；
//   - 走查的真实开销在 ReadDir（宿主 FS 每次都要 OpenRoot + 逐级符号链接
//     解析），用预取池把兄弟/后代目录的 ReadDir 提前并发执行；
//   - 文件扫描（打开 + 嗅探 + 匹配）按流水并行，主输出按派发序号落盘。
//
// 两个 goroutine 写共享 inv.Stdout/Stderr 经 outMu 串行化；state 的
// matchedAny/quietMatched/filesWithoutMatchAny 由扫描输出方局部累计，
// finish 时合并，避免与走查方并发写同一字段。

import (
	"bytes"
	"context"
	"errors"
	"io"
	stdfs "io/fs"
	"path"
	"runtime"
	"strings"
	"sync"
)

// rgParallelism 是 rg 的默认并发度。测试可覆盖以对照顺序实现。
var rgParallelism = defaultRGParallelism()

func defaultRGParallelism() int {
	n := runtime.GOMAXPROCS(0)
	if n > 8 {
		n = 8
	}
	if n < 1 {
		return 1
	}
	return n
}

// ---- ReadDir 预取 ----

type rgPrefetchResult struct {
	entries []stdfs.DirEntry
	err     error
}

type rgPrefetchRequest struct {
	abs    string
	result chan rgPrefetchResult
}

// rgPrefetcher 是目录 ReadDir 的预取池。主走查线程按 DFS 顺序消费，
// 预取只提前执行 I/O，不改变任何判定与输出顺序。
type rgPrefetcher struct {
	requests chan rgPrefetchRequest
	pending  map[string]chan rgPrefetchResult
	workers  int
	wg       sync.WaitGroup
}

func newRGPrefetcher(ctx context.Context, inv *Invocation, workers int) *rgPrefetcher {
	p := &rgPrefetcher{pending: map[string]chan rgPrefetchResult{}, workers: workers}
	if workers <= 1 {
		return p
	}
	p.requests = make(chan rgPrefetchRequest, workers*2)
	for i := 0; i < workers; i++ {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for req := range p.requests {
				entries, err := readDir(ctx, inv, req.abs)
				req.result <- rgPrefetchResult{entries: entries, err: err}
			}
		}()
	}
	return p
}

// submit 非阻塞提交一个目录的预取；队列满则放弃（主线程稍后会同步读）。
func (p *rgPrefetcher) submit(abs string) {
	if p.requests == nil {
		return
	}
	if _, ok := p.pending[abs]; ok {
		return
	}
	ch := make(chan rgPrefetchResult, 1)
	select {
	case p.requests <- rgPrefetchRequest{abs: abs, result: ch}:
		p.pending[abs] = ch
	default:
	}
}

// readDir 取目录条目：已预取则等结果，否则同步读。
func (p *rgPrefetcher) readDir(ctx context.Context, inv *Invocation, abs string) ([]stdfs.DirEntry, error) {
	if ch, ok := p.pending[abs]; ok {
		delete(p.pending, abs)
		res := <-ch
		return res.entries, res.err
	}
	return readDir(ctx, inv, abs)
}

func (p *rgPrefetcher) close() {
	if p.requests != nil {
		close(p.requests)
		p.wg.Wait()
	}
}

// ---- 流水扫描 ----

type rgIndexedOutcome struct {
	index   int
	outcome rgScanOutcome
}

// rgPipeline 连接走查主线程与扫描输出方。
type rgPipeline struct {
	ctx    context.Context
	cancel context.CancelFunc
	inv    *Invocation
	opts   *rgOptions

	jobs    chan rgFileRecord
	results chan rgIndexedOutcome
	done    chan struct{}

	outMu     sync.Mutex
	emitted   int
	emitErr   error
	scanState grepRunState
	flushErr  error

	prefetch *rgPrefetcher
}

func newRGPipeline(ctx context.Context, inv *Invocation, opts *rgOptions, matcher grepMatcher, workers int) *rgPipeline {
	pctx, cancel := context.WithCancel(ctx)
	p := &rgPipeline{
		ctx:      pctx,
		cancel:   cancel,
		inv:      inv,
		opts:     opts,
		jobs:     make(chan rgFileRecord, workers),
		results:  make(chan rgIndexedOutcome, workers),
		done:     make(chan struct{}),
		prefetch: newRGPrefetcher(pctx, inv, workers),
	}
	go p.flushLoop(matcher, workers)
	return p
}

// emit 由走查主线程调用：filesMode 直接按 DFS 序打印，否则投入扫描流水。
// 返回 false 表示已被取消，走查应立即停止。
func (p *rgPipeline) emit(record rgFileRecord) bool {
	p.emitted++
	if p.opts.filesMode {
		if p.opts.grep.quiet {
			p.cancel()
			return false
		}
		line := record.displayOrAbs() + "\n"
		if p.opts.json {
			line = rgJSONPathMessage(record.displayOrAbs())
		}
		p.outMu.Lock()
		_, err := io.WriteString(p.inv.Stdout, line)
		p.outMu.Unlock()
		if err != nil {
			p.emitErr = &ExitError{Code: 1, Err: err}
			p.cancel()
			return false
		}
		return p.ctx.Err() == nil
	}
	select {
	case p.jobs <- record:
		return true
	case <-p.ctx.Done():
		return false
	}
}

// flushLoop 事件循环：派发扫描任务（窗口有界）+ 按序号顺序落盘。
func (p *rgPipeline) flushLoop(matcher grepMatcher, workers int) {
	defer close(p.done)
	window := workers * 2
	if window < 1 {
		window = 1
	}
	jobsIn := (<-chan rgFileRecord)(p.jobs)
	open := true
	inflight := 0
	dispatched := 0
	flushed := 0
	pending := map[int]rgScanOutcome{}
	workerDone := make(chan rgIndexedOutcome, window)
	for open || inflight > 0 {
		var in <-chan rgFileRecord
		if open && inflight < window {
			in = jobsIn
		}
		select {
		case record, ok := <-in:
			if !ok {
				open = false
				continue
			}
			index := dispatched
			dispatched++
			inflight++
			go func() {
				workerDone <- rgIndexedOutcome{index: index, outcome: rgScanOne(p.ctx, p.inv, p.opts, matcher, record)}
			}()
		case res := <-workerDone:
			inflight--
			pending[res.index] = res.outcome
			for {
				outcome, ok := pending[flushed]
				if !ok {
					break
				}
				delete(pending, flushed)
				flushed++
				if outcome.err != nil && p.ctx.Err() != nil && errors.Is(outcome.err, p.ctx.Err()) {
					// 取消（quiet 命中 / 调用方预算已满）的未完成产物，不算错误
					continue
				}
				p.outMu.Lock()
				err := rgFlushOutcome(p.inv, &p.scanState, outcome)
				p.outMu.Unlock()
				if err != nil && p.flushErr == nil {
					p.flushErr = err
					p.cancel()
				}
				if p.scanState.quietMatched {
					p.cancel()
				}
			}
		}
	}
}

// finish 关闭流水、等待全部输出落盘并合并扫描状态。
func (p *rgPipeline) finish(state *grepRunState) error {
	close(p.jobs)
	<-p.done
	p.prefetch.close()
	state.matchedAny = state.matchedAny || p.scanState.matchedAny
	state.filesWithoutMatchAny = state.filesWithoutMatchAny || p.scanState.filesWithoutMatchAny
	state.quietMatched = state.quietMatched || p.scanState.quietMatched
	state.hadError = state.hadError || p.scanState.hadError
	if p.flushErr != nil {
		return p.flushErr
	}
	return p.emitErr
}

// skipDir 上报一次目录跳过。仅 --json 模式产生输出（fs 工具据此聚合
// note）；文本模式保持原生 rg 的安静语义。
func (p *rgPipeline) skipDir(display, reason string) {
	if !p.opts.json {
		return
	}
	msg := rgJSONSkipMessage(display, reason)
	p.outMu.Lock()
	defer p.outMu.Unlock()
	_, _ = io.WriteString(p.inv.Stdout, msg)
}

// 目录级跳过原因（--json 的 skip message）。
const (
	rgSkipHiddenDir = "hidden"
	rgSkipIgnoreDir = "ignore_dir"
	rgSkipDepth     = "depth"
	rgSkipBreadth   = "breadth"
)

// errRGStopped 表示走查被流水侧终止（quiet 命中 / 输出预算已满），是正常
// 提前退出，不作为错误上报。
var errRGStopped = errors.New("rg walk stopped by pipeline")

// walkErr 是走查侧的取消检查：外部 ctx 取消原样返回，流水主动停止映射为
// errRGStopped。
func (p *rgPipeline) walkErr(ctx context.Context) error {
	if p.ctx.Err() != nil {
		return errRGStopped
	}
	return walkCtxErr(ctx)
}

// noteError 串行化走查侧的错误提示（扫描输出方也写 stderr，需互斥）。
func (p *rgPipeline) noteError(inv *Invocation, opts *grepOptions, state *grepRunState, display string, err error) {
	p.outMu.Lock()
	defer p.outMu.Unlock()
	grepNoteFileError(inv, opts, state, display, err)
}

// prefetchDirs 为下一轮将进入的子目录提交 ReadDir 预取。过滤口径与主循环
// 一致（隐藏/ignore-dir/深度/gitignore），误判只影响 I/O 提前量不影响结果。
func (p *rgPipeline) prefetchDirs(inv *Invocation, opts *rgOptions, entries []stdfs.DirEntry, currentAbs, currentLogicalAbs string, currentRules []rgIgnoreRule, level int) {
	if p.prefetch.requests == nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !opts.hidden && strings.HasPrefix(name, ".") {
			continue
		}
		if opts.dirNameIgnored(name) {
			continue
		}
		if opts.maxDepth >= 0 && level+1 >= opts.maxDepth {
			continue
		}
		childLogicalAbs := path.Join(currentLogicalAbs, name)
		if !opts.noIgnore {
			rules := append(append([]rgIgnoreRule(nil), currentRules...), opts.manualIgnore...)
			if len(rules) > 0 {
				ignored, err := rgShouldIgnorePath(rules, childLogicalAbs, true)
				if err != nil || ignored {
					continue
				}
			}
		}
		p.prefetch.submit(path.Join(currentAbs, name))
	}
}

// rgScanOutcome 是单文件扫描的产物：stdout/stderr 分别缓存，按序落盘。
type rgScanOutcome struct {
	stdout string
	stderr string
	state  grepRunState
	err    error
}

// rgScanOne 扫描单个文件，输出写入私有缓冲，不碰共享 inv/state。
func rgScanOne(ctx context.Context, inv *Invocation, opts *rgOptions, matcher grepMatcher, record rgFileRecord) rgScanOutcome {
	var out rgScanOutcome
	if err := walkCtxErr(ctx); err != nil {
		out.err = err
		return out
	}
	data, skip, err := rgReadCandidate(ctx, inv, opts, record)
	if err != nil {
		if grepShouldPropagateError(err) {
			out.err = err
			return out
		}
		var stderr bytes.Buffer
		sub := *inv
		sub.Stderr = &stderr
		grepNoteFileError(&sub, &opts.grep, &out.state, record.displayOrAbs(), err)
		out.stderr = stderr.String()
		return out
	}
	if skip != "" {
		if opts.json && skip != rgSkipBinary {
			out.stdout = rgJSONSkipMessage(record.displayOrAbs(), skip)
		}
		return out
	}
	if opts.json {
		out.stdout, out.state.matchedAny = rgJSONSearch(data, record.displayOrAbs(), matcher, &opts.grep)
		return out
	}
	var stdout bytes.Buffer
	sub := *inv
	sub.Stdout = &stdout
	if err := writeGrepResult(&sub, matcher, data, record.displayOrAbs(), record.showName, &opts.grep, &out.state); err != nil {
		out.err = err
		return out
	}
	out.stdout = stdout.String()
	return out
}

// rgFlushOutcome 按记录顺序把一个文件的产物落到真正的 inv/state。
func rgFlushOutcome(inv *Invocation, state *grepRunState, out rgScanOutcome) error {
	if out.err != nil {
		return out.err
	}
	state.matchedAny = state.matchedAny || out.state.matchedAny
	state.filesWithoutMatchAny = state.filesWithoutMatchAny || out.state.filesWithoutMatchAny
	state.hadError = state.hadError || out.state.hadError
	state.quietMatched = state.quietMatched || out.state.quietMatched
	if out.stderr != "" {
		if _, err := io.WriteString(inv.Stderr, out.stderr); err != nil {
			return err
		}
	}
	if out.stdout != "" {
		if _, err := io.WriteString(inv.Stdout, out.stdout); err != nil {
			return err
		}
	}
	return nil
}
