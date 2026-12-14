package stages

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/bililive-go/bililive-go/src/pipeline"
)

// HevcMergeCollectStage 在开启“合并同场分段”时代替 convert_mkv_hevc：
// 不立即转码，而是把本分段经过前置阶段（FLV 修复、转 MP4、烧录字幕）后的最终视频文件
// 登记到所属直播间的待合并组，由 SegmentMerger 在合并间隔到期后统一入队 merge_mkv_hevc 任务。
// 本阶段是分段任务的最后一个阶段；原本在转码之后的阶段（封面、上传、自定义命令）由合并任务执行。
type HevcMergeCollectStage struct {
	mergeOptions map[string]any
	tailStages   []pipeline.StageConfig
	gap          time.Duration
	logs         string
}

// NewHevcMergeCollectStage 创建分段收集阶段。
func NewHevcMergeCollectStage(config pipeline.StageConfig) (pipeline.Stage, error) {
	// 提前校验转码参数，避免分段登记后合并任务才发现参数无效。
	if _, err := SplitCommandLine(config.GetStringOption(pipeline.OptionExtraArgs, "")); err != nil {
		return nil, fmt.Errorf("invalid extra_args: %w", err)
	}
	tail, err := pipeline.DecodeStageConfigs(config.Options[pipeline.OptionTailStages])
	if err != nil {
		return nil, err
	}
	options := make(map[string]any, len(config.Options))
	for k, v := range config.Options {
		if k == pipeline.OptionTailStages || k == pipeline.OptionMergeGap {
			continue
		}
		options[k] = v
	}
	return &HevcMergeCollectStage{
		mergeOptions: options,
		tailStages:   tail,
		gap:          pipeline.ParseMergeGap(config.GetStringOption(pipeline.OptionMergeGap, "")),
	}, nil
}

func (s *HevcMergeCollectStage) Name() string          { return pipeline.StageNameHevcMergeCollect }
func (s *HevcMergeCollectStage) GetCommands() []string { return nil }
func (s *HevcMergeCollectStage) GetLogs() string       { return s.logs }

// Execute 登记最终视频文件并原样传出所有文件。
// 登记的文件在本任务结束时不会被删除：传出的副本去掉了 uploaded 标记（立即上传 + 上传后删除时），
// 原标记保留在登记记录中，由合并任务结束时按原规则删除。
func (s *HevcMergeCollectStage) Execute(ctx *pipeline.PipelineContext, input []pipeline.FileInfo) ([]pipeline.FileInfo, error) {
	candidates := hevcCandidates(input)
	if len(candidates) == 0 {
		s.logs = "没有需要合并的视频文件"
		return input, nil
	}
	if ctx.SegmentCollector == nil {
		s.logs = "分段合并器不可用"
		return nil, fmt.Errorf("segment merger is not available")
	}
	isCandidate := make(map[string]bool, len(candidates))
	for _, f := range candidates {
		isCandidate[f.Path] = true
	}
	output := make([]pipeline.FileInfo, 0, len(input))
	for _, f := range input {
		if isCandidate[f.Path] && f.Metadata != nil {
			if _, ok := f.Metadata["uploaded"]; ok {
				meta := make(map[string]any, len(f.Metadata))
				for k, v := range f.Metadata {
					if k != "uploaded" {
						meta[k] = v
					}
				}
				f.Metadata = meta
			}
		}
		output = append(output, f)
	}

	err := ctx.SegmentCollector.AddSegments(pipeline.SegmentMergeRequest{
		RecordInfo:   ctx.RecordInfo,
		Files:        candidates,
		RecordedAt:   ctx.RecordInfo.StartTime,
		MergeOptions: s.mergeOptions,
		TailStages:   s.tailStages,
		Gap:          s.gap,
	})
	if err != nil {
		s.logs = "登记待合并分段失败: " + err.Error()
		return nil, err
	}
	names := make([]string, len(candidates))
	for i, f := range candidates {
		names[i] = filepath.Base(f.Path)
	}
	s.logs = fmt.Sprintf("已登记待合并分段（合并间隔 %s）: %s\n", s.gap, strings.Join(names, ", "))
	return output, nil
}
