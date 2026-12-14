package stages

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bililive-go/bililive-go/src/pipeline"
	"github.com/bililive-go/bililive-go/src/pkg/livelogger"
	"github.com/sirupsen/logrus"
	logrustest "github.com/sirupsen/logrus/hooks/test"
	"github.com/stretchr/testify/require"
)

func TestBuildHevcFFmpegArgs(t *testing.T) {
	cases := []struct {
		name      string
		opts      HevcOptions
		copyVideo bool
		contains  []string // 必须作为连续片段出现的参数
		absent    []string
	}{
		{
			name:     "默认 libx265",
			opts:     HevcOptions{Preset: "medium"},
			contains: []string{"-c:v libx265", "-crf 26", "-preset medium", "-x265-params log-level=error", "-c:a copy", "-f matroska"},
		},
		{
			name:     "preset 为空时不传 -preset",
			opts:     HevcOptions{},
			contains: []string{"-c:v libx265", "-crf 26"},
			absent:   []string{"-preset"},
		},
		{
			name:     "自定义 crf/preset/音频",
			opts:     HevcOptions{VideoCodec: "libx265", Crf: "20", Preset: "slow", AudioCodec: "aac"},
			contains: []string{"-crf 20", "-preset slow", "-c:a aac"},
		},
		{
			name:     "nvenc 使用 cq",
			opts:     HevcOptions{VideoCodec: "hevc_nvenc", Crf: "24", Preset: "p5"},
			contains: []string{"-c:v hevc_nvenc", "-rc vbr -cq 24", "-preset p5"},
			absent:   []string{"-crf", "-x265-params"},
		},
		{
			name:     "qsv 使用 global_quality",
			opts:     HevcOptions{VideoCodec: "hevc_qsv", Crf: "25", Preset: "medium"},
			contains: []string{"-c:v hevc_qsv", "-global_quality 25", "-preset medium"},
		},
		{
			name:     "vaapi 使用 qp 且无 preset",
			opts:     HevcOptions{VideoCodec: "hevc_vaapi", Crf: "25", Preset: "medium", ExtraArgs: []string{"-vf", "format=nv12,hwupload"}},
			contains: []string{"-c:v hevc_vaapi", "-qp 25", "-vf format=nv12,hwupload"},
			absent:   []string{"-preset"},
		},
		{
			name:     "未知编码器不加质量参数",
			opts:     HevcOptions{VideoCodec: "hevc_foo"},
			contains: []string{"-c:v hevc_foo", "-c:a copy"},
			absent:   []string{"-crf", "-preset", "-cq"},
		},
		{
			name:      "视频已是 HEVC 时复制视频流",
			opts:      HevcOptions{},
			copyVideo: true,
			contains:  []string{"-c:v copy", "-c:a copy"},
			absent:    []string{"libx265", "-crf", "-preset"},
		},
		{
			name:     "extra_args 位于输出之前并可覆盖默认值",
			opts:     HevcOptions{ExtraArgs: []string{"-pix_fmt", "yuv420p10le", "-x265-params", "log-level=info"}},
			contains: []string{"-pix_fmt yuv420p10le -x265-params log-level=info -f matroska"},
			absent:   []string{"log-level=error"},
		},
		{
			name:     "非法值回退默认值，不会被当作选项",
			opts:     HevcOptions{VideoCodec: "-bad", Crf: "1;rm", Preset: "-x", AudioCodec: "-y"},
			contains: []string{"-c:v libx265", "-crf 26", "-preset medium", "-c:a copy"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args := BuildHevcFFmpegArgs("/rec/a.flv", "/rec/.hevc_converting_a.mkv", tc.opts, tc.copyVideo)
			joined := " " + strings.Join(args, " ") + " "
			for _, want := range tc.contains {
				require.Contains(t, joined, " "+want+" ", "args=%v", args)
			}
			for _, bad := range tc.absent {
				require.NotContains(t, joined, " "+bad+" ", "args=%v", args)
			}
			// 输出文件固定在最后，输入文件出现在 -i 之后。
			require.Equal(t, "/rec/.hevc_converting_a.mkv", args[len(args)-1])
			require.Contains(t, joined, " -i /rec/a.flv ")
			require.Contains(t, joined, " -map 0:v:0? -map 0:a? ")
		})
	}
}

