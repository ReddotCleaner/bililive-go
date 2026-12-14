package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/bililive-go/bililive-go/src/pkg/metadata"
	"github.com/bililive-go/bililive-go/src/types"
	"github.com/sirupsen/logrus"
)

// DefaultMergeGap 是同场分段合并的默认间隔。
const DefaultMergeGap = 10 * time.Minute

// mergeGroupNamespace 是待合并分段组在元数据库中的命名空间（键为直播间 LiveID）。
const mergeGroupNamespace = "hevc_merge_groups"

// MergeTickInterval 是检查待合并分段组是否到期的周期。
var MergeTickInterval = 30 * time.Second

// ParseMergeGap 解析合并间隔（如 "10m"、"90s"）；空值、非法值或非正数返回 DefaultMergeGap。
func ParseMergeGap(s string) time.Duration {
	d, err := time.ParseDuration(strings.TrimSpace(s))
	if err != nil || d <= 0 {
		return DefaultMergeGap
	}
	return d
}

// SegmentCollector 由 hevc_merge_collect 阶段调用，把一个分段处理完前置阶段后的视频文件登记到所属直播间的待合并组。
type SegmentCollector interface {
	AddSegments(req SegmentMergeRequest) error
}

// SegmentMergeRequest 是一次分段登记请求。
type SegmentMergeRequest struct {
	RecordInfo   RecordInfo     // 该分段的录制信息（LiveID 决定分组）
	Files        []FileInfo     // 该分段经过前置阶段后的最终视频文件
	RecordedAt   time.Time      // 该分段录制结束（入队）时间，用于按时间排序
	MergeOptions map[string]any // merge_mkv_hevc 阶段的选项（编码参数、输出目录、删除源文件等）
	TailStages   []StageConfig  // 合并之后还要执行的阶段（封面、上传、自定义命令等）
	Gap          time.Duration  // 合并间隔
}

type mergeSegment struct {
	File       FileInfo  `json:"file"`
	RecordedAt time.Time `json:"recorded_at"`
}

// mergeGroup 是某个直播间尚未合并的一组分段。
type mergeGroup struct {
	LiveID       string         `json:"live_id"`
	RecordInfo   RecordInfo     `json:"record_info"`
	Segments     []mergeSegment `json:"segments"`
	LastActivity time.Time      `json:"last_activity"`
	GapNs        int64          `json:"gap_ns"`
	MergeOptions map[string]any `json:"merge_options,omitempty"`
	TailStages   []StageConfig  `json:"tail_stages,omitempty"`
}

func (g *mergeGroup) gap() time.Duration {
	if g.GapNs <= 0 {
		return DefaultMergeGap
	}
	return time.Duration(g.GapNs)
}

func (g *mergeGroup) has(path string) bool {
	for _, s := range g.Segments {
		if s.File.Path == path {
			return true
		}
	}
	return false
}

// mergeGroupPersister 持久化待合并分段组，保证重启后不会丢失。
type mergeGroupPersister interface {
	Save(g *mergeGroup) error
	Delete(liveID string) error
	LoadAll() ([]*mergeGroup, error)
}

// metadataMergePersister 把分段组以 JSON 存到全局元数据库；元数据库未初始化时退化为仅内存。
type metadataMergePersister struct{}

func (metadataMergePersister) Save(g *mergeGroup) error {
	store := metadata.GetStore()
	if store == nil {
		return nil
	}
	data, err := json.Marshal(g)
	if err != nil {
		return err
	}
	return store.Set(context.Background(), mergeGroupNamespace, g.LiveID, string(data))
}

func (metadataMergePersister) Delete(liveID string) error {
	store := metadata.GetStore()
	if store == nil {
		return nil
	}
	return store.Delete(context.Background(), mergeGroupNamespace, liveID)
}

