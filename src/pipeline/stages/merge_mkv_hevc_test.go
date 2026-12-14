package stages

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bililive-go/bililive-go/src/pipeline"
	"github.com/stretchr/testify/require"
)

func (h hevcTools) makeSegment(t *testing.T, path, size string, freq int) {
	t.Helper()
	args := []string{"-hide_banner", "-loglevel", "error", "-y",
		"-f", "lavfi", "-i", "testsrc=size=" + size + ":rate=25:duration=1",
		"-f", "lavfi", "-i", "sine=frequency=" + strconv.Itoa(freq) + ":duration=1",
		"-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac", "-ar", "44100", "-ac", "2", "-shortest", path}
	out, err := exec.Command(h.ffmpeg, args...).CombinedOutput()
	require.NoError(t, err, string(out))
}

func (h hevcTools) duration(t *testing.T, path string) float64 {
	t.Helper()
	out, err := exec.Command(h.ffprobe, "-v", "error", "-show_entries", "format=duration", "-of", "default=nw=1:nk=1", path).CombinedOutput()
	require.NoError(t, err, string(out))
	d, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
	require.NoError(t, err, string(out))
	return d
}

func TestParseMediaInfo(t *testing.T) {
	out := "Input #0, flv, from 'a.flv':\n  Duration: 00:01:02.50, start: 0.000000, bitrate: 500 kb/s\n" +
		"  Stream #0:0: Video: h264 (High), yuv420p(progressive), 1920x1080 [SAR 1:1 DAR 16:9], 30 fps\n" +
		"  Stream #0:1: Audio: aac (LC), 48000 Hz, stereo, fltp, 128 kb/s\n"
	info := parseMediaInfo(out)
	require.Equal(t, "h264", info.VideoCodec)
	require.Equal(t, 1920, info.Width)
	require.Equal(t, 1080, info.Height)
	require.Equal(t, "aac", info.AudioCodec)
	require.Equal(t, "48000", info.SampleRate)
	require.Equal(t, "stereo", info.Channels)
	require.InDelta(t, 62.5, info.Duration, 0.001)

	require.Equal(t, "'/a/it'\\''s.flv'", concatQuote("/a/it's.flv"))
}

func TestCheckConcatCompatible(t *testing.T) {
	base := mediaInfo{VideoCodec: "h264", Width: 1280, Height: 720, AudioCodec: "aac", SampleRate: "44100", Channels: "stereo"}
	other := base
	require.NoError(t, checkConcatCompatible([]string{"a", "b"}, []mediaInfo{base, other}))
	other.Width = 1920
	require.ErrorIs(t, checkConcatCompatible([]string{"a", "b"}, []mediaInfo{base, other}), ErrMergeIncompatible)
	other = base
	other.VideoCodec = "hevc"
	require.ErrorIs(t, checkConcatCompatible([]string{"a", "b"}, []mediaInfo{base, other}), ErrMergeIncompatible)
	other = base
	other.SampleRate = "48000"
	require.ErrorIs(t, checkConcatCompatible([]string{"a", "b"}, []mediaInfo{base, other}), ErrMergeIncompatible)
}

func TestMergeToMkvHevc_E2E(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	for _, ext := range []string{"flv", "mp4"} {
		t.Run(ext, func(t *testing.T) {
			dir := t.TempDir()
			var srcs []string
			for i, name := range []string{"seg's 1", "seg 2", "seg 3"} {
				p := filepath.Join(dir, name+"."+ext)
				h.makeSegment(t, p, "320x240", 440+i*100)
				srcs = append(srcs, p)
			}
			res, err := MergeToMkvHevc(context.Background(), logger, h.ffmpeg, srcs, HevcOptions{Preset: "ultrafast", Crf: "30"}, "hevc", "")
			require.NoError(t, err)
			require.Equal(t, filepath.Join(dir, "hevc", "seg's 1.mkv"), res.Output)
			format, v, a := h.probe(t, res.Output)
			require.Contains(t, format, "matroska")
			require.Equal(t, "hevc", v)
			require.Equal(t, "aac", a)
			require.InDelta(t, 3.0, h.duration(t, res.Output), 0.35)
			for _, s := range srcs {
				require.FileExists(t, s)
			}
			left, _ := filepath.Glob(filepath.Join(dir, "hevc", HevcConcatListPrefix+"*"))
			require.Empty(t, left, "concat 列表文件应被清理")
		})
	}
}

func TestMergeToMkvHevc_ResolutionMismatch(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	a := filepath.Join(dir, "a.flv")
	b := filepath.Join(dir, "b.flv")
	h.makeSegment(t, a, "320x240", 440)
	h.makeSegment(t, b, "640x360", 440)
	_, err := MergeToMkvHevc(context.Background(), logger, h.ffmpeg, []string{a, b}, HevcOptions{Preset: "ultrafast"}, "", "")
	require.ErrorIs(t, err, ErrMergeIncompatible)
	require.NoFileExists(t, filepath.Join(dir, "a.mkv"))
}

func newMergeStage(t *testing.T, deleteSource bool) *ConvertMkvHevcStage {
	t.Helper()
	st, err := NewMergeMkvHevcStage(pipeline.StageConfig{Name: pipeline.StageNameMergeMkvHevc, Options: map[string]any{
		pipeline.OptionPreset: "ultrafast", pipeline.OptionCrf: "30", pipeline.OptionDeleteSource: deleteSource,
	}})
	require.NoError(t, err)
	require.Equal(t, pipeline.StageNameMergeMkvHevc, st.Name())
	return st.(*ConvertMkvHevcStage)
}

