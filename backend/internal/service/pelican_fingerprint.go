package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/Ikaleio/dubias/sdk/go"
	"github.com/gin-gonic/gin"
)

const (
	QuestionKindPelican     = "pelican"
	QuestionKindCandy       = "candy"
	QuestionKindFingerprint = "fingerprint"

	fingerprintChallengeCount    = 3
	fingerprintMaxRawTextBytes   = 8192
	fingerprintDetectorCacheTTL  = 24 * time.Hour
	fingerprintMaxSummaryResults = 5
)

// FingerprintSampleResult captures one Dubias challenge reply within a round.
type FingerprintSampleResult struct {
	Index         int    `json:"index"`
	ChallengeID   string `json:"challenge_id"`
	ExpectedCount int    `json:"expected_count"`
	ParsedCount   int    `json:"parsed_count"`
	Accepted      bool   `json:"accepted"`
	State         string `json:"state"`
	LatencyMs     int64  `json:"latency_ms"`
	Error         string `json:"error,omitempty"`
	RawText       string `json:"raw_text,omitempty"`
}

// FingerprintTestReport is stored as JSON in response_text for fingerprint tests.
type FingerprintTestReport struct {
	Version      int                       `json:"version"`
	ClaimedModel string                    `json:"claimed_model"`
	BuiltAt      string                    `json:"built_at,omitempty"`
	Analysis     *lmfpd.Analysis           `json:"analysis,omitempty"`
	Samples      []FingerprintSampleResult `json:"samples"`
}

// FingerprintCandidateSummary is a compact ranked model candidate for gallery cards.
type FingerprintCandidateSummary struct {
	Model       string   `json:"model"`
	DisplayName string   `json:"display_name"`
	Family      string   `json:"family"`
	FamilyName  string   `json:"family_name"`
	Score       float64  `json:"score"`
	Probability *float64 `json:"probability,omitempty"`
}

// FingerprintSummary is persisted in pelican_showcase_items.result_summary so
// showcase cards can render fingerprint results immediately without fetching full reports.
type FingerprintSummary struct {
	Decision             string                        `json:"decision"`
	Prediction           string                        `json:"prediction"`
	PredictionName       string                        `json:"prediction_name"`
	FamilyPrediction     string                        `json:"family_prediction"`
	FamilyPredictionName string                        `json:"family_prediction_name"`
	Probability          *float64                      `json:"probability,omitempty"`
	ProbabilityStatus    string                        `json:"probability_status"`
	RankingScore         *float64                      `json:"ranking_score,omitempty"`
	UsedOutputs          int                           `json:"used_outputs"`
	TotalSamples         int                           `json:"total_samples"`
	ModelLike            *bool                         `json:"model_like,omitempty"`
	TopResults           []FingerprintCandidateSummary `json:"top_results,omitempty"`
}

func isFingerprintPlan(cfg *PelicanTestConfig) bool {
	return cfg != nil && strings.EqualFold(strings.TrimSpace(cfg.QuestionKind), QuestionKindFingerprint)
}

// ParseFingerprintReport decodes a stored fingerprint report JSON string.
func ParseFingerprintReport(raw string) (*FingerprintTestReport, error) {
	var report FingerprintTestReport
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		return nil, err
	}
	return &report, nil
}

// ExtractFingerprintSummary builds a compact summary from a stored fingerprint report JSON.
func ExtractFingerprintSummary(raw string) *FingerprintSummary {
	report, err := ParseFingerprintReport(raw)
	if err != nil || report == nil || report.Analysis == nil {
		return nil
	}
	return BuildFingerprintSummary(report)
}

// BuildFingerprintSummary converts a full report into a compact gallery summary.
func BuildFingerprintSummary(report *FingerprintTestReport) *FingerprintSummary {
	if report == nil || report.Analysis == nil {
		return nil
	}
	a := report.Analysis
	summary := &FingerprintSummary{
		Decision:             a.Decision,
		Prediction:           a.Prediction,
		PredictionName:       a.PredictionName,
		FamilyPrediction:     a.FamilyPrediction,
		FamilyPredictionName: a.FamilyPredictionName,
		Probability:          a.Probability,
		ProbabilityStatus:    a.ProbabilityStatus,
		RankingScore:         a.RankingScore,
		UsedOutputs:          a.UsedOutputs,
		TotalSamples:         len(report.Samples),
	}
	if a.Sequence != nil {
		modelLike := a.Sequence.ModelLike
		summary.ModelLike = &modelLike
	}
	limit := len(a.Results)
	if limit > fingerprintMaxSummaryResults {
		limit = fingerprintMaxSummaryResults
	}
	if limit > 0 {
		summary.TopResults = make([]FingerprintCandidateSummary, limit)
		for i := 0; i < limit; i++ {
			r := a.Results[i]
			summary.TopResults[i] = FingerprintCandidateSummary{
				Model:       r.Model,
				DisplayName: r.DisplayName,
				Family:      r.Family,
				FamilyName:  r.FamilyName,
				Score:       r.Score,
				Probability: r.Probability,
			}
		}
	}
	return summary
}

