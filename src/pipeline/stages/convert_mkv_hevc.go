package stages

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/bililive-go/bililive-go/src/configs"
	"github.com/bililive-go/bililive-go/src/pipeline"
	"github.com/bililive-go/bililive-go/src/pkg/livelogger"
	"github.com/bililive-go/bililive-go/src/pkg/utils"
	"github.com/bililive-go/bililive-go/src/tools"
	"github.com/sirupsen/logrus"
)

const (
	// 转码失败时写入日志的 ffmpeg stderr 尾部最大字节数。
	hevcStderrTailBytes = 4 * 1024
	// 探测输入视频编码时最多保留的 ffmpeg 输出字节数。
	hevcProbeMaxBytes = 64 * 1024

	hevcDefaultCodec      = "libx265"
	hevcDefaultCrf        = "26"
	hevcDefaultPreset     = "medium"
	hevcDefaultAudioCodec = "copy"
)

var (
	// 编码器、预设、音频编码器只允许这些字符，避免被当作 ffmpeg 选项解析。
	hevcNamePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.:-]*$")
	// CRF / CQ / QP 等质量值只接受非负数字。
	hevcQualityPattern = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)
	// 匹配 ffmpeg -i 输出中的首个视频流，如 "Stream #0:0: Video: hevc (Main), yuv420p..."。
	hevcVideoStreamPattern = regexp.MustCompile(`Stream #0:\d+(?:\[[^\]]*\])?(?:\([^)]*\))?: Video: ([A-Za-z0-9_]+)`)
)

// HevcOptions 是 MKV/H.265 转码阶段的编码参数。
type HevcOptions struct {
	VideoCodec string   // 视频编码器，默认 libx265；也可以是 hevc_nvenc / hevc_qsv / hevc_vaapi 等
	Crf        string   // 质量值：libx265 的 -crf，nvenc 的 -cq，qsv 的 -global_quality，vaapi 的 -qp
	Preset     string   // 编码预设，空表示不传 -preset
	AudioCodec string   // 音频编码器，默认 copy
	ExtraArgs  []string // 追加到输出文件之前的额外 ffmpeg 参数（可覆盖前面的默认值）
}

// normalized 返回补全默认值后的参数副本；非法值回退到默认值，避免注入 ffmpeg 选项。
func (o HevcOptions) normalized() HevcOptions {
	if !hevcNamePattern.MatchString(o.VideoCodec) {
		o.VideoCodec = hevcDefaultCodec
	}
	if !hevcQualityPattern.MatchString(o.Crf) {
		o.Crf = hevcDefaultCrf
	}
	if o.Preset != "" && !hevcNamePattern.MatchString(o.Preset) {
		o.Preset = hevcDefaultPreset
	}
	if !hevcNamePattern.MatchString(o.AudioCodec) {
		o.AudioCodec = hevcDefaultAudioCodec
	}
	return o
}

// hevcLimiter 是进程内所有 MKV/H.265 转码共用的并发限制器。
// 转码很吃 CPU/GPU，因此不同直播间的任务也要共同排队，而不是各自并发。
var hevcLimiter = newSlotLimiter()

// slotLimiter 是并发上限可在每次获取时变化的计数信号量。
type slotLimiter struct {
	mu      sync.Mutex
	running int
	wake    chan struct{}
}

func newSlotLimiter() *slotLimiter {
	return &slotLimiter{wake: make(chan struct{})}
}

