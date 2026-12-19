package service

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/Ikaleio/dubias/sdk/go"
	"github.com/stretchr/testify/require"
)

func TestExtractFingerprintSummary(t *testing.T) {
	prob := 0.942
	score := 4.85
	altProb := 0.041
	report := FingerprintTestReport{
		Version:      1,
		ClaimedModel: "gpt-5.4",
		BuiltAt:      "2026-04-01T00:00:00Z",
		Analysis: &lmfpd.Analysis{
			Decision:             "scored",
			Prediction:           "gpt-5.4",
			PredictionName:       "GPT-5.4",
			FamilyPrediction:     "openai",
			FamilyPredictionName: "OpenAI",
			Probability:          &prob,
			ProbabilityStatus:    "calibrated",
			RankingScore:         &score,
			UsedOutputs:          3,
			Sequence:             &lmfpd.Sequence{ModelLike: true},
			Results: []lmfpd.AnalysisResult{
				{Model: "gpt-5.4", DisplayName: "GPT-5.4", Family: "openai", FamilyName: "OpenAI", Score: 4.85, Probability: &prob},
				{Model: "gpt-5.3", DisplayName: "GPT-5.3", Family: "openai", FamilyName: "OpenAI", Score: 1.12, Probability: &altProb},
			},
		},
		Samples: []FingerprintSampleResult{
			{Index: 0, ChallengeID: "c1", ExpectedCount: 300, ParsedCount: 300, Accepted: true, State: "complete"},
			{Index: 1, ChallengeID: "c2", ExpectedCount: 310, ParsedCount: 310, Accepted: true, State: "complete"},
			{Index: 2, ChallengeID: "c3", ExpectedCount: 320, ParsedCount: 320, Accepted: true, State: "complete"},
		},
	}
	raw, err := json.Marshal(report)
	require.NoError(t, err)

	summary := ExtractFingerprintSummary(string(raw))
	require.NotNil(t, summary)
	require.Equal(t, "scored", summary.Decision)
	require.Equal(t, "gpt-5.4", summary.Prediction)
	require.Equal(t, "GPT-5.4", summary.PredictionName)
	require.Equal(t, "openai", summary.FamilyPrediction)
	require.Equal(t, "OpenAI", summary.FamilyPredictionName)
	require.NotNil(t, summary.Probability)
	require.InDelta(t, 0.942, *summary.Probability, 1e-6)
	require.NotNil(t, summary.ModelLike)
	require.True(t, *summary.ModelLike)
	require.Equal(t, 3, summary.UsedOutputs)
	require.Equal(t, 3, summary.TotalSamples)
	require.Len(t, summary.TopResults, 2)
	require.Equal(t, "gpt-5.4", summary.TopResults[0].Model)
}

func TestPlanFromInputFingerprintValidation(t *testing.T) {
	svc := &PelicanGroupTestService{
		groups: stubPelicanGroupLookup{group: &Group{ID: 7, Name: "GPT", Status: StatusActive}},
		now:    func() time.Time { return time.Date(2026, 4, 15, 12, 0, 0, 0, time.UTC) },
	}

	plan, err := svc.planFromInput(context.Background(), PelicanGroupTestPlanInput{
		GroupID:         7,
		ModelID:         "gpt-5.4",
		QuestionKind:    QuestionKindFingerprint,
		CronExpression:  "0 */2 * * *",
		Enabled:         true,
		Prompt:          "",
		ReasoningEffort: "",
		ParallelCount:   1,
	}, nil)
	require.NoError(t, err)
	require.NotNil(t, plan.PelicanConfig)
	require.Equal(t, QuestionKindFingerprint, plan.PelicanConfig.QuestionKind)
	require.Equal(t, "", plan.PelicanConfig.Prompt)
	require.Equal(t, "", plan.PelicanConfig.ReasoningEffort)
	require.Equal(t, 1, plan.PelicanConfig.ParallelCount)

	// Parallel count > 3 is rejected for fingerprint plans.
	_, err = svc.planFromInput(context.Background(), PelicanGroupTestPlanInput{
		GroupID:       7,
		ModelID:       "gpt-5.4",
		QuestionKind:  QuestionKindFingerprint,
		ParallelCount: 4,
	}, nil)
	require.Error(t, err)

	// Pelican drawing plans still require prompt and reasoning effort.
	_, err = svc.planFromInput(context.Background(), PelicanGroupTestPlanInput{
		GroupID:      7,
		ModelID:      "gpt-5.4",
		QuestionKind: QuestionKindPelican,
	}, nil)
	require.Error(t, err)
}