func (metadataMergePersister) LoadAll() ([]*mergeGroup, error) {
	store := metadata.GetStore()
	if store == nil {
		return nil, nil
	}
	all, err := store.GetAll(context.Background(), mergeGroupNamespace)
	if err != nil {
		return nil, err
	}
	var groups []*mergeGroup
	for key, value := range all {
		var g mergeGroup
		if err := json.Unmarshal([]byte(value), &g); err != nil {
			logrus.WithError(err).Warnf("hevc merge: 解析持久化分段组失败，跳过 %s", key)
			continue
		}
		if g.LiveID == "" {
			g.LiveID = key
		}
		groups = append(groups, &g)
	}
	return groups, nil
}

// SegmentMerger 按直播间收集分段，在最后一个分段结束后等待合并间隔，
// 期间若该直播间没有新的录制活动，就把整组分段作为一个 merge_mkv_hevc 任务入队。
type SegmentMerger struct {
	mu        sync.Mutex
	groups    map[string]*mergeGroup
	persister mergeGroupPersister
	now       func() time.Time

	// roomBusy 判断直播间是否仍有录制活动：正在录制，或仍有尚未走到收集阶段的分段任务。
	roomBusy func(liveID types.LiveID) bool
	// enqueue 把合并任务加入管道队列（持久化到任务库）。
	enqueue func(task *PipelineTask) error
}

func newSegmentMerger(persister mergeGroupPersister, now func() time.Time, roomBusy func(types.LiveID) bool, enqueue func(*PipelineTask) error) *SegmentMerger {
	if now == nil {
		now = time.Now
	}
	if roomBusy == nil {
		roomBusy = func(types.LiveID) bool { return false }
	}
	return &SegmentMerger{
		groups:    make(map[string]*mergeGroup),
		persister: persister,
		now:       now,
		roomBusy:  roomBusy,
		enqueue:   enqueue,
	}
}

