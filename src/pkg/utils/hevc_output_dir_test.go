package utils

import (
	"os"
	"path/filepath"
	"testing"
)

func TestHevcMkvOutputDir(t *testing.T) {
	root := t.TempDir()
	outPut := filepath.Join(root, "Videos")
	tests := []struct {
		name      string
		source    string
		outputDir string
		outPut    string
		want      string
	}{
		{"空：与源文件同目录", filepath.Join(outPut, "主播A", "a.flv"), "", outPut, filepath.Join(outPut, "主播A")},
		{"空白：与源文件同目录", filepath.Join(outPut, "主播A", "a.flv"), "   ", outPut, filepath.Join(outPut, "主播A")},
		{"相对路径：源文件目录下的子目录", filepath.Join(outPut, "主播A", "a.flv"), "hevc", outPut, filepath.Join(outPut, "主播A", "hevc")},
		{"相对多级路径", filepath.Join(outPut, "主播A", "a.flv"), "x/hevc", outPut, filepath.Join(outPut, "主播A", "x", "hevc")},
		{"绝对路径：保留相对 out_put_path 的子目录", filepath.Join(outPut, "bilibili", "主播A", "a.flv"), "/hevc", outPut, filepath.Join("/hevc", "bilibili", "主播A")},
		{"绝对路径：源文件直接在 out_put_path 下", filepath.Join(outPut, "a.flv"), "/hevc", outPut, "/hevc"},
		{"绝对路径带结尾斜杠", filepath.Join(outPut, "主播A", "a.flv"), "/hevc/", outPut, filepath.Join("/hevc", "主播A")},
		{"绝对路径：源文件不在 out_put_path 下", filepath.Join(root, "elsewhere", "a.flv"), "/hevc", outPut, "/hevc"},
		{"绝对路径：源文件在 out_put_path 的同名前缀兄弟目录", filepath.Join(root, "Videos2", "a.flv"), "/hevc", outPut, "/hevc"},
		{"绝对路径：out_put_path 为空", filepath.Join(outPut, "主播A", "a.flv"), "/hevc", "", "/hevc"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := HevcMkvOutputDir(tt.source, tt.outputDir, tt.outPut); got != tt.want {
				t.Errorf("HevcMkvOutputDir(%q, %q, %q) = %q, want %q", tt.source, tt.outputDir, tt.outPut, got, tt.want)
			}
		})
	}
}

func TestHevcMkvOutputPath(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "live.flv")
	if err := os.WriteFile(src, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	// 目标不存在：沿用原命名规则
	if got, want := HevcMkvOutputPath(src, "", ""), filepath.Join(dir, "live.mkv"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// 相对目录
	if got, want := HevcMkvOutputPath(src, "hevc", ""), filepath.Join(dir, "hevc", "live.mkv"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// 目标已存在：改用 .hevc.mkv
	if err := os.WriteFile(filepath.Join(dir, "live.mkv"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := HevcMkvOutputPath(src, "", ""), filepath.Join(dir, "live.hevc.mkv"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// 源文件本身是 .mkv：输出 .hevc.mkv，且不会因为目标等于源文件而改变
	mkvSrc := filepath.Join(dir, "burned.mkv")
	if err := os.WriteFile(mkvSrc, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, want := HevcMkvOutputPath(mkvSrc, "", ""), filepath.Join(dir, "burned.hevc.mkv"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	// 临时文件位于输出目录
	if got, want := HevcMkvTempPath(HevcMkvOutputPath(src, "hevc", "")), filepath.Join(dir, "hevc", ".hevc_converting_live.mkv"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