// acquire 等待直到运行数低于 limit；ctx 取消时返回错误。limit < 1 按 1 处理。
func (l *slotLimiter) acquire(ctx context.Context, limit int) error {
	if limit < 1 {
		limit = 1
	}
	for {
		l.mu.Lock()
		if l.running < limit {
			l.running++
			l.mu.Unlock()
			return nil
		}
		wake := l.wake
		l.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func (l *slotLimiter) release() {
	l.mu.Lock()
	l.running--
	close(l.wake)
	l.wake = make(chan struct{})
	l.mu.Unlock()
}

// ConvertMkvHevcStage 将每个录制文件转码为 MKV 容器 + H.265 视频。
type ConvertMkvHevcStage struct {
	opts          HevcOptions
	deleteSource  bool
	maxConcurrent int
	outputDir     string
	sizes         SizeComparison
	merge         bool // merge_mkv_hevc：把输入的多个分段合并为一个文件后转码
	commands      []string
	logs          string
}

// NewConvertMkvHevcStage 创建 MKV/H.265 转码阶段工厂。
func NewConvertMkvHevcStage(config pipeline.StageConfig) (pipeline.Stage, error) {
	extraArgs, err := SplitCommandLine(config.GetStringOption(pipeline.OptionExtraArgs, ""))
	if err != nil {
		return nil, fmt.Errorf("invalid extra_args: %w", err)
	}
	opts := HevcOptions{
		VideoCodec: config.GetStringOption(pipeline.OptionCodec, hevcDefaultCodec),
		Crf:        config.GetStringOption(pipeline.OptionCrf, hevcDefaultCrf),
		Preset:     config.GetStringOption(pipeline.OptionPreset, hevcDefaultPreset),
		AudioCodec: config.GetStringOption(pipeline.OptionAudioCodec, hevcDefaultAudioCodec),
		ExtraArgs:  extraArgs,
	}.normalized()
	return &ConvertMkvHevcStage{
		opts:          opts,
		deleteSource:  config.GetBoolOption(pipeline.OptionDeleteSource, false),
		maxConcurrent: getIntOption(config, pipeline.OptionMaxConcurrent, 1),
		outputDir:     strings.TrimSpace(config.GetStringOption(pipeline.OptionOutputDir, "")),
	}, nil
}

// NewMergeMkvHevcStage 创建同场分段合并转码阶段：输入的多个分段按顺序拼接后只转码一次，失败时逐个转码。
func NewMergeMkvHevcStage(config pipeline.StageConfig) (pipeline.Stage, error) {
	st, err := NewConvertMkvHevcStage(config)
	if err != nil {
		return nil, err
	}
	st.(*ConvertMkvHevcStage).merge = true
	return st, nil
}

func (s *ConvertMkvHevcStage) Name() string {
	if s.merge {
		return pipeline.StageNameMergeMkvHevc
	}
	return pipeline.StageNameConvertMkvHevc
}

func (s *ConvertMkvHevcStage) GetCommands() []string {
	return s.commands
}

func (s *ConvertMkvHevcStage) GetLogs() string {
	return s.logs
}

// Execute 依次转码输入中的每个“最终”视频文件（多分段录制会逐个文件转码）。
//
// 输入里被其他视频文件引用为 SourcePath 的文件是上游阶段（如 convert_mp4、烧录字幕）
// 的中间产物，它们的成品已经在列表中，因此只转码链条末端的文件，避免同一场直播重复转码。
// 单个文件转码失败不会中断管道：保留原文件原样传给后续阶段，并把 ffmpeg stderr 尾部写入日志。
func (s *ConvertMkvHevcStage) Execute(ctx *pipeline.PipelineContext, input []pipeline.FileInfo) ([]pipeline.FileInfo, error) {
	if len(input) == 0 {
		s.logs = "没有输入文件"
		return input, nil
	}
	logger := ctx.Logger
	var log hevcLogger = logger
	if logger == nil {
		log = &livelogger.LiveLogger{Entry: logrus.NewEntry(logrus.StandardLogger())}
	}

	ffmpegPath, err := resolveFFmpegPath(ctx)
	if err != nil {
		s.logs = err.Error()
		return nil, err
	}

	if s.merge {
		if candidates := hevcCandidates(input); len(candidates) >= 2 {
			return s.executeMerge(ctx, log, ffmpegPath, input, candidates)
		}
	}
	return s.executeEach(ctx, log, ffmpegPath, input)
}

// hevcCandidates 返回需要转码的“最终”视频文件：非删除标记、未被其他视频引用为 SourcePath、且仍存在于磁盘。
func hevcCandidates(input []pipeline.FileInfo) []pipeline.FileInfo {
	superseded := make(map[string]bool)
	for _, f := range input {
		if f.Type == pipeline.FileTypeVideo && f.SourcePath != "" {
			superseded[f.SourcePath] = true
		}
	}
	var out []pipeline.FileInfo
	for _, f := range input {
		if f.Type != pipeline.FileTypeVideo || f.Deletable || superseded[f.Path] {
			continue
		}
		if _, err := os.Stat(f.Path); err != nil {
			continue
		}
		out = append(out, f)
	}
	return out
}

// executeMerge 把多个分段合并转码为一个文件；任何失败都退回逐个转码，源文件始终保留到成功之后。
func (s *ConvertMkvHevcStage) executeMerge(ctx *pipeline.PipelineContext, log hevcLogger, ffmpegPath string, input, candidates []pipeline.FileInfo) ([]pipeline.FileInfo, error) {
	paths := make([]string, len(candidates))
	for i, f := range candidates {
		paths[i] = f.Path
	}
	if acquireErr := hevcLimiter.acquire(ctx.Ctx, s.maxConcurrent); acquireErr != nil {
		s.logs += fmt.Sprintf("等待转码槽位被中断: %s\n", acquireErr.Error())
		return nil, acquireErr
	}
	result, mergeErr := MergeToMkvHevc(ctx.Ctx, log, ffmpegPath, paths, s.opts, s.outputDir, currentOutPutPath())
	hevcLimiter.release()
	if result.Command != "" {
		s.commands = append(s.commands, result.Command)
	}
	if mergeErr != nil {
		if ctx.Ctx.Err() != nil {
			s.logs += "合并转码被取消\n"
			return nil, ctx.Ctx.Err()
		}
		s.logs += fmt.Sprintf("合并 %d 个分段失败，改为逐个转码: %s\n", len(paths), mergeErr.Error())
		log.Warnf("MKV/H.265 合并 %d 个分段失败，改为逐个转码: %v", len(paths), mergeErr)
		return s.executeEach(ctx, log, ffmpegPath, input)
	}

	merged := pipeline.NewVideoFileInfo(result.Output)
	merged.SourcePath = paths[0]
	s.recordSizeComparison(log, paths, result.Output, fmt.Sprintf("合并 %d 个分段: ", len(paths)))
	isCandidate := make(map[string]bool, len(paths))
	for _, p := range paths {
		isCandidate[p] = true
	}
	output := []pipeline.FileInfo{merged}
	for _, f := range input {
		if isCandidate[f.Path] && s.deleteSource && !strings.EqualFold(f.Path, result.Output) {
			f.Deletable = true
			s.logs += fmt.Sprintf("已标记原始分段待删除: %s\n", f.Path)
		}
		output = append(output, f)
	}
	s.logs += fmt.Sprintf("合并转码完成: %d 个分段 -> %s\n", len(paths), filepath.Base(result.Output))
	log.Infof("MKV/H.265 合并转码完成: %d 个分段 -> %s", len(paths), result.Output)
	return output, nil
}

// executeEach 逐个转码每个最终视频文件。
func (s *ConvertMkvHevcStage) executeEach(ctx *pipeline.PipelineContext, log hevcLogger, ffmpegPath string, input []pipeline.FileInfo) ([]pipeline.FileInfo, error) {
	superseded := make(map[string]bool)
	for _, f := range input {
		if f.Type == pipeline.FileTypeVideo && f.SourcePath != "" {
			superseded[f.SourcePath] = true
		}
	}

	var output []pipeline.FileInfo
	for _, file := range input {
		if file.Type != pipeline.FileTypeVideo || file.Deletable || superseded[file.Path] {
			output = append(output, file)
			continue
		}
		if _, statErr := os.Stat(file.Path); os.IsNotExist(statErr) {
			s.logs += fmt.Sprintf("文件不存在: %s\n", file.Path)
			continue
		}

		if acquireErr := hevcLimiter.acquire(ctx.Ctx, s.maxConcurrent); acquireErr != nil {
			s.logs += fmt.Sprintf("等待转码槽位被中断: %s\n", acquireErr.Error())
			return nil, acquireErr
		}
		result, convErr := TranscodeToMkvHevcTo(ctx.Ctx, log, ffmpegPath, file.Path, s.opts, s.outputDir, currentOutPutPath())
		hevcLimiter.release()
		if result.Command != "" {
			s.commands = append(s.commands, result.Command)
		}

		if convErr != nil {
			if ctx.Ctx.Err() != nil {
				s.logs += fmt.Sprintf("转码被取消: %s\n", file.Path)
				return nil, ctx.Ctx.Err()
			}
			// 保留原文件，继续处理其余分段；原文件不会被标记删除。
			s.logs += fmt.Sprintf("MKV/H.265 转码失败，保留原文件 %s: %s\n", file.Path, convErr.Error())
			log.Errorf("MKV/H.265 转码失败，保留原文件 %s: %v", file.Path, convErr)
			output = append(output, file)
			continue
		}
		if result.Skipped {
			s.logs += fmt.Sprintf("跳过转码: %s (%s)\n", filepath.Base(file.Path), result.SkipReason)
			log.Infof("跳过 MKV/H.265 转码: %s (%s)", file.Path, result.SkipReason)
			output = append(output, file)
			continue
		}

		converted := pipeline.NewVideoFileInfo(result.Output)
		converted.SourcePath = file.Path
		output = append(output, converted)
		s.recordSizeComparison(log, []string{file.Path}, result.Output, filepath.Base(file.Path)+": ")
		if s.deleteSource && !strings.EqualFold(file.Path, result.Output) {
			// 由 Executor 在整个管道成功后统一删除。
			file.Deletable = true
			s.logs += fmt.Sprintf("已标记原始文件待删除: %s\n", file.Path)
		}
		output = append(output, file)
		s.logs += fmt.Sprintf("转码完成: %s -> %s\n", filepath.Base(file.Path), filepath.Base(result.Output))
		log.Infof("MKV/H.265 转码完成: %s", result.Output)
	}
	if s.sizes.Count > 1 {
		line := "合计 " + FormatSizeComparison(s.sizes.SourceBytes, s.sizes.OutputBytes)
		s.logs += line + "\n"
		log.Infof("MKV/H.265 %s", line)
	}
	return output, nil
}

// hevcLogger 是转码函数需要的最小日志接口，LiveLogger 满足它。
type hevcLogger interface {
	Infof(format string, args ...any)
	Warnf(format string, args ...any)
	Errorf(format string, args ...any)
}

// HevcResult 是单个文件转码的结果。
type HevcResult struct {
	Output     string // 成功时的输出文件路径
	Command    string // 实际执行的 ffmpeg 命令行
	Skipped    bool   // 无需转码（源文件已经是 MKV + HEVC）
	SkipReason string
}

// TranscodeToMkvHevc 把 src 转码为同目录同名的 MKV/H.265 文件：
// 先写入隐藏的临时文件，成功后再原子重命名为最终文件；失败时清理临时文件，源文件保持不变。
// 源文件视频已经是 HEVC 且未指定额外参数时，直接复制视频流（仅换封装），避免二次有损编码。
func TranscodeToMkvHevc(ctx context.Context, log hevcLogger, ffmpegPath, src string, opts HevcOptions) (HevcResult, error) {
	return TranscodeToMkvHevcTo(ctx, log, ffmpegPath, src, opts, "", "")
}

// currentOutPutPath 返回全局配置中的 out_put_path，用于绝对输出目录时保留子目录结构。
func currentOutPutPath() string {
	if cfg := configs.GetCurrentConfig(); cfg != nil {
		return cfg.OutPutPath
	}
	return ""
}

// TranscodeToMkvHevcTo 与 TranscodeToMkvHevc 相同，但可指定输出目录 outputDir（见 utils.HevcMkvOutputDir）。
// outputDir 为空时输出到源文件所在目录。
func TranscodeToMkvHevcTo(ctx context.Context, log hevcLogger, ffmpegPath, src string, opts HevcOptions, outputDir, outPutPath string) (HevcResult, error) {
	opts = opts.normalized()
	outputPath := utils.HevcMkvOutputPath(src, outputDir, outPutPath)
	if sameFile(src, outputPath) {
		return HevcResult{}, fmt.Errorf("output path %s would overwrite the source", outputPath)
	}

	srcCodec := probeVideoCodec(ctx, ffmpegPath, src)
	srcIsHevc := srcCodec == "hevc"
	if srcIsHevc && strings.EqualFold(filepath.Ext(src), ".mkv") {
		return HevcResult{Skipped: true, SkipReason: "源文件已经是 MKV + HEVC"}, nil
	}
	copyVideo := srcIsHevc && len(opts.ExtraArgs) == 0

	if err := os.MkdirAll(filepath.Dir(outputPath), 0o755); err != nil {
		return HevcResult{}, fmt.Errorf("failed to create output directory %s: %w", filepath.Dir(outputPath), err)
	}
	// 临时文件与最终文件在同一目录，保证重命名不跨文件系统。
	tempFile := utils.HevcMkvTempPath(outputPath)
	args := BuildHevcFFmpegArgs(src, tempFile, opts, copyVideo)
	result := HevcResult{Command: ffmpegPath + " " + strings.Join(args, " ")}

	if copyVideo {
		log.Infof("MKV/H.265: 源视频已是 HEVC，仅转封装: %s -> %s", src, outputPath)
	} else {
		log.Infof("MKV/H.265 转码: %s -> %s (%s, crf %s, preset %s)", src, outputPath, opts.VideoCodec, opts.Crf, opts.Preset)
	}
	log.Infof("MKV/H.265 FFmpeg 命令: %s", result.Command)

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
		log.Errorf("ffmpeg 转码失败 %s: %v\nffmpeg stderr (末尾):\n%s", src, err, tail)
		return result, fmt.Errorf("ffmpeg failed for %s: %w\nstderr tail: %s", src, err, tail)
	}
	if warn := strings.TrimSpace(stderr.String()); warn != "" {
		log.Warnf("MKV/H.265 转码存在警告: %s\n%s", src, warn)
	}

	if info, err := os.Stat(tempFile); err != nil || info.Size() == 0 {
		_ = os.Remove(tempFile)
		return result, fmt.Errorf("temp file was not created or is empty: %s", tempFile)
	}
	// 尽量保留源文件的修改时间，便于按时间排序。
	if info, err := os.Stat(src); err == nil {
		_ = os.Chtimes(tempFile, info.ModTime(), info.ModTime())
	}
	if err := os.Rename(tempFile, outputPath); err != nil {
		_ = os.Remove(tempFile)
		return result, fmt.Errorf("failed to rename temp file: %w", err)
	}
	result.Output = outputPath
	return result, nil
}

// BuildHevcFFmpegArgs 构建转码 ffmpeg 参数。copyVideo 为 true 时视频流直接复制。
func BuildHevcFFmpegArgs(input, output string, opts HevcOptions, copyVideo bool) []string {
	opts = opts.normalized()
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "warning", "-y"}
	args = append(args, getFFmpegInputArgs(input)...)
	args = append(args,
		// 保留首路视频和全部音轨；允许纯音频或无音频录制。字幕/数据流不映射。
		"-map", "0:v:0?",
		"-map", "0:a?",
		"-map_metadata", "0",
		"-map_chapters", "0",
	)
	if copyVideo {
		args = append(args, "-c:v", "copy")
	} else {
		args = append(args, "-c:v", opts.VideoCodec)
		args = append(args, hevcQualityArgs(opts)...)
	}
	args = append(args, "-c:a", opts.AudioCodec)
	args = append(args, opts.ExtraArgs...)
	args = append(args, "-f", "matroska", output)
	return args
}

