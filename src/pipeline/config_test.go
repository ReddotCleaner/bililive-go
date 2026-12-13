package pipeline

import (
	"testing"

	"github.com/bililive-go/bililive-go/src/configs"
	"github.com/stretchr/testify/require"
)

func stageNames(cfg *PipelineConfig) []string {
	names := make([]string, 0, len(cfg.Stages))
	for _, s := range cfg.Stages {
		names = append(names, s.Name)
	}
	return names
}

func TestConvertLegacyConfig_MkvHevcDisabledByDefault(t *testing.T) {
	legacy := configs.NewConfig().OnRecordFinished
	require.False(t, legacy.ConvertToMkvHevc)
	require.NotContains(t, stageNames(ConvertLegacyConfig(&legacy)), StageNameConvertMkvHevc)
}

func TestConvertLegacyConfig_MkvHevcStageOrderAndOptions(t *testing.T) {
	legacy := &configs.OnRecordFinished{
		FixFlvAtFirst:        true,
		ConvertToMp4:         true,
		BurnSubtitles:        true,
		SaveCover:            true,
		CustomCommandline:    "echo done",
		ConvertToMkvHevc:     true,
		MkvHevcCodec:         "hevc_nvenc",
		MkvHevcCrf:           "24",
		MkvHevcPreset:        "p5",
		MkvHevcAudioCodec:    "aac",
		MkvHevcExtraArgs:     "-pix_fmt p010le",
		MkvHevcDeleteSource:  true,
		MkvHevcMaxConcurrent: 2,
	}
	cfg := ConvertLegacyConfig(legacy)
	require.Equal(t, []string{
		StageNameFixFlv, StageNameConvertMp4, StageNameBurnSubtitles,
		StageNameConvertMkvHevc, StageNameExtractCover, StageNameCustomCmd,
	}, stageNames(cfg))

	var stage StageConfig
	for _, s := range cfg.Stages {
		if s.Name == StageNameConvertMkvHevc {
			stage = s
		}
	}
	require.Equal(t, "hevc_nvenc", stage.GetStringOption(OptionCodec, ""))
	require.Equal(t, "24", stage.GetStringOption(OptionCrf, ""))
	require.Equal(t, "p5", stage.GetStringOption(OptionPreset, ""))
	require.Equal(t, "aac", stage.GetStringOption(OptionAudioCodec, ""))
	require.Equal(t, "-pix_fmt p010le", stage.GetStringOption(OptionExtraArgs, ""))
	require.True(t, stage.GetBoolOption(OptionDeleteSource, false))
	require.Equal(t, 2, stage.Options[OptionMaxConcurrent])
}
