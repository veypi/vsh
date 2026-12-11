package builtins

// rg_read.go：候选文件的「先嗅探、后全读」。
//
// 此前 rg 对每个候选文件 readAllFile 全量读入再判二进制：大树里的
// tar/视频/压缩 bundle 每次搜索都被完整读一遍（2026-12-12 实测：ivec 全树
// 搜索读 178MB 的 jdk17.tar.gz 只为发现它是二进制）。现在先取头部 64KB：
//   - 二进制：头部含 NUL 即跳过（原生 rg 同样只看头部，不再要求全文无 NUL）；
//   - --max-filesize：超过上限直接跳过，完全不读内容；
//   - --skip-minified：命名约定（*.min.js 等）或「≥32KB 且头部换行 < 32」
//     判定为压缩/单行文件，跳过。
// 头部采样同时就是要扫描的内容前缀，经 MultiReader 拼回流，不重复读。

import (
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
)

const rgSniffHeadBytes = 64 << 10

// rgReadFileLimit 等跳过原因，供 --json 的 skip message 使用。
const (
	rgSkipBinary   = "binary"
	rgSkipMinified = "minified"
	rgSkipTooLarge = "too_large"
)

// rgReadCandidate 返回可扫描内容；skip 非空表示该文件被嗅探跳过。
func rgReadCandidate(ctx context.Context, inv *Invocation, opts *rgOptions, record rgFileRecord) (data []byte, skip string, err error) {
	if !record.skipBinary && !opts.skipMinified && opts.maxFileSize <= 0 {
		// 显式单文件路径且无嗅探选项：保持原有行为（全文读取、不跳二进制）。
		data, _, err := readAllFile(ctx, inv, record.abs)
		return data, "", err
	}

	file, _, err := openRead(ctx, inv, record.abs)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = file.Close() }()

	var size int64 = -1
	if info, serr := file.Stat(); serr == nil {
		size = info.Size()
	}
	if opts.maxFileSize > 0 && size > opts.maxFileSize {
		return nil, rgSkipTooLarge, nil
	}

	head := make([]byte, rgSniffHeadBytes)
	n, rerr := io.ReadFull(file, head)
	if rerr != nil && rerr != io.EOF && rerr != io.ErrUnexpectedEOF {
		return nil, "", rerr
	}
	head = head[:n]
	if record.skipBinary && rgIsBinaryData(head) {
		return nil, rgSkipBinary, nil
	}
	if opts.skipMinified && rgIsMinifiedCandidate(record.displayOrAbs(), head, size) {
		return nil, rgSkipMinified, nil
	}

	data, err = readAllReader(ctx, inv, io.MultiReader(bytes.NewReader(head), file))
	if err != nil {
		return nil, "", err
	}
	return data, "", nil
}

var rgMinifiedNameSuffixes = []string{".min.js", ".min.css", ".min.mjs"}

// rgIsMinifiedCandidate 是 minified/单行文件的轻量判定：命名约定零 I/O，
// 否则看头部采样的换行密度。不做全文件平均行长兜底（那需要再读一遍全文，
// 与嗅探省 I/O 的目标相悖）；落在可疑区间的文件按正常文件处理。
func rgIsMinifiedCandidate(name string, head []byte, size int64) bool {
	for _, suffix := range rgMinifiedNameSuffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	if size < 32<<10 || len(head) == 0 {
		return false
	}
	return bytes.Count(head, []byte{'\n'}) < 32
}

// parseRGFileSize 解析 --max-filesize 的字节数，支持 K/M/G 后缀（1024 进制）。
func parseRGFileSize(value string) (int64, error) {
	s := strings.TrimSpace(value)
	if s == "" {
		return 0, strconv.ErrSyntax
	}
	mult := int64(1)
	last := s[len(s)-1]
	switch last {
	case 'k', 'K':
		mult = 1 << 10
	case 'm', 'M':
		mult = 1 << 20
	case 'g', 'G':
		mult = 1 << 30
	}
	if mult != 1 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n < 0 {
		return 0, strconv.ErrSyntax
	}
	return n * mult, nil
}
