package stages

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/bililive-go/bililive-go/src/pipeline"
	"github.com/stretchr/testify/require"
)

func TestFormatByteSize(t *testing.T) {
	require.Equal(t, "0 B", FormatByteSize(0))
	require.Equal(t, "512 B", FormatByteSize(512))
	require.Equal(t, "1.00 KB", FormatByteSize(1024))
	require.Equal(t, "812.4 MB", FormatByteSize(int64(math.Round(812.4*1024*1024))))
	require.Equal(t, "2.31 GB", FormatByteSize(int64(math.Round(2.31*1024*1024*1024))))
}

func TestFormatSizeComparison(t *testing.T) {
	src := int64(2.31 * 1000 * 1000 * 1000)
	out := int64(812.4 * 1000 * 1000)
	require.Equal(t, "体积对比: 原文件 2.15 GB -> 输出 774.8 MB，节省 1.39 GB (64.8%)，压缩比 0.35", FormatSizeComparison(src, out))

	bigger := FormatSizeComparison(1000, 1200)
	require.Equal(t, "体积对比: 原文件 1000 B -> 输出 1.17 KB，增大 200 B (20.0%)，压缩比 1.20", bigger)

	require.Equal(t, "体积对比: 原文件 1000 B -> 输出 1000 B，体积不变，压缩比 1.00", FormatSizeComparison(1000, 1000))
	require.Equal(t, "体积对比: 原文件 0 B -> 输出 10 B", FormatSizeComparison(0, 10))
}

func TestHevcStage_SizeComparison_E2E(t *testing.T) {
	h := requireHevcTools(t)
	logger, _ := testLogger()

	t.Run("single", func(t *testing.T) {
		dir := t.TempDir()
		src := filepath.Join(dir, "a.flv")
		h.makeSample(t, src, "", "")
		st, err := NewConvertMkvHevcStage(pipeline.StageConfig{Options: map[string]any{pipeline.OptionPreset: "ultrafast", pipeline.OptionDeleteSource: true}})
		require.NoError(t, err)
		_, err = st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger}, []pipeline.FileInfo{pipeline.NewVideoFileInfo(src)})
		require.NoError(t, err)
		s, o, ok := st.(*ConvertMkvHevcStage).GetSizeComparison()
		require.True(t, ok)
		srcInfo, _ := os.Stat(src)
		outInfo, err := os.Stat(filepath.Join(dir, "a.mkv"))
		require.NoError(t, err)
		require.Equal(t, srcInfo.Size(), s)
		require.Equal(t, outInfo.Size(), o)
		require.Contains(t, st.(*ConvertMkvHevcStage).GetLogs(), "a.flv: 体积对比: 原文件 ")
	})

	t.Run("merge", func(t *testing.T) {
		dir := t.TempDir()
		var input []pipeline.FileInfo
		var total int64
		for _, n := range []string{"m1", "m2"} {
			p := filepath.Join(dir, n+".flv")
			h.makeSegment(t, p, "320x240", 440)
			info, _ := os.Stat(p)
			total += info.Size()
			input = append(input, pipeline.NewVideoFileInfo(p))
		}
		st := newMergeStage(t, true)
		_, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger}, input)
		require.NoError(t, err)
		s, o, ok := st.GetSizeComparison()
		require.True(t, ok)
		require.Equal(t, total, s)
		outInfo, err := os.Stat(filepath.Join(dir, "m1.mkv"))
		require.NoError(t, err)
		require.Equal(t, outInfo.Size(), o)
		require.Contains(t, st.GetLogs(), "合并 2 个分段: 体积对比")
	})

	t.Run("fallback", func(t *testing.T) {
		dir := t.TempDir()
		a := filepath.Join(dir, "a.flv")
		b := filepath.Join(dir, "b.flv")
		h.makeSegment(t, a, "320x240", 440)
		h.makeSegment(t, b, "640x360", 440)
		st := newMergeStage(t, false)
		_, err := st.Execute(&pipeline.PipelineContext{Ctx: context.Background(), FFmpegPath: h.ffmpeg, Logger: logger},
			[]pipeline.FileInfo{pipeline.NewVideoFileInfo(a), pipeline.NewVideoFileInfo(b)})
		require.NoError(t, err)
		_, _, ok := st.GetSizeComparison()
		require.True(t, ok)
		require.Contains(t, st.GetLogs(), "合计 体积对比")
	})
}