// AddSegments 把分段文件加入所属直播间的待合并组（按路径去重，可重复调用）。
func (s *SegmentMerger) AddSegments(req SegmentMergeRequest) error {
	if len(req.Files) == 0 {
		return nil
	}
	key := string(req.RecordInfo.LiveID)
	now := s.now()
	recordedAt := req.RecordedAt
	if recordedAt.IsZero() {
		recordedAt = now
	}
	gap := req.Gap
	if gap <= 0 {
		gap = DefaultMergeGap
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.groups[key]
	if g == nil {
		g = &mergeGroup{LiveID: key, RecordInfo: req.RecordInfo}
		s.groups[key] = g
	}
	for _, f := range req.Files {
		if !g.has(f.Path) {
			g.Segments = append(g.Segments, mergeSegment{File: f, RecordedAt: recordedAt})
		}
	}
	if now.After(g.LastActivity) {
		g.LastActivity = now
	}
	g.GapNs = int64(gap)
	g.MergeOptions = req.MergeOptions
	g.TailStages = req.TailStages
	if err := s.persist(g); err != nil {
		logrus.WithError(err).Warnf("hevc merge: 持久化分段组失败（%s）", key)
	}
	logrus.Infof("hevc merge: 直播间 %s 待合并分段 %d 个，合并间隔 %s", key, len(g.Segments), gap)
	return nil
}

func (s *SegmentMerger) persist(g *mergeGroup) error {
	if s.persister == nil {
		return nil
	}
	return s.persister.Save(g)
}

// load 从持久化存储恢复待合并分段组。
func (s *SegmentMerger) load() {
	if s.persister == nil {
		return
	}
	groups, err := s.persister.LoadAll()
	if err != nil {
		logrus.WithError(err).Warn("hevc merge: 加载持久化分段组失败")
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, g := range groups {
		if len(g.Segments) == 0 {
			continue
		}
		s.groups[g.LiveID] = g
	}
	if len(groups) > 0 {
		logrus.Infof("hevc merge: 恢复 %d 个待合并分段组", len(groups))
	}
}

// Tick 检查所有分段组：仍有录制活动的刷新活动时间，静默超过合并间隔的入队合并任务。
func (s *SegmentMerger) Tick() { s.process(false) }

// processStartup 启动时调用：已经过期的分段组直接处理（不再等待录制活动），未过期的继续等待。
func (s *SegmentMerger) processStartup() { s.process(true) }

func (s *SegmentMerger) process(startup bool) {
	s.mu.Lock()
	keys := make([]string, 0, len(s.groups))
	for k := range s.groups {
		keys = append(keys, k)
	}
	s.mu.Unlock()
	sort.Strings(keys)

	for _, key := range keys {
		busy := false
		if !startup {
			busy = s.roomBusy(types.LiveID(key))
		}
		now := s.now()

		s.mu.Lock()
		g := s.groups[key]
		if g == nil {
			s.mu.Unlock()
			continue
		}
		if busy {
			g.LastActivity = now
			if err := s.persist(g); err != nil {
				logrus.WithError(err).Warnf("hevc merge: 持久化分段组失败（%s）", key)
			}
			s.mu.Unlock()
			continue
		}
		if now.Sub(g.LastActivity) < g.gap() {
			s.mu.Unlock()
			continue
		}
		task := buildMergeTask(g)
		if s.enqueue == nil {
			s.mu.Unlock()
			continue
		}
		if err := s.enqueue(task); err != nil {
			// 入队失败：保留分段组，下次 Tick 重试。
			logrus.WithError(err).Errorf("hevc merge: 直播间 %s 合并任务入队失败，稍后重试", key)
			s.mu.Unlock()
			continue
		}
		delete(s.groups, key)
		if s.persister != nil {
			if err := s.persister.Delete(key); err != nil {
				logrus.WithError(err).Warnf("hevc merge: 删除持久化分段组失败（%s）", key)
			}
		}
		s.mu.Unlock()
		logrus.Infof("hevc merge: 直播间 %s 的 %d 个分段已入队合并任务", key, len(task.InitialFiles))
	}
}

// pendingSegments 返回某直播间当前待合并的文件路径（测试/诊断用）。
func (s *SegmentMerger) pendingSegments(liveID string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	g := s.groups[liveID]
	if g == nil {
		return nil
	}
	paths := make([]string, len(g.Segments))
	for i, seg := range g.Segments {
		paths[i] = seg.File.Path
	}
	return paths
}

// buildMergeTask 按录制时间排序分段并构造合并任务：merge_mkv_hevc + 合并后续阶段。
func buildMergeTask(g *mergeGroup) *PipelineTask {
	segments := append([]mergeSegment(nil), g.Segments...)
	sort.SliceStable(segments, func(i, j int) bool {
		return segments[i].RecordedAt.Before(segments[j].RecordedAt)
	})
	files := make([]FileInfo, len(segments))
	for i, seg := range segments {
		files[i] = seg.File
	}
	options := make(map[string]any, len(g.MergeOptions))
	for k, v := range g.MergeOptions {
		options[k] = v
	}
	stages := []StageConfig{{Name: StageNameMergeMkvHevc, Options: options}}
	stages = append(stages, g.TailStages...)
	info := g.RecordInfo
	if len(segments) > 0 {
		info.StartTime = segments[0].RecordedAt
	}
	return NewPipelineTask(info, &PipelineConfig{Stages: stages}, files)
}

// DecodeStageConfigs 把阶段选项里的阶段列表（可能是 []StageConfig，也可能是 JSON 反序列化得到的 []any）还原为 []StageConfig。
func DecodeStageConfigs(v any) ([]StageConfig, error) {
	switch s := v.(type) {
	case nil:
		return nil, nil
	case []StageConfig:
		return s, nil
	}
	data, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out []StageConfig
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("invalid stage list: %w", err)
	}
	return out, nil
}

// hasStage 判断管道配置是否包含指定阶段。
func hasStage(cfg *PipelineConfig, name string) bool {
	if cfg == nil {
		return false
	}
	for _, st := range cfg.Stages {
		if st.Name == name {
			return true
		}
	}
	return false
}