func TestSplitCommandLine(t *testing.T) {
	cases := []struct {
		in      string
		want    []string
		wantErr bool
	}{
		{in: "", want: nil},
		{in: "  -pix_fmt   yuv420p10le ", want: []string{"-pix_fmt", "yuv420p10le"}},
		{in: "-vf \"scale=1280:-2, format=yuv420p\" -metadata title='a b'", want: []string{"-vf", "scale=1280:-2, format=yuv420p", "-metadata", "title=a b"}},
		{in: "-i C:\\video\\a.mkv", want: []string{"-i", "C:\\video\\a.mkv"}},
		{in: "-metadata title=\\\"x\\\"", want: []string{"-metadata", "title=\"x\""}},
		{in: "-vf \"unterminated", wantErr: true},
		{in: "\"\"", want: []string{""}},
	}
	for _, tc := range cases {
		got, err := SplitCommandLine(tc.in)
		if tc.wantErr {
			require.Error(t, err, tc.in)
			continue
		}
		require.NoError(t, err, tc.in)
		require.Equal(t, tc.want, got, tc.in)
	}
}

func TestNewConvertMkvHevcStage_Options(t *testing.T) {
	st, err := NewConvertMkvHevcStage(pipeline.StageConfig{Name: pipeline.StageNameConvertMkvHevc})
	require.NoError(t, err)
	s := st.(*ConvertMkvHevcStage)
	require.Equal(t, HevcOptions{VideoCodec: "libx265", Crf: "26", Preset: "medium", AudioCodec: "copy"}, s.opts)
	require.False(t, s.deleteSource)
	require.Equal(t, 1, s.maxConcurrent)

	// 任务持久化为 JSON 后数字会变成 float64，需要能正确读取。
	var cfg pipeline.StageConfig
	raw := `{"name":"convert_mkv_hevc","options":{"codec":"hevc_nvenc","crf":"22","preset":"p4","audio_codec":"aac","extra_args":"-vf 'scale=1280:-2'","delete_source":true,"max_concurrent":2}}`
	require.NoError(t, json.Unmarshal([]byte(raw), &cfg))
	st, err = NewConvertMkvHevcStage(cfg)
	require.NoError(t, err)
	s = st.(*ConvertMkvHevcStage)
	require.Equal(t, "hevc_nvenc", s.opts.VideoCodec)
	require.Equal(t, []string{"-vf", "scale=1280:-2"}, s.opts.ExtraArgs)
	require.True(t, s.deleteSource)
	require.Equal(t, 2, s.maxConcurrent)

	_, err = NewConvertMkvHevcStage(pipeline.StageConfig{Options: map[string]any{pipeline.OptionExtraArgs: "\"oops"}})
	require.Error(t, err)
}

func TestSlotLimiter(t *testing.T) {
	l := newSlotLimiter()
	var running, peak atomic.Int32
	done := make(chan struct{})
	for i := 0; i < 6; i++ {
		go func() {
			defer func() { done <- struct{}{} }()
			if err := l.acquire(context.Background(), 2); err != nil {
				t.Error(err)
				return
			}
			n := running.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			running.Add(-1)
			l.release()
		}()
	}
	for i := 0; i < 6; i++ {
		<-done
	}
	require.LessOrEqual(t, int(peak.Load()), 2)

	// 槽位已满时，被取消的等待者应返回错误而不是死等。
	require.NoError(t, l.acquire(context.Background(), 1))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	require.Error(t, l.acquire(ctx, 1))
	l.release()
}