// hevcQualityArgs 按编码器给出质量/预设参数。未知编码器不传质量参数，由 extra_args 自行指定。
func hevcQualityArgs(opts HevcOptions) []string {
	var args []string
	addPreset := func() {
		if opts.Preset != "" {
			args = append(args, "-preset", opts.Preset)
		}
	}
	switch opts.VideoCodec {
	case "libx265":
		args = append(args, "-crf", opts.Crf)
		addPreset()
		// 让 x265 只在出错时输出，避免淹没真正的 ffmpeg 错误；用户自行指定时不覆盖。
		if !containsArg(opts.ExtraArgs, "-x265-params") {
			args = append(args, "-x265-params", "log-level=error")
		}
	case "hevc_nvenc":
		args = append(args, "-rc", "vbr", "-cq", opts.Crf)
		addPreset()
	case "hevc_qsv":
		args = append(args, "-global_quality", opts.Crf)
		addPreset()
	case "hevc_vaapi", "hevc_amf":
		args = append(args, "-qp", opts.Crf)
	}
	return args
}

func containsArg(args []string, name string) bool {
	for _, a := range args {
		if a == name {
			return true
		}
	}
	return false
}

// probeVideoCodec 返回首路视频流的编码名（如 hevc、h264）；探测失败返回空串。
func probeVideoCodec(ctx context.Context, ffmpegPath, input string) string {
	var buf headBuffer
	buf.max = hevcProbeMaxBytes
	args := append([]string{"-hide_banner", "-nostdin"}, getFFmpegInputArgs(input)...)
	cmd := exec.CommandContext(ctx, ffmpegPath, args...)
	cmd.Stderr = &buf
	// 只给输入没有输出时 ffmpeg 必定非零退出，这里只需要它的 stderr。
	_ = cmd.Run()
	if m := hevcVideoStreamPattern.FindStringSubmatch(buf.String()); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}

