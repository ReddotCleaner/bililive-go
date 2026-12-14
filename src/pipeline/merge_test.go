package pipeline

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/bililive-go/bililive-go/src/configs"
	"github.com/bililive-go/bililive-go/src/types"
	"github.com/stretchr/testify/require"
)

type memMergePersister struct {
	mu   sync.Mutex
	data map[string]string
}

func newMemMergePersister() *memMergePersister { return &memMergePersister{data: map[string]string{}} }

func (p *memMergePersister) Save(g *mergeGroup) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	b, err := json.Marshal(g)
	if err != nil {
		return err
	}
	p.data[g.LiveID] = string(b)
	return nil
}

func (p *memMergePersister) Delete(id string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.data, id)
	return nil
}

func (p *memMergePersister) LoadAll() ([]*mergeGroup, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []*mergeGroup
	for _, v := range p.data {
		var g mergeGroup
		if err := json.Unmarshal([]byte(v), &g); err != nil {
			return nil, err
		}
		out = append(out, &g)
	}
	return out, nil
}

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time          { return c.t }
func (c *fakeClock) advance(d time.Duration) { c.t = c.t.Add(d) }

type mergeHarness struct {
	clock    *fakeClock
	busy     map[types.LiveID]bool
	enqueued []*PipelineTask
	failNext bool
	persist  *memMergePersister
	merger   *SegmentMerger
}

func newMergeHarness() *mergeHarness {
	h := &mergeHarness{
		clock:   &fakeClock{t: time.Date(2026, 12, 15, 20, 0, 0, 0, time.UTC)},
		busy:    map[types.LiveID]bool{},
		persist: newMemMergePersister(),
	}
	h.merger = h.newMerger()
	return h
}

func (h *mergeHarness) newMerger() *SegmentMerger {
	return newSegmentMerger(h.persist, h.clock.now,
		func(id types.LiveID) bool { return h.busy[id] },
		func(task *PipelineTask) error {
			if h.failNext {
				h.failNext = false
				return errors.New("enqueue failed")
			}
			h.enqueued = append(h.enqueued, task)
			return nil
		})
}

func (h *mergeHarness) add(t *testing.T, live types.LiveID, path string, recordedAt time.Time) {
	t.Helper()
	require.NoError(t, h.merger.AddSegments(SegmentMergeRequest{
		RecordInfo:   RecordInfo{LiveID: live, HostName: "host", StartTime: recordedAt},
		Files:        []FileInfo{{Path: path, Type: FileTypeVideo}},
		RecordedAt:   recordedAt,
		MergeOptions: map[string]any{OptionCrf: "28", OptionDeleteSource: true},
		TailStages:   []StageConfig{{Name: StageNameExtractCover}},
		Gap:          10 * time.Minute,
	}))
}

func taskPaths(task *PipelineTask) []string {
	var out []string
	for _, f := range task.InitialFiles {
		out = append(out, f.Path)
	}
	return out
}

func TestSegmentMerger_WaitsWhileBusyAndWithinGap(t *testing.T) {
	h := newMergeHarness()
	start := h.clock.t
	h.busy["room"] = true
	h.add(t, "room", "/rec/b.mp4", start.Add(time.Minute))
	h.add(t, "room", "/rec/a.mp4", start) // 后登记但录制更早
	h.add(t, "room", "/rec/a.mp4", start) // 重复登记被去重
	require.Equal(t, []string{"/rec/b.mp4", "/rec/a.mp4"}, h.merger.pendingSegments("room"))

	// 直播间仍在录制：无论多久都不合并
	h.clock.advance(time.Hour)
	h.merger.Tick()
	require.Empty(t, h.enqueued)

	// 停止录制后，间隔内不合并
	h.busy["room"] = false
	h.clock.advance(9 * time.Minute)
	h.merger.Tick()
	require.Empty(t, h.enqueued)

	// 到期：按录制时间顺序生成一个合并任务
	h.clock.advance(time.Minute)
	h.merger.Tick()
	require.Len(t, h.enqueued, 1)
	task := h.enqueued[0]
	require.Equal(t, []string{"/rec/a.mp4", "/rec/b.mp4"}, taskPaths(task))
	require.Equal(t, []string{StageNameMergeMkvHevc, StageNameExtractCover}, stageNames(task.PipelineConfig))
	require.Equal(t, "28", task.PipelineConfig.Stages[0].Options[OptionCrf])
	require.Equal(t, types.LiveID("room"), task.RecordInfo.LiveID)
	require.True(t, task.RecordInfo.StartTime.Equal(start))
	require.Empty(t, h.merger.pendingSegments("room"))
	require.Empty(t, h.persist.data)

	// 不会重复入队
	h.clock.advance(time.Hour)
	h.merger.Tick()
	require.Len(t, h.enqueued, 1)
}

func TestSegmentMerger_NewSegmentResetsTimerAndRoomsAreSeparate(t *testing.T) {
	h := newMergeHarness()
	h.add(t, "r1", "/rec/1a.flv", h.clock.t)
	h.add(t, "r2", "/rec/2a.flv", h.clock.t)
	h.clock.advance(8 * time.Minute)
	h.add(t, "r1", "/rec/1b.flv", h.clock.t) // 断线重连产生的新分段
	h.clock.advance(3 * time.Minute)
	h.merger.Tick()
	require.Len(t, h.enqueued, 1, "只有 r2 到期")
	require.Equal(t, []string{"/rec/2a.flv"}, taskPaths(h.enqueued[0]))
	h.clock.advance(7 * time.Minute)
	h.merger.Tick()
	require.Len(t, h.enqueued, 2)
	require.Equal(t, []string{"/rec/1a.flv", "/rec/1b.flv"}, taskPaths(h.enqueued[1]))
}