func TestConvertMkvHevcStage_PassthroughInputs(t *testing.T) {
	dir := t.TempDir()
	flv := filepath.Join(dir, "a.flv")
	mp4 := filepath.Join(dir, "a.mp4")
	require.NoError(t, os.WriteFile(flv, []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(mp4, []byte("x"), 0o644))
	input := []pipeline.FileInfo{
		{Path: "cover.jpg", Type: pipeline.FileTypeCover},
		{Path: mp4, Type: pipeline.FileTypeVideo, SourcePath: flv},
		{Path: flv, Type: pipeline.FileTypeVideo},                                            // 被 mp4 取代的中间产物
		{Path: filepath.Join(dir, "old.flv"), Type: pipeline.FileTypeVideo, Deletable: true}, // 已标记删除
		{Path: filepath.Join(dir, "missing.flv"), Type: pipeline.FileTypeVideo},              // 文件不存在
	}
	st, err := NewConvertMkvHevcStage(pipeline.StageConfig{})
	require.NoError(t, err)
	// ffmpeg 不存在：唯一会被尝试转码的链条末端 mp4 转码失败，原文件应原样透传。
	out, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: "/nonexistent/ffmpeg"}, input)
	require.NoError(t, err)
	require.Len(t, out, 4) // missing.flv 被丢弃
	require.Len(t, st.(*ConvertMkvHevcStage).GetCommands(), 1, "只有链条末端的 mp4 会被尝试转码")
	require.Equal(t, mp4, out[1].Path)
	require.False(t, out[1].Deletable)
}

// --- 真实 ffmpeg 集成测试 ---

type hevcTools struct{ ffmpeg, ffprobe string }

func requireHevcTools(t *testing.T) hevcTools {
	t.Helper()
	if testing.Short() {
		t.Skip("短测试模式跳过真实 FFmpeg 检查")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("需要 PATH 中的 ffmpeg")
	}
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("需要 PATH 中的 ffprobe")
	}
	out, _ := exec.Command(ffmpeg, "-hide_banner", "-encoders").CombinedOutput()
	for _, enc := range []string{"libx265", "libx264"} {
		if !strings.Contains(string(out), enc) {
			t.Skipf("需要 ffmpeg 带 %s 编码器", enc)
		}
	}
	return hevcTools{ffmpeg, ffprobe}
}

// makeSample 用 testsrc + sine 生成 1 秒的样本；vcodec 为空时用 libx264。
func (h hevcTools) makeSample(t *testing.T, path, vcodec, format string) {
	t.Helper()
	if vcodec == "" {
		vcodec = "libx264"
	}
	args := []string{"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=320x240:rate=25:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=1",
		"-c:v", vcodec, "-pix_fmt", "yuv420p", "-c:a", "aac", "-shortest"}
	if format != "" {
		args = append(args, "-f", format)
	}
	args = append(args, path)
	out, err := exec.Command(h.ffmpeg, args...).CombinedOutput()
	require.NoError(t, err, string(out))
}

// probe 返回 (容器 format_name, 视频编码, 音频编码)。
func (h hevcTools) probe(t *testing.T, path string) (string, string, string) {
	t.Helper()
	out, err := exec.Command(h.ffprobe, "-v", "error", "-show_entries", "format=format_name:stream=codec_type,codec_name", "-of", "json", path).CombinedOutput()
	require.NoError(t, err, string(out))
	var parsed struct {
		Format struct {
			FormatName string `json:"format_name"`
		} `json:"format"`
		Streams []struct {
			CodecType string `json:"codec_type"`
			CodecName string `json:"codec_name"`
		} `json:"streams"`
	}
	require.NoError(t, json.Unmarshal(out, &parsed))
	var v, a string
	for _, s := range parsed.Streams {
		switch s.CodecType {
		case "video":
			v = s.CodecName
		case "audio":
			a = s.CodecName
		}
	}
	return parsed.Format.FormatName, v, a
}

func testLogger() (*livelogger.LiveLogger, *logrustest.Hook) {
	l, hook := logrustest.NewNullLogger()
	l.SetLevel(logrus.DebugLevel)
	return &livelogger.LiveLogger{Entry: logrus.NewEntry(l)}, hook
}