func sameFile(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	ai, errA := os.Stat(a)
	bi, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ai, bi)
}

// resolveFFmpegPath 复用项目的 ffmpeg 查找逻辑（配置路径、remotetools、系统 PATH）。
func resolveFFmpegPath(ctx *pipeline.PipelineContext) (string, error) {
	if ctx.FFmpegPath != "" {
		return ctx.FFmpegPath, nil
	}
	// FFmpeg 可能仍在后台异步下载（首次启动场景），先等待其就绪。
	if err := tools.WaitFFmpegAsyncInitDone(ctx.Ctx, nil); err != nil {
		return "", fmt.Errorf("等待 FFmpeg 就绪被中断: %w", err)
	}
	path, err := utils.GetFFmpegPath(ctx.Ctx)
	if err != nil {
		return "", fmt.Errorf("ffmpeg not available: %w", err)
	}
	return path, nil
}

func getIntOption(config pipeline.StageConfig, key string, defaultValue int) int {
	v, ok := config.GetOption(key)
	if !ok {
		return defaultValue
	}
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64: // JSON 反序列化（任务持久化）得到 float64
		return int(n)
	case string:
		if parsed, err := strconv.Atoi(strings.TrimSpace(n)); err == nil {
			return parsed
		}
	}
	return defaultValue
}

