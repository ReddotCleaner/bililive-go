package stages

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/bililive-go/bililive-go/src/pkg/utils"
)

// ErrMergeIncompatible 表示分段的编码/分辨率/音频参数不一致，无法用 concat 解复用器直接拼接。
var ErrMergeIncompatible = errors.New("segments are not compatible for concat")

// HevcConcatListPrefix 是合并转码时 concat 列表文件的文件名前缀。
const HevcConcatListPrefix = ".hevc_concat_"

var (
	mediaDurationPattern   = regexp.MustCompile(`Duration: (\d+):(\d{2}):(\d{2}(?:\.\d+)?)`)
	mediaVideoLinePattern  = regexp.MustCompile(`(?m)^\s*Stream #0:\d+(?:\[[^\]]*\])?(?:\([^)]*\))?: Video: ([A-Za-z0-9_]+).*$`)
	mediaAudioLinePattern  = regexp.MustCompile(`(?m)^\s*Stream #0:\d+(?:\[[^\]]*\])?(?:\([^)]*\))?: Audio: ([A-Za-z0-9_]+)[^,]*(?:, (\d+) Hz)?(?:, ([^,]+))?.*$`)
	mediaResolutionPattern = regexp.MustCompile(`, (\d{2,5})x(\d{2,5})`)
)

// mediaInfo 是从 ffmpeg -i 输出中解析出的关键参数。
type mediaInfo struct {
	VideoCodec    string
	Width, Height int
	AudioCodec    string
	SampleRate    string
	Channels      string
	Duration      float64 // 秒；未知为 0
}

// parseMediaInfo 解析 ffmpeg -i 的 stderr 输出（只看首路视频和首路音频）。
func parseMediaInfo(out string) mediaInfo {
	var info mediaInfo
	if m := mediaDurationPattern.FindStringSubmatch(out); m != nil {
		h, _ := strconv.Atoi(m[1])
		mi, _ := strconv.Atoi(m[2])
		sec, _ := strconv.ParseFloat(m[3], 64)
		info.Duration = float64(h*3600+mi*60) + sec
	}
	if m := mediaVideoLinePattern.FindStringSubmatch(out); m != nil {
		info.VideoCodec = strings.ToLower(m[1])
		if r := mediaResolutionPattern.FindStringSubmatch(m[0]); r != nil {
			info.Width, _ = strconv.Atoi(r[1])
			info.Height, _ = strconv.Atoi(r[2])
		}
	}
	if m := mediaAudioLinePattern.FindStringSubmatch(out); m != nil {
		info.AudioCodec = strings.ToLower(m[1])
		info.SampleRate = m[2]
		info.Channels = strings.TrimSpace(m[3])
	}
	return info
}

// probeMediaInfo 用 ffmpeg -i 探测文件参数（不依赖 ffprobe）。
func probeMediaInfo(ctx context.Context, ffmpegPath, input string) mediaInfo {
	var buf headBuffer
	buf.max = hevcProbeMaxBytes
	args := append([]string{"-hide_banner", "-nostdin"}, getFFmpegInputArgs(input)...)
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = &buf
	_ = cmd.Run()
	return parseMediaInfo(buf.String())
}

// checkConcatCompatible 要求所有分段视频编码、分辨率一致，音频编码、采样率、声道一致（或都没有音频）。
func checkConcatCompatible(paths []string, infos []mediaInfo) error {
	if len(infos) == 0 {
		return nil
	}
	first := infos[0]
	if first.VideoCodec == "" || first.Width == 0 || first.Height == 0 {
		return fmt.Errorf("%w: cannot probe video stream of %s", ErrMergeIncompatible, paths[0])
	}
	for i, info := range infos[1:] {
		p := paths[i+1]
		switch {
		case info.VideoCodec != first.VideoCodec:
			return fmt.Errorf("%w: video codec %s (%s) != %s (%s)", ErrMergeIncompatible, info.VideoCodec, p, first.VideoCodec, paths[0])
		case info.Width != first.Width || info.Height != first.Height:
			return fmt.Errorf("%w: resolution %dx%d (%s) != %dx%d (%s)", ErrMergeIncompatible, info.Width, info.Height, p, first.Width, first.Height, paths[0])
		case info.AudioCodec != first.AudioCodec:
			return fmt.Errorf("%w: audio codec %q (%s) != %q (%s)", ErrMergeIncompatible, info.AudioCodec, p, first.AudioCodec, paths[0])
		case info.SampleRate != first.SampleRate || info.Channels != first.Channels:
			return fmt.Errorf("%w: audio format %s Hz %s (%s) != %s Hz %s (%s)", ErrMergeIncompatible, info.SampleRate, info.Channels, p, first.SampleRate, first.Channels, paths[0])
		}
	}
	return nil
}

// concatQuote 按 ffmpeg concat 列表语法给路径加单引号，内部单引号写作 '\”。
func concatQuote(path string) string {
	return "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
}

// writeConcatList 写 concat 解复用器的文件列表（使用绝对路径）。
func writeConcatList(listPath string, sources []string) error {
	var b strings.Builder
	b.WriteString("ffconcat version 1.0\n")
	for _, src := range sources {
		abs, err := filepath.Abs(src)
		if err != nil {
			return err
		}
		b.WriteString("file ")
		b.WriteString(concatQuote(abs))
		b.WriteString("\n")
	}
	return os.WriteFile(listPath, []byte(b.String()), 0o644)
}