func TestSegmentMerger_BusyRefreshesActivity(t *testing.T) {
	h := newMergeHarness()
	h.add(t, "room", "/rec/a.flv", h.clock.t)
	h.busy["room"] = true
	h.clock.advance(30 * time.Minute)
	h.merger.Tick() // 录制中：刷新最后活动时间
	h.busy["room"] = false
	h.clock.advance(5 * time.Minute)
	h.merger.Tick()
	require.Empty(t, h.enqueued, "停止录制后要重新等满合并间隔")
	h.clock.advance(5 * time.Minute)
	h.merger.Tick()
	require.Len(t, h.enqueued, 1)
}

func TestSegmentMerger_EnqueueFailureKeepsGroup(t *testing.T) {
	h := newMergeHarness()
	h.add(t, "room", "/rec/a.flv", h.clock.t)
	h.clock.advance(11 * time.Minute)
	h.failNext = true
	h.merger.Tick()
	require.Empty(t, h.enqueued)
	require.Equal(t, []string{"/rec/a.flv"}, h.merger.pendingSegments("room"))
	require.Len(t, h.persist.data, 1)
	h.merger.Tick()
	require.Len(t, h.enqueued, 1)
	require.Empty(t, h.persist.data)
}

func TestSegmentMerger_PersistsAcrossRestart(t *testing.T) {
	h := newMergeHarness()
	h.add(t, "expired", "/rec/e1.flv", h.clock.t)
	h.add(t, "expired", "/rec/e2.flv", h.clock.t.Add(time.Second))
	h.clock.advance(5 * time.Minute)
	h.add(t, "fresh", "/rec/f1.flv", h.clock.t)
	require.Len(t, h.persist.data, 2)

	// 模拟重启：新的 merger 从持久化数据恢复
	h.clock.advance(6 * time.Minute)
	h.busy["expired"] = true // 启动时忽略录制状态，已过期的组直接合并
	h.merger = h.newMerger()
	h.merger.load()
	require.Equal(t, []string{"/rec/e1.flv", "/rec/e2.flv"}, h.merger.pendingSegments("expired"))
	h.merger.processStartup()
	require.Len(t, h.enqueued, 1)
	require.Equal(t, []string{"/rec/e1.flv", "/rec/e2.flv"}, taskPaths(h.enqueued[0]))
	require.Equal(t, []string{StageNameMergeMkvHevc, StageNameExtractCover}, stageNames(h.enqueued[0].PipelineConfig))
	require.Equal(t, []string{"/rec/f1.flv"}, h.merger.pendingSegments("fresh"))

	h.clock.advance(5 * time.Minute)
	h.merger.Tick()
	require.Len(t, h.enqueued, 2)
	require.Empty(t, h.persist.data)
}

func TestParseMergeGap(t *testing.T) {
	require.Equal(t, DefaultMergeGap, ParseMergeGap(""))
	require.Equal(t, DefaultMergeGap, ParseMergeGap("abc"))
	require.Equal(t, DefaultMergeGap, ParseMergeGap("-5m"))
	require.Equal(t, 90*time.Second, ParseMergeGap("90s"))
	require.Equal(t, time.Hour, ParseMergeGap("1h"))
}

func TestConvertLegacyConfig_MergeSegments(t *testing.T) {
	legacy := configs.NewConfig().OnRecordFinished
	require.False(t, legacy.MkvHevcMergeSegments)
	require.Equal(t, "10m", legacy.MkvHevcMergeGap)
	legacy.ConvertToMp4 = true
	legacy.ConvertToMkvHevc = true
	legacy.MkvHevcMergeSegments = true
	legacy.MkvHevcMergeGap = "15m"
	legacy.SaveCover = true
	legacy.CustomCommandline = "echo hi"

	cfg := ConvertLegacyConfig(&legacy)
	names := stageNames(cfg)
	require.Equal(t, StageNameHevcMergeCollect, names[len(names)-1])
	require.NotContains(t, names, StageNameConvertMkvHevc)
	require.NotContains(t, names, StageNameExtractCover)
	collect := cfg.Stages[len(cfg.Stages)-1]
	require.Equal(t, "15m0s", collect.Options[OptionMergeGap])
	tail, err := DecodeStageConfigs(collect.Options[OptionTailStages])
	require.NoError(t, err)
	require.Equal(t, []string{StageNameExtractCover, StageNameCustomCmd}, stageNames(&PipelineConfig{Stages: tail}))

	// JSON 往返（任务持久化）后仍可解码
	b, err := json.Marshal(cfg)
	require.NoError(t, err)
	var back PipelineConfig
	require.NoError(t, json.Unmarshal(b, &back))
	tail2, err := DecodeStageConfigs(back.Stages[len(back.Stages)-1].Options[OptionTailStages])
	require.NoError(t, err)
	require.Equal(t, tail, tail2)

	legacy.MkvHevcMergeSegments = false
	names = stageNames(ConvertLegacyConfig(&legacy))
	require.Contains(t, names, StageNameConvertMkvHevc)
	require.Contains(t, names, StageNameExtractCover)
}