// SplitCommandLine 按空白拆分参数，支持单/双引号包裹含空格的参数（不经过 shell，不展开变量）。
// 反斜杠只在后面紧跟引号、反斜杠时作为转义，其余保持原样，因此 Windows 路径无需双写反斜杠。
func SplitCommandLine(s string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inToken := false
	var quote rune
	runes := []rune(s)
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		switch {
		case r == '\\' && quote != '\'' && i+1 < len(runes) && (runes[i+1] == '"' || runes[i+1] == '\'' || runes[i+1] == '\\'):
			i++
			cur.WriteRune(runes[i])
			inToken = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			inToken = true
		case r == ' ' || r == '\t' || r == '\n' || r == '\r':
			if inToken {
				args = append(args, cur.String())
				cur.Reset()
				inToken = false
			}
		default:
			cur.WriteRune(r)
			inToken = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if inToken {
		args = append(args, cur.String())
	}
	return args, nil
}

// tailBuffer 只保留写入内容的最后 max 字节。
type tailBuffer struct {
	max int
	buf []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.buf = append(t.buf, p...)
	if len(t.buf) > t.max {
		t.buf = append([]byte(nil), t.buf[len(t.buf)-t.max:]...)
	}
	return len(p), nil
}

func (t *tailBuffer) String() string {
	return strings.ToValidUTF8(string(t.buf), "")
}

// headBuffer 只保留写入内容的前 max 字节，其余丢弃（但继续消费，避免子进程阻塞）。
type headBuffer struct {
	max int
	buf bytes.Buffer
}

func (h *headBuffer) Write(p []byte) (int, error) {
	if remain := h.max - h.buf.Len(); remain > 0 {
		h.buf.Write(p[:min(len(p), remain)])
	}
	return len(p), nil
}

func (h *headBuffer) String() string { return h.buf.String() }
