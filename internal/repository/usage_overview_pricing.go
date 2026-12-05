package repository

import (
	"fmt"
	"strings"
	"time"

	"cpa-usage-keeper/internal/helper"
	"cpa-usage-keeper/internal/pricing"
	"cpa-usage-keeper/internal/repository/dto"
	"cpa-usage-keeper/internal/timeutil"

	"gorm.io/gorm"
)

type usageOverviewStatProjection struct {
	BucketStart             time.Time
	APIGroupKey             string
	Model                   string
	AuthIndex               string
	ModelAlias              string
	ServiceTier             string
	ResponseServiceTier     string
	ReasoningEffort         string
	Endpoint                string
	ExecutorType            string
	RequestCount            int64
	SuccessCount            int64
	FailureCount            int64
	InputTokens             int64
	OutputTokens            int64
	ReasoningTokens         int64
	CacheReadTokens         int64
	CacheCreationTokens     int64
	TotalTokens             int64
	CostUncachedInputTokens int64
	CostOutputTokens        int64
	CostCacheReadTokens     int64
	CostCacheCreationTokens int64
}

// 标准 SQL CASE 先逐行完成计费 Token 的非负与普通输入归一化，再按启用规则所需维度合并。
const usageOverviewStatProjectionAggregateColumns = `
	SUM(request_count) AS request_count,
	SUM(success_count) AS success_count,
	SUM(failure_count) AS failure_count,
	SUM(input_tokens) AS input_tokens,
	SUM(output_tokens) AS output_tokens,
	SUM(reasoning_tokens) AS reasoning_tokens,
	SUM(cache_read_tokens) AS cache_read_tokens,
	SUM(cache_creation_tokens) AS cache_creation_tokens,
	SUM(total_tokens) AS total_tokens,
	SUM(CASE
		WHEN (CASE WHEN input_tokens > 0 THEN input_tokens ELSE 0 END) -
			(CASE WHEN cache_read_tokens > 0 THEN cache_read_tokens ELSE 0 END) -
			(CASE WHEN cache_creation_tokens > 0 THEN cache_creation_tokens ELSE 0 END) > 0
		THEN (CASE WHEN input_tokens > 0 THEN input_tokens ELSE 0 END) -
			(CASE WHEN cache_read_tokens > 0 THEN cache_read_tokens ELSE 0 END) -
			(CASE WHEN cache_creation_tokens > 0 THEN cache_creation_tokens ELSE 0 END)
		ELSE 0
	END) AS cost_uncached_input_tokens,
	SUM(CASE WHEN output_tokens > 0 THEN output_tokens ELSE 0 END) AS cost_output_tokens,
	SUM(CASE WHEN cache_read_tokens > 0 THEN cache_read_tokens ELSE 0 END) AS cost_cache_read_tokens,
	SUM(CASE WHEN cache_creation_tokens > 0 THEN cache_creation_tokens ELSE 0 END) AS cost_cache_creation_tokens`

const usageOverviewStatProjectionOuterAggregateColumns = `
	SUM(request_count) AS request_count,
	SUM(success_count) AS success_count,
	SUM(failure_count) AS failure_count,
	SUM(input_tokens) AS input_tokens,
	SUM(output_tokens) AS output_tokens,
	SUM(reasoning_tokens) AS reasoning_tokens,
	SUM(cache_read_tokens) AS cache_read_tokens,
	SUM(cache_creation_tokens) AS cache_creation_tokens,
	SUM(total_tokens) AS total_tokens,
	SUM(cost_uncached_input_tokens) AS cost_uncached_input_tokens,
	SUM(cost_output_tokens) AS cost_output_tokens,
	SUM(cost_cache_read_tokens) AS cost_cache_read_tokens,
	SUM(cost_cache_creation_tokens) AS cost_cache_creation_tokens`

// usageOverviewSixDimensionColumns matches the persisted rollup unique key after
// parent reduced overview stats to six dimensions (no model_alias / response /
// endpoint / executor_type columns on the stats tables).
var usageOverviewSixDimensionColumns = []string{
	"bucket_start", "api_group_key", "model", "auth_index", "service_tier", "reasoning_effort",
}

func loadUsageOverviewStatProjection(query *gorm.DB, filter dto.UsageQueryFilter, start, end time.Time, grain string, activeFields pricing.ActiveFields) ([]usageOverviewStatProjection, error) {
	_ = activeFields
	rows := make([]usageOverviewStatProjection, 0)
	dimensionColumns := append([]string(nil), usageOverviewSixDimensionColumns...)
	selectColumns := strings.Join(dimensionColumns, ", ") + ", " + usageOverviewStatProjectionAggregateColumns
	query = overviewBucketRead(start, end, grain).query(query.Select(selectColumns))
	if apiGroupKey := strings.TrimSpace(filter.APIGroupKey); apiGroupKey != "" {
		query = query.Where("api_group_key = ?", apiGroupKey)
	}
	query = query.Group(strings.Join(dimensionColumns, ", "))
	query = query.Order("bucket_start asc")
	if err := query.Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("load usage overview %s projection: %w", grain, err)
	}
	return rows, nil
}

