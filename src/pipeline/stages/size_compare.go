package stages

import (
	"fmt"
	"os"
)

// SizeComparison 是一次（或一组）转码前后的体积统计。
type SizeComparison struct {
	SourceBytes int64
	OutputBytes int64
	Count       int
}

func (c *SizeComparison) add(src, out int64) {
	c.SourceBytes += src
	c.OutputBytes += out
	c.Count++
}

// fileSize 返回文件大小；失败时返回 -1。
func fileSize(path string) int64 {
	info, err := os.Stat(path)
	if err != nil {
		return -1
	}
	return info.Size()
}

var sizeUnits = []string{"B", "KB", "MB", "GB", "TB", "PB"}

// FormatByteSize 以易读单位格式化字节数（1024 进制）。
func FormatByteSize(n int64) string {
	if n < 0 {
		n = -n
	}
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(sizeUnits)-1 {
		v /= 1024
		i++
	}
	if v >= 100 {
		return fmt.Sprintf("%.1f %s", v, sizeUnits[i])
	}
	return fmt.Sprintf("%.2f %s", v, sizeUnits[i])
}

// FormatSizeComparison 生成转码前后体积对比的日志行。
// 例：体积对比: 原文件 2.31 GB -> 输出 812.4 MB，节省 1.51 GB (64.8%)，压缩比 0.35
// 输出更大时：...，增大 120.5 MB (15.2%)，压缩比 1.15
func FormatSizeComparison(src, out int64) string {
	head := fmt.Sprintf("体积对比: 原文件 %s -> 输出 %s", FormatByteSize(src), FormatByteSize(out))
	if src <= 0 {
		return head
	}
	ratio := float64(out) / float64(src)
	switch {
	case out < src:
		saved := src - out
		return fmt.Sprintf("%s，节省 %s (%.1f%%)，压缩比 %.2f", head, FormatByteSize(saved), float64(saved)/float64(src)*100, ratio)
	case out > src:
		grew := out - src
		return fmt.Sprintf("%s，增大 %s (%.1f%%)，压缩比 %.2f", head, FormatByteSize(grew), float64(grew)/float64(src)*100, ratio)
	default:
		return fmt.Sprintf("%s，体积不变，压缩比 1.00", head)
	}
}

// recordSizeComparison 统计一次成功转码的源文件与输出体积（源文件此时尚未删除）。
func (s *ConvertMkvHevcStage) recordSizeComparison(log hevcLogger, srcs []string, output string, prefix string) {
	out := fileSize(output)
	if out < 0 {
		return
	}
	var src int64
	for _, p := range srcs {
		n := fileSize(p)
		if n < 0 {
			return
		}
		src += n
	}
	s.sizes.add(src, out)
	line := FormatSizeComparison(src, out)
	if prefix != "" {
		line = prefix + line
	}
	s.logs += line + "\n"
	log.Infof("MKV/H.265 %s", line)
}

// GetSizeComparison 返回本阶段成功转码的源文件与输出体积合计（实现 pipeline.SizeReporter）。
func (s *ConvertMkvHevcStage) GetSizeComparison() (sourceBytes, outputBytes int64, ok bool) {
	return s.sizes.SourceBytes, s.sizes.OutputBytes, s.sizes.Count > 0
}