func TestMergeMkvHevcStage_E2E_DeleteSource(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	var input []pipeline.FileInfo
	for _, n := range []string{"p1", "p2", "p3"} {
		p := filepath.Join(dir, n+".flv")
		h.makeSegment(t, p, "320x240", 440)
		input = append(input, pipeline.NewVideoFileInfo(p))
	}
	st := newMergeStage(t, true)
	out, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger}, input)
	require.NoError(t, err, st.GetLogs())
	require.Len(t, out, 4)
	require.Equal(t, filepath.Join(dir, "p1.mkv"), out[0].Path)
	require.False(t, out[0].Deletable)
	for _, f := range out[1:] {
		require.True(t, f.Deletable, f.Path)
	}
	require.InDelta(t, 3.0, h.duration(t, out[0].Path), 0.35)
	require.Len(t, st.GetCommands(), 1)
	require.Contains(t, st.GetLogs(), "合并转码完成: 3 个分段")
}

func TestMergeMkvHevcStage_E2E_FallbackToEach(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	a := filepath.Join(dir, "a.flv")
	b := filepath.Join(dir, "b.flv")
	h.makeSegment(t, a, "320x240", 440)
	h.makeSegment(t, b, "640x360", 440)
	st := newMergeStage(t, true)
	out, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger},
		[]pipeline.FileInfo{pipeline.NewVideoFileInfo(a), pipeline.NewVideoFileInfo(b)})
	require.NoError(t, err, st.GetLogs())
	require.Contains(t, st.GetLogs(), "改为逐个转码")
	require.FileExists(t, filepath.Join(dir, "a.mkv"))
	require.FileExists(t, filepath.Join(dir, "b.mkv"))
	var mkvs int
	for _, f := range out {
		if strings.HasSuffix(f.Path, ".mkv") {
			mkvs++
		}
	}
	require.Equal(t, 2, mkvs)
	require.FileExists(t, a)
	require.FileExists(t, b)
}

func TestMergeMkvHevcStage_SingleSegmentConvertsNormally(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()
	dir := t.TempDir()
	a := filepath.Join(dir, "only.flv")
	h.makeSegment(t, a, "320x240", 440)
	st := newMergeStage(t, false)
	_, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger}, []pipeline.FileInfo{pipeline.NewVideoFileInfo(a)})
	require.NoError(t, err, st.GetLogs())
	require.FileExists(t, filepath.Join(dir, "only.mkv"))
	require.FileExists(t, a)
}

type fakeCollector struct {
	reqs []pipeline.SegmentMergeRequest
}

func (f *fakeCollector) AddSegments(r pipeline.SegmentMergeRequest) error {
	f.reqs = append(f.reqs, r)
	return nil
}

func TestHevcMergeCollectStage(t *testing.T) {
	dir := t.TempDir()
	flv := filepath.Join(dir, "x.flv")
	mp4 := filepath.Join(dir, "x.mp4")
	require.NoError(t, os.WriteFile(flv, []byte("a"), 0o644))
	require.NoError(t, os.WriteFile(mp4, []byte("b"), 0o644))
	mp4Info := pipeline.NewVideoFileInfo(mp4)
	mp4Info.SourcePath = flv
	mp4Info.Metadata = map[string]any{"uploaded": true, "k": "v"}

	cfg := pipeline.StageConfig{Name: pipeline.StageNameHevcMergeCollect, Options: map[string]any{
		pipeline.OptionCrf:        "28",
		pipeline.OptionMergeGap:   "15m0s",
		pipeline.OptionTailStages: []any{map[string]any{"name": pipeline.StageNameExtractCover}},
	}}
	st, err := NewHevcMergeCollectStage(cfg)
	require.NoError(t, err)
	require.Equal(t, pipeline.StageNameHevcMergeCollect, st.Name())

	_, err = st.Execute(&pipeline.PipelineContext{Ctx: context.Background()}, []pipeline.FileInfo{pipeline.NewVideoFileInfo(flv), mp4Info})
	require.Error(t, err, "没有合并器时应报错而不是丢弃分段")

	col := &fakeCollector{}
	when := time.Date(2026, 12, 15, 1, 2, 3, 0, time.UTC)
	ctx := &pipeline.PipelineContext{Ctx: context.Background(), SegmentCollector: col, RecordInfo: pipeline.RecordInfo{LiveID: "room", StartTime: when}}
	out, err := st.Execute(ctx, []pipeline.FileInfo{pipeline.NewVideoFileInfo(flv), mp4Info})
	require.NoError(t, err)
	require.Len(t, out, 2)
	require.Len(t, col.reqs, 1)
	req := col.reqs[0]
	require.Equal(t, 15*time.Minute, req.Gap)
	require.True(t, req.RecordedAt.Equal(when))
	require.Len(t, req.Files, 1, "只登记链条末端的 mp4")
	require.Equal(t, mp4, req.Files[0].Path)
	require.Equal(t, true, req.Files[0].Metadata["uploaded"], "登记记录保留 uploaded 标记，由合并任务处理")
	require.Equal(t, "28", req.MergeOptions[pipeline.OptionCrf])
	require.NotContains(t, req.MergeOptions, pipeline.OptionTailStages)
	require.NotContains(t, req.MergeOptions, pipeline.OptionMergeGap)
	require.Len(t, req.TailStages, 1)
	require.Equal(t, pipeline.StageNameExtractCover, req.TailStages[0].Name)
	for _, f := range out {
		if f.Path == mp4 {
			require.NotContains(t, f.Metadata, "uploaded", "分段任务结束时不能删除待合并文件")
			require.Equal(t, "v", f.Metadata["k"])
		}
	}
	require.Equal(t, true, mp4Info.Metadata["uploaded"], "不能修改调用方的 map")
}