type usageOverviewComparisonProjection struct {
	APIGroupKey             string
	Model                   string
	AuthIndex               string
	ModelAlias              string
	ServiceTier             string
	ResponseServiceTier     string
	ReasoningEffort         string
	Endpoint                string
	ExecutorType            string
	RequestCount            int64
	SuccessCount            int64
	FailureCount            int64
	InputTokens             int64
	OutputTokens            int64
	ReasoningTokens         int64
	CacheReadTokens         int64
	CacheCreationTokens     int64
	TotalTokens             int64
	CostUncachedInputTokens int64
	CostOutputTokens        int64
	CostCacheReadTokens     int64
	CostCacheCreationTokens int64
}

func loadUsageOverviewComparisonProjection(query *gorm.DB, filter dto.UsageQueryFilter, start, end time.Time, grain string, activeFields pricing.ActiveFields) ([]usageOverviewComparisonProjection, error) {
	_ = activeFields
	table := "usage_overview_hourly_stats"
	if grain == "daily" {
		table = "usage_overview_daily_stats"
	}
	// Comparison rollups share the six-dimension stats schema; keep model/key/auth
	// plus service_tier/reasoning_effort and leave absent columns empty after scan.
	dimensions := []string{"api_group_key", "model", "auth_index", "service_tier", "reasoning_effort"}
	where := "bucket_start >= ? AND bucket_start < ?"
	args := []any{timeutil.FormatStorageTime(start), timeutil.FormatStorageTime(end)}
	if read := overviewBucketRead(start, end, grain); !read.stableOffset {
		where = "bucket_start IN ?"
		args = []any{read.keys}
	}
	if key := strings.TrimSpace(filter.APIGroupKey); key != "" {
		where += " AND api_group_key = ?"
		args = append(args, key)
	}
	group := strings.Join(dimensions, ", ")
	sql := fmt.Sprintf("SELECT %s, %s FROM %s WHERE %s GROUP BY %s ORDER BY model ASC, api_group_key ASC", strings.Join(dimensions, ", "), usageOverviewStatProjectionAggregateColumns, table, where, group)
	rows := make([]usageOverviewComparisonProjection, 0)
	if err := query.Raw(sql, args...).Scan(&rows).Error; err != nil {
		return nil, fmt.Errorf("load usage overview %s comparison projection: %w", grain, err)
	}
	return rows, nil
}

func containsUsageOverviewDimension(columns []string, target string) bool {
	for _, column := range columns {
		if column == target {
			return true
		}
	}
	return false
}

func applyUsageOverviewStatToOverviewWithCost(overview *dto.UsageOverviewRecord, row usageOverviewStatProjection, bucketByDay bool, result pricing.CostResult) {
	applyUsageOverviewStatToSnapshotTotals(overview.Usage, row.RequestCount, row.SuccessCount, row.FailureCount, row.TotalTokens)
	if !result.Available {
		overview.Summary.CostAvailable = false
		if result.UnavailableReason != "" {
			overview.Summary.UnavailableReason = result.UnavailableReason
		}
	}
	overview.Summary.DualCosts.Add(result)
	rowCost := result.Cost.TotalCostUSD
	applyUsageOverviewStatToSummary(overview, row.InputTokens, row.CacheReadTokens, row.CacheCreationTokens, row.ReasoningTokens, rowCost)

	bucketKey, bucketMinutes := usageOverviewBucket(timeutil.NormalizeStorageTime(row.BucketStart), bucketByDay)
	applyUsageOverviewStatToSeries(&overview.Series, row.RequestCount, row.InputTokens, row.CacheReadTokens, row.TotalTokens, rowCost, bucketKey, bucketMinutes)
	addUsageSeriesDualCosts(&overview.Series, bucketKey, result.DualCosts())
}

func addUsageSeriesDualCosts(series *dto.UsageOverviewSeriesRecord, bucket string, dual pricing.DualCosts) {
	if series.DualCosts == nil {
		series.DualCosts = map[string]pricing.DualCosts{}
	}
	total := series.DualCosts[bucket]
	total.Merge(dual)
	series.DualCosts[bucket] = total
}

func calculateUsageOverviewProjectionCost(costResolver pricing.Resolver, row usageOverviewStatProjection, grain string, evidence usagePricingEvidenceMap) pricing.CostResult {
	subject := newUsagePricingCostSubject(
		row.APIGroupKey,
		row.Model,
		row.AuthIndex,
		row.ModelAlias,
		row.ServiceTier,
		row.ResponseServiceTier,
		row.ReasoningEffort,
		row.Endpoint,
		row.ExecutorType,
		row.CostUncachedInputTokens+row.CostCacheReadTokens+row.CostCacheCreationTokens,
		row.CostOutputTokens,
		row.CostCacheReadTokens,
		row.CostCacheCreationTokens,
	)
	return calculateUsageRollupCost(costResolver, subject, row.BucketStart, grain, row.RequestCount, row.TotalTokens, helper.UsageTokenCostInput{InputTokens: row.InputTokens, OutputTokens: row.OutputTokens, CacheReadTokens: row.CacheReadTokens, CacheCreationTokens: row.CacheCreationTokens}, evidence)
}