func TestPublishGroupResultFingerprint(t *testing.T) {
	repo := &stubPelicanShowcaseRepo{}
	svc := &PelicanShowcaseService{
		repo:     repo,
		settings: stubPelicanShowcaseSettings{runtime: PelicanShowcaseRuntime{Enabled: true, Config: PelicanShowcaseConfig{MaxItems: 12}}},
	}

	prob := 0.88
	report := FingerprintTestReport{
		Version:      1,
		ClaimedModel: "claude-opus-4-6",
		Analysis: &lmfpd.Analysis{
			Decision:             "scored",
			Prediction:           "claude-opus-4-6",
			PredictionName:       "Claude Opus 4.6",
			FamilyPrediction:     "anthropic",
			FamilyPredictionName: "Anthropic",
			Probability:          &prob,
			ProbabilityStatus:    "calibrated",
			UsedOutputs:          3,
		},
		Samples: []FingerprintSampleResult{{Index: 0}, {Index: 1}, {Index: 2}},
	}
	raw, err := json.Marshal(report)
	require.NoError(t, err)

	svc.PublishGroupResult(context.Background(), 5, &PelicanGroupTestResult{
		ID:            42,
		GroupID:       5,
		Status:        "success",
		ResponseText:  string(raw),
		LatencyMs:     3450,
		StartedAt:     time.Now(),
		PelicanConfig: &PelicanTestConfig{QuestionKind: QuestionKindFingerprint, ModelID: "claude-opus-4-6"},
	})
	require.Len(t, repo.published, 1)
	require.Equal(t, QuestionKindFingerprint, repo.published[0].QuestionKind)
	require.NotNil(t, repo.published[0].ResultSummary)
	require.Equal(t, "claude-opus-4-6", repo.published[0].ResultSummary.Prediction)

	// Unscorable fingerprint results must not be published.
	unscorable := FingerprintTestReport{
		Version: 1,
		Analysis: &lmfpd.Analysis{
			Decision: "unscorable",
		},
	}
	unscorableRaw, err := json.Marshal(unscorable)
	require.NoError(t, err)
	svc.PublishGroupResult(context.Background(), 5, &PelicanGroupTestResult{
		ID:            43,
		GroupID:       5,
		Status:        "success",
		ResponseText:  string(unscorableRaw),
		PelicanConfig: &PelicanTestConfig{QuestionKind: QuestionKindFingerprint, ModelID: "claude-opus-4-6"},
	})
	require.Len(t, repo.published, 1)
}

func TestDubiasDetectorOfflineLoadWhenDataPresent(t *testing.T) {
	const localDataDir = "/tmp/dubias/data"
	if _, err := os.Stat(localDataDir + "/shared_detector.bin"); err != nil {
		t.Skip("local dubias data not present")
	}
	detector, err := lmfpd.Load(context.Background(), lmfpd.LoadOptions{Sources: []string{localDataDir}})
	require.NoError(t, err)
	require.NotNil(t, detector)
	challenges, err := lmfpd.GenerateChallenges(3)
	require.NoError(t, err)
	require.Len(t, challenges, 3)
}

type stubPelicanGroupLookup struct {
	group *Group
}

func (s stubPelicanGroupLookup) GetByID(_ context.Context, _ int64) (*Group, error) {
	return s.group, nil
}

type stubPelicanShowcaseSettings struct {
	runtime PelicanShowcaseRuntime
}

func (s stubPelicanShowcaseSettings) GetPelicanShowcaseRuntime(_ context.Context) (PelicanShowcaseRuntime, error) {
	return s.runtime, nil
}

func (s stubPelicanShowcaseSettings) UpdatePelicanShowcaseSettings(_ context.Context, _ bool, _ PelicanShowcaseConfig, _ *bool) (PelicanShowcaseRuntime, error) {
	return s.runtime, nil
}

type stubPelicanShowcaseRepo struct {
	published []PelicanShowcaseSnapshot
}

func (r *stubPelicanShowcaseRepo) Publish(_ context.Context, snapshot PelicanShowcaseSnapshot, _ int) error {
	r.published = append(r.published, snapshot)
	return nil
}

func (r *stubPelicanShowcaseRepo) Prune(_ context.Context, _ int, _ time.Time) error {
	return nil
}

func (r *stubPelicanShowcaseRepo) ListGroups(_ context.Context) ([]*PelicanShowcaseGroup, error) {
	return nil, nil
}

func (r *stubPelicanShowcaseRepo) ListItems(_ context.Context, _ []int64, _ int, _ time.Time) ([]*PelicanShowcaseItem, error) {
	return nil, nil
}

func (r *stubPelicanShowcaseRepo) GetItem(_ context.Context, _ int64, _ int, _ time.Time) (*PelicanShowcaseItem, error) {
	return nil, nil
}

func (r *stubPelicanShowcaseRepo) Delete(_ context.Context, _ int64) (bool, error) {
	return false, nil
}
