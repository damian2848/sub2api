package service

import (
	"context"
	"time"
)

// PelicanTestConfig stores intelligence test inputs; a missing config keeps the
// plan on the legacy connectivity test.
type PelicanTestConfig struct {
	QuestionKind    string   `json:"question_kind,omitempty"`
	Prompt          string   `json:"prompt"`
	ReasoningEffort string   `json:"reasoning_effort"`
	ParallelCount   int      `json:"parallel_count"`
	TestChannel     string   `json:"test_channel,omitempty"`
	ModelID         string   `json:"model_id,omitempty"`
	ModelIDs        []string `json:"model_ids,omitempty"`
}

// ScheduledTestPlan represents a scheduled test plan domain model.
type ScheduledTestPlan struct {
	ID             int64              `json:"id"`
	AccountID      int64              `json:"account_id"`
	ModelID        string             `json:"model_id"`
	CronExpression string             `json:"cron_expression"`
	Enabled        bool               `json:"enabled"`
	MaxResults     int                `json:"max_results"`
	AutoRecover    bool               `json:"auto_recover"`
	PelicanConfig  *PelicanTestConfig `json:"pelican_config,omitempty"`
	RunningUntil   *time.Time         `json:"running_until,omitempty"`
	LastRunAt      *time.Time         `json:"last_run_at"`
	NextRunAt      *time.Time         `json:"next_run_at"`
	CreatedAt      time.Time          `json:"created_at"`
	UpdatedAt      time.Time          `json:"updated_at"`
}

// ScheduledTestResult represents a single test execution result.
type ScheduledTestResult struct {
	ID            int64              `json:"id"`
	PlanID        int64              `json:"plan_id"`
	Status        string             `json:"status"`
	ResponseText  string             `json:"response_text"`
	ErrorMessage  string             `json:"error_message"`
	LatencyMs     int64              `json:"latency_ms"`
	PelicanConfig *PelicanTestConfig `json:"pelican_config,omitempty"`
	StartedAt     time.Time          `json:"started_at"`
	FinishedAt    time.Time          `json:"finished_at"`
	CreatedAt     time.Time          `json:"created_at"`
}

// ScheduledTestPlanRepository defines the data access interface for test plans.
type ScheduledTestPlanRepository interface {
	Create(ctx context.Context, plan *ScheduledTestPlan) (*ScheduledTestPlan, error)
	GetByID(ctx context.Context, id int64) (*ScheduledTestPlan, error)
	ListByAccountID(ctx context.Context, accountID int64) ([]*ScheduledTestPlan, error)
	ListDue(ctx context.Context, now time.Time) ([]*ScheduledTestPlan, error)
	Update(ctx context.Context, plan *ScheduledTestPlan) (*ScheduledTestPlan, error)
	Delete(ctx context.Context, id int64) error
	UpdateAfterRun(ctx context.Context, id int64, lastRunAt time.Time, nextRunAt time.Time) error
	ClaimPelican(ctx context.Context, plan *ScheduledTestPlan, now, until, next time.Time) (bool, error)
	FinishPelican(ctx context.Context, id int64, until, finished time.Time) error
}

// PelicanHistoryResult includes account identity without exposing credentials.
// PelicanHistoryPage is a cursor page of account-level Pelican results.
type PelicanHistoryPage struct {
	Items      []*PelicanHistoryResult `json:"items"`
	NextCursor int64                   `json:"next_cursor"`
}

type PelicanHistoryResult struct {
	ScheduledTestResult
	AccountID   int64  `json:"account_id"`
	AccountName string `json:"account_name"`
}

// ScheduledTestResultRepository defines the data access interface for test results.
type ScheduledTestResultRepository interface {
	Create(ctx context.Context, result *ScheduledTestResult) (*ScheduledTestResult, error)
	ListByPlanID(ctx context.Context, planID int64, limit int) ([]*ScheduledTestResult, error)
	PruneOldResults(ctx context.Context, planID int64, keepCount int) error
	PruneExpiredPelican(ctx context.Context, before time.Time) error
	GetResult(ctx context.Context, planID, resultID int64) (*ScheduledTestResult, error)
	ListPelicanHistory(ctx context.Context, beforeID int64, limit int) ([]*PelicanHistoryResult, error)
}