type fingerprintDetectorCache struct {
	mu       sync.Mutex
	detector *lmfpd.Detector
	loadedAt time.Time
}

var sharedFingerprintCache fingerprintDetectorCache

// loadFingerprintDetector can be overridden in tests.
var loadFingerprintDetector = defaultLoadFingerprintDetector

func defaultLoadFingerprintDetector(ctx context.Context) (*lmfpd.Detector, error) {
	sharedFingerprintCache.mu.Lock()
	defer sharedFingerprintCache.mu.Unlock()
	if sharedFingerprintCache.detector != nil && time.Since(sharedFingerprintCache.loadedAt) < fingerprintDetectorCacheTTL {
		return sharedFingerprintCache.detector, nil
	}
	opts := lmfpd.LoadOptions{TTL: fingerprintDetectorCacheTTL}
	if dir := strings.TrimSpace(os.Getenv("DUBIAS_DATA_DIR")); dir != "" {
		opts.Sources = []string{dir}
	}
	if cachePath := strings.TrimSpace(os.Getenv("DUBIAS_CACHE_PATH")); cachePath != "" {
		opts.Cache = cachePath
	}
	d, err := lmfpd.Load(ctx, opts)
	if err != nil {
		if sharedFingerprintCache.detector != nil {
			return sharedFingerprintCache.detector, nil
		}
		return nil, err
	}
	sharedFingerprintCache.detector = d
	sharedFingerprintCache.loadedAt = time.Now()
	return d, nil
}