func TestTranscodeToMkvHevc_E2E(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()

	for _, tc := range []struct{ name, file, format string }{
		{"flv", "live.flv", ""},
		{"ts", "live.ts", ""},
		{"mp4", "live.mp4", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			src := filepath.Join(dir, tc.file)
			h.makeSample(t, src, "", tc.format)
			res, err := TranscodeToMkvHevc(context.Background(), logger, h.ffmpeg, src, HevcOptions{Preset: "ultrafast", Crf: "30"})
			require.NoError(t, err)
			require.Equal(t, filepath.Join(dir, "live.mkv"), res.Output)
			format, v, a := h.probe(t, res.Output)
			require.Contains(t, format, "matroska")
			require.Equal(t, "hevc", v)
			require.Equal(t, "aac", a, "音频默认 copy")
			require.FileExists(t, src, "源文件保持不变")
			// 不留下临时文件
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				require.False(t, strings.HasPrefix(e.Name(), ".hevc_converting_"), e.Name())
			}
			require.NoError(t, os.Remove(res.Output))
		})
	}
}

func TestTranscodeToMkvHevc_MkvSourceNotClobbered(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	src := filepath.Join(dir, "burned.mkv")
	h.makeSample(t, src, "", "matroska")
	before, err := os.ReadFile(src)
	require.NoError(t, err)

	res, err := TranscodeToMkvHevc(context.Background(), logger, h.ffmpeg, src, HevcOptions{Preset: "ultrafast"})
	require.NoError(t, err)
	require.Equal(t, filepath.Join(dir, "burned.hevc.mkv"), res.Output)
	after, err := os.ReadFile(src)
	require.NoError(t, err)
	require.Equal(t, before, after, "源 mkv 不能被覆盖")
	_, v, _ := h.probe(t, res.Output)
	require.Equal(t, "hevc", v)

	// 源已经是 MKV + HEVC：直接跳过，不产生新文件。
	res, err = TranscodeToMkvHevc(context.Background(), logger, h.ffmpeg, filepath.Join(dir, "burned.hevc.mkv"), HevcOptions{})
	require.NoError(t, err)
	require.True(t, res.Skipped)
	require.NoFileExists(t, filepath.Join(dir, "burned.hevc.hevc.mkv"))
}

func TestTranscodeToMkvHevc_HevcSourceIsRemuxed(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	src := filepath.Join(dir, "h265.ts")
	h.makeSample(t, src, "libx265", "mpegts")
	res, err := TranscodeToMkvHevc(context.Background(), logger, h.ffmpeg, src, HevcOptions{})
	require.NoError(t, err)
	require.Contains(t, res.Command, "-c:v copy")
	format, v, _ := h.probe(t, res.Output)
	require.Contains(t, format, "matroska")
	require.Equal(t, "hevc", v)
}

func TestTranscodeToMkvHevc_FailureKeepsSourceAndLogsStderr(t *testing.T) {
	h := requireHevcTools(t)
	logger, hook := testLogger()
	dir := t.TempDir()
	src := filepath.Join(dir, "broken.flv")
	require.NoError(t, os.WriteFile(src, []byte("this is not a video"), 0o644))

	_, err := TranscodeToMkvHevc(context.Background(), logger, h.ffmpeg, src, HevcOptions{})
	require.Error(t, err)
	require.FileExists(t, src)
	require.NoFileExists(t, filepath.Join(dir, "broken.mkv"))
	entries, _ := os.ReadDir(dir)
	require.Len(t, entries, 1, "失败后不应留下临时文件")

	var logged bool
	for _, e := range hook.AllEntries() {
		if e.Level == logrus.ErrorLevel && strings.Contains(e.Message, "ffmpeg stderr") {
			logged = true
		}
	}
	require.True(t, logged, "应通过项目 logger 记录 ffmpeg stderr 尾部")
}