// BuildHevcConcatArgs 构建“concat 解复用器拼接 + 转码为 MKV/H.265”的 ffmpeg 参数。
// +genpts 为缺失时间戳的 FLV 分段补 PTS；concat 解复用器会按顺序把各段时间戳接续起来。
func BuildHevcConcatArgs(listFile, output string, opts HevcOptions, copyVideo bool) []string {
	opts = opts.normalized()
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "warning", "-y",
		"-fflags", "+genpts+discardcorrupt",
		"-err_detect", "ignore_err",
		"-f", "concat", "-safe", "0",
		"-i", listFile,
		"-map", "0:v:0?",
		"-map", "0:a?",
	}
	if copyVideo {
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args, "-c:v", opts.VideoCodec)
		args = append(args, hevcQualityArgs(opts)...)
	}
	args = append(args, "-c:a", opts.AudioCodec)
	args = append(args, opts.ExtraArgs...)
	args = append(args, "-avoid_negative_ts", "make_zero", "-f", "matroska", output)
	return args
}

// MergeToMkvHevc 按给定顺序把多个分段拼接并转码为一个 MKV/H.265 文件，输出以第一个分段命名（规则同单文件转码，含输出目录）。
// 参数不一致、ffmpeg 失败、输出为空或时长明显短于各段之和时返回错误，此时不会产生输出文件，源文件保持不变。
func MergeToMkvHevc(ctx context.Context, log hevcLogger, ffmpegPath string, sources []string, opts HevcOptions, outputDir, outPutPath string) (HevcResult, error) {
	opts = opts.normalized()
	if len(sources) == 0 {
		return HevcResult{}, errors.New("no segments to merge")
	}
	infos := make([]mediaInfo, len(sources))
	totalDuration := 0.0
	durationKnown := true
	allHevc := true
	for i, src := range sources {
		infos[i] = probeMediaInfo(ctx, ffmpegPath, src)
		if infos[i].Duration <= 0 {
			durationKnown = false
		}
		totalDuration += infos[i].Duration
		if infos[i].VideoCodec != "hevc" {
			allHevc = false
		}
	}
	if ctx.Err() != nil {
		return HevcResult{}, ctx.Err()
	}
	if err := checkConcatCompatible(sources, infos); err != nil {
		return HevcResult{}, err
	}

	outputPath := utils.HevcMkvOutputPath(sources[0], outputDir, outPutPath)
	for _, src := range sources {
		if sameFile(src, outputPath) {
			return HevcResult{}, fmt.Errorf("output path %s would overwrite segment %s", outputPath, src)
		}
	}
	outDir := filepath.Dir(outputPath)
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return HevcResult{}, fmt.Errorf("failed to create output directory %s: %w", outDir, err)
	}
	tempFile := utils.HevcMkvTempPath(outputPath)
	listFile := filepath.Join(outDir, HevcConcatListPrefix+strings.TrimSuffix(filepath.Base(outputPath), filepath.Ext(outputPath))+".txt")
	if err := writeConcatList(listFile, sources); err != nil {
		return HevcResult{}, fmt.Errorf("failed to write concat list: %w", err)
	}
	defer os.Remove(listFile)

	copyVideo := allHevc && len(opts.ExtraArgs) == 0
	args := BuildHevcConcatArgs(listFile, tempFile, opts, copyVideo)
	result := HevcResult{Command: ffmpegPath + " " + strings.Join(args, " ")}
	log.Infof("MKV/H.265 合并转码 %d 个分段 -> %s (%s, crf %s, preset %s, copyVideo=%v)", len(sources), outputPath, opts.VideoCodec, opts.Crf, opts.Preset, copyVideo)
	log.Infof("MKV/H.265 合并 FFmpeg 命令: %s", result.Command)

	_ = os.Remove(tempFile)
	stderr := &tailBuffer{max: hevcStderrTailBytes}
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = stderr
	if err := cmd.Run(); err != nil {
		_ = os.Remove(tempFile)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		tail := strings.TrimSpace(stderr.String())
		return result, fmt.Errorf("ffmpeg concat failed: %w\nstderr tail: %s", err, tail)
	}
	if warn := strings.TrimSpace(stderr.String()); warn != "" {
		log.Warnf("MKV/H.265 合并转码存在警告:\n%s", warn)
	}
	if info, err := os.Stat(tempFile); err != nil || info.Size() == 0 {
		_ = os.Remove(tempFile)
		return result, fmt.Errorf("merged temp file was not created or is empty: %s", tempFile)
	}
	if durationKnown && totalDuration > 0 {
		outDuration := probeMediaInfo(ctx, ffmpegPath, tempFile).Duration
		if outDuration <= 0 || outDuration < totalDuration*0.9-2 {
			_ = os.Remove(tempFile)
			return result, fmt.Errorf("merged duration %.1fs is much shorter than the segments' total %.1fs", outDuration, totalDuration)
		}
		if math.Abs(outDuration-totalDuration) > 2 {
			log.Warnf("MKV/H.265 合并后时长 %.1fs 与各分段之和 %.1fs 相差较大", outDuration, totalDuration)
		}
	}
	if info, err := os.Stat(sources[len(sources)-1]); err == nil {
		_ = os.Chtimes(tempFile, info.ModTime(), info.ModTime())
	}
	if err := os.Rename(tempFile, outputPath); err != nil {
		_ = os.Remove(tempFile)
		return result, fmt.Errorf("failed to rename temp file: %w", err)
	}
	result.Output = outputPath
	return result, nil
}