// runFingerprintBackground runs one Dubias model fingerprint detection round
// (3 randomized number challenges) against the specified account and scores the replies.
func (s *AccountTestService) runFingerprintBackground(ctx context.Context, accountID int64, model string, cfg *PelicanTestConfig) (*ScheduledTestResult, error) {
	started := time.Now()
	snapshot := *cfg
	snapshot.QuestionKind = QuestionKindFingerprint
	snapshot.ModelID = model

	detector, err := loadFingerprintDetector(ctx)
	if err != nil {
		finished := time.Now()
		return &ScheduledTestResult{
			Status:        "failed",
			ErrorMessage:  "fingerprint_detector_unavailable: " + err.Error(),
			LatencyMs:     finished.Sub(started).Milliseconds(),
			StartedAt:     started,
			FinishedAt:    finished,
			PelicanConfig: &snapshot,
		}, nil
	}

	challenges, err := lmfpd.GenerateChallenges(fingerprintChallengeCount)
	if err != nil {
		finished := time.Now()
		return &ScheduledTestResult{
			Status:        "failed",
			ErrorMessage:  "fingerprint_challenge_failed: " + err.Error(),
			LatencyMs:     finished.Sub(started).Milliseconds(),
			StartedAt:     started,
			FinishedAt:    finished,
			PelicanConfig: &snapshot,
		}, nil
	}

	outputs := make([]lmfpd.Output, len(challenges))
	samples := make([]FingerprintSampleResult, len(challenges))

	var wg sync.WaitGroup
	for i, challenge := range challenges {
		wg.Add(1)
		go func(idx int, ch lmfpd.Challenge) {
			defer wg.Done()
			sampleStarted := time.Now()
			defer func() {
				if recover() != nil {
					outputs[idx] = lmfpd.Output{ExpectedCount: ch.ExpectedCount}
					samples[idx] = FingerprintSampleResult{
						Index:         idx,
						ChallengeID:   ch.ID,
						ExpectedCount: ch.ExpectedCount,
						State:         "failed",
						LatencyMs:     time.Since(sampleStarted).Milliseconds(),
						Error:         "fingerprint_sample_panic",
					}
				}
			}()

			sampleCtx := withPelicanTestOptions(ctx, pelicanTestOptions{testChannel: cfg.TestChannel})
			sampleCtx, cancel := context.WithCancel(sampleCtx)
			defer cancel()

			w := &pelicanRecorder{ResponseRecorder: httptest.NewRecorder(), cancel: cancel}
			c, _ := gin.CreateTestContext(w)
			c.Request = (&http.Request{Header: make(http.Header)}).WithContext(sampleCtx)
			runErr := s.TestPelicanAccountConnection(c, accountID, model, ch.Prompt, cfg.ReasoningEffort)

			output, message := parsePelicanOutput(w.Body.String())
			if w.overflow {
				output = ""
				message = pelicanErrCaptureLimit
			}
			if runErr != nil && message == "" {
				message = runErr.Error()
			}
			if pelicanUsageFromContext(ctx) != nil {
				u := startPelicanTestUsage(ctx, "pelican")
				if u != nil {
					u.model = model
					for _, line := range strings.Split(w.Body.String(), "\n") {
						if data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:"); ok {
							u.read(strings.TrimSpace(data))
						}
					}
				}
			}

			parsed := lmfpd.ParseNumbers(output)
			state := "complete"
			if message != "" {
				state = "failed"
			}
			outputs[idx] = lmfpd.Output{Text: output, ExpectedCount: ch.ExpectedCount}
			samples[idx] = FingerprintSampleResult{
				Index:         idx,
				ChallengeID:   ch.ID,
				ExpectedCount: ch.ExpectedCount,
				ParsedCount:   len(parsed),
				State:         state,
				LatencyMs:     time.Since(sampleStarted).Milliseconds(),
				Error:         message,
				RawText:       truncateFingerprintUTF8(output, fingerprintMaxRawTextBytes),
			}
		}(i, challenge)
	}
	wg.Wait()

	// If every challenge failed before yielding any numbers, return empty ResponseText
	// so group test failover can retry on another account.
	var firstErr string
	anyNumbers := false
	for _, sample := range samples {
		if sample.ParsedCount > 0 {
			anyNumbers = true
		}
		if sample.Error != "" && firstErr == "" {
			firstErr = sample.Error
		}
	}
	if !anyNumbers && firstErr != "" {
		finished := time.Now()
		return &ScheduledTestResult{
			Status:        "failed",
			ResponseText:  "",
			ErrorMessage:  firstErr,
			LatencyMs:     finished.Sub(started).Milliseconds(),
			StartedAt:     started,
			FinishedAt:    finished,
			PelicanConfig: &snapshot,
		}, nil
	}

	analysis, err := detector.Analyze(outputs, false)
	if err != nil {
		finished := time.Now()
		return &ScheduledTestResult{
			Status:        "failed",
			ErrorMessage:  "fingerprint_analysis_failed: " + err.Error(),
			LatencyMs:     finished.Sub(started).Milliseconds(),
			StartedAt:     started,
			FinishedAt:    finished,
			PelicanConfig: &snapshot,
		}, nil
	}
	for i := range samples {
		if i < len(analysis.Diagnostics) {
			samples[i].Accepted = analysis.Diagnostics[i].Accepted
		}
	}

	report := FingerprintTestReport{
		Version:      1,
		ClaimedModel: model,
		BuiltAt:      detector.BuiltAt(),
		Analysis:     analysis,
		Samples:      samples,
	}
	rawReport, err := json.Marshal(report)
	if err != nil {
		finished := time.Now()
		return &ScheduledTestResult{
			Status:        "failed",
			ErrorMessage:  "fingerprint_marshal_failed: " + err.Error(),
			LatencyMs:     finished.Sub(started).Milliseconds(),
			StartedAt:     started,
			FinishedAt:    finished,
			PelicanConfig: &snapshot,
		}, nil
	}

	status := "success"
	errorMessage := ""
	if analysis.Decision == "unscorable" {
		status = "failed"
		errorMessage = analysis.Evidence.Reason
		if errorMessage == "" {
			errorMessage = "fingerprint_unscorable: not enough valid samples"
		}
	}
	finished := time.Now()
	return &ScheduledTestResult{
		Status:        status,
		ResponseText:  string(rawReport),
		ErrorMessage:  errorMessage,
		LatencyMs:     finished.Sub(started).Milliseconds(),
		StartedAt:     started,
		FinishedAt:    finished,
		PelicanConfig: &snapshot,
	}, nil
}

func truncateFingerprintUTF8(value string, maxBytes int) string {
	if len(value) <= maxBytes {
		return value
	}
	cut := maxBytes
	for cut > 0 && !utf8.RuneStart(value[cut]) {
		cut--
	}
	return value[:cut]
}