func TestConvertMkvHevcStage_E2E_MultiSegmentAndDeleteSource(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	seg1 := filepath.Join(dir, "room_001.flv")
	seg2 := filepath.Join(dir, "room_002.flv")
	bad := filepath.Join(dir, "room_003.flv")
	h.makeSample(t, seg1, "", "")
	h.makeSample(t, seg2, "", "")
	require.NoError(t, os.WriteFile(bad, []byte("garbage"), 0o644))

	st, err := NewConvertMkvHevcStage(pipeline.StageConfig{Options: map[string]any{
		pipeline.OptionPreset: "ultrafast", pipeline.OptionCrf: "30", pipeline.OptionDeleteSource: true,
	}})
	require.NoError(t, err)
	input := []pipeline.FileInfo{
		pipeline.NewVideoFileInfo(seg1), pipeline.NewVideoFileInfo(seg2), pipeline.NewVideoFileInfo(bad),
	}
	out, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger}, input)
	require.NoError(t, err)

	byPath := map[string]pipeline.FileInfo{}
	for _, f := range out {
		byPath[f.Path] = f
	}
	for _, seg := range []string{"room_001", "room_002"} {
		mkv := byPath[filepath.Join(dir, seg+".mkv")]
		require.Equal(t, filepath.Join(dir, seg+".flv"), mkv.SourcePath)
		require.False(t, mkv.Deletable)
		require.True(t, byPath[filepath.Join(dir, seg+".flv")].Deletable, "转码成功且 delete_source 时标记原文件待删除")
		format, v, _ := h.probe(t, mkv.Path)
		require.Contains(t, format, "matroska")
		require.Equal(t, "hevc", v)
	}
	// 失败的分段：原文件保留、不标记删除、没有 mkv。
	require.False(t, byPath[bad].Deletable)
	require.NoFileExists(t, filepath.Join(dir, "room_003.mkv"))
	require.Contains(t, st.(*ConvertMkvHevcStage).GetLogs(), "保留原文件")
}

func TestTranscodeToMkvHevcTo_OutputDir(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	root := t.TempDir()
	outPut := filepath.Join(root, "Videos")
	srcDir := filepath.Join(outPut, "bilibili", "主播A")
	require.NoError(t, os.MkdirAll(srcDir, 0o755))
	opts := HevcOptions{Preset: "ultrafast", Crf: "30"}

	// 相对目录：<源文件目录>/hevc/，目录自动创建
	src := filepath.Join(srcDir, "live.flv")
	h.makeSample(t, src, "", "")
	res, err := TranscodeToMkvHevcTo(context.Background(), logger, h.ffmpeg, src, opts, "hevc", outPut)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(srcDir, "hevc", "live.mkv"), res.Output)
	require.FileExists(t, res.Output)
	format, v, _ := h.probe(t, res.Output)
	require.Contains(t, format, "matroska")
	require.Equal(t, "hevc", v)
	require.FileExists(t, src)

	// 同一目标再次转码：live.mkv 已存在，改用 live.hevc.mkv，不覆盖
	before, err := os.ReadFile(res.Output)
	require.NoError(t, err)
	res2, err := TranscodeToMkvHevcTo(context.Background(), logger, h.ffmpeg, src, opts, "hevc", outPut)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(srcDir, "hevc", "live.hevc.mkv"), res2.Output)
	after, err := os.ReadFile(res.Output)
	require.NoError(t, err)
	require.Equal(t, before, after, "已有的 live.mkv 不应被覆盖")

	// 绝对目录：保留相对 out_put_path 的子目录结构
	absOut := filepath.Join(root, "hevc-out")
	res3, err := TranscodeToMkvHevcTo(context.Background(), logger, h.ffmpeg, src, opts, absOut, outPut)
	require.NoError(t, err)
	require.Equal(t, filepath.Join(absOut, "bilibili", "主播A", "live.mkv"), res3.Output)
	require.FileExists(t, res3.Output)

	// 不留下临时文件
	for _, d := range []string{filepath.Join(srcDir, "hevc"), filepath.Join(absOut, "bilibili", "主播A")} {
		entries, _ := os.ReadDir(d)
		for _, e := range entries {
			require.False(t, strings.HasPrefix(e.Name(), ".hevc_converting_"), e.Name())
		}
	}
}

func TestNewConvertMkvHevcStage_OutputDirOption(t *testing.T) {
	st, err := NewConvertMkvHevcStage(pipeline.StageConfig{Options: map[string]any{pipeline.OptionOutputDir: " hevc "}})
	require.NoError(t, err)
	require.Equal(t, "hevc", st.(*ConvertMkvHevcStage).outputDir)
}
