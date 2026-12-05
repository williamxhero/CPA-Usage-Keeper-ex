package overview

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/timeutil"
)

// BucketKey 是 Overview 小时和自然日共用的六维唯一键，ServiceTier 固定为请求档位。
type BucketKey struct {
	BucketStart     time.Time
	APIGroupKey     string
	Model           string
	AuthIndex       string
	ServiceTier     string
	ReasoningEffort string
}

// BuildRows is the strict stored-valuation entrypoint retained for existing callers.
func BuildRows(events []entities.UsageEvent) ([]entities.UsageOverviewHourlyStat, []entities.UsageOverviewDailyStat, int64, error) {
	return BuildStoredRows(events)
}

// BuildStoredRows requires initialized finite persisted valuation fields.
func BuildStoredRows(events []entities.UsageEvent) ([]entities.UsageOverviewHourlyStat, []entities.UsageOverviewDailyStat, int64, error) {
	return buildRows(events, true)
}

// BuildOrdinaryRows aggregates ordinary facts while propagating unknown fees as NULL.
func BuildOrdinaryRows(events []entities.UsageEvent) ([]entities.UsageOverviewHourlyStat, []entities.UsageOverviewDailyStat, int64, error) {
	return buildRows(events, false)
}

func buildRows(events []entities.UsageEvent, strictStored bool) ([]entities.UsageOverviewHourlyStat, []entities.UsageOverviewDailyStat, int64, error) {
	hourly := make(map[BucketKey]*entities.UsageOverviewHourlyStat)
	daily := make(map[BucketKey]*entities.UsageOverviewDailyStat)
	hourlyUnknown := make(map[BucketKey]bool)
	dailyUnknown := make(map[BucketKey]bool)
	maxEventID := int64(0)

	for _, event := range events {
		feeKnown := event.CostUSD != nil && event.CostAvailable != nil && !math.IsNaN(*event.CostUSD) && !math.IsInf(*event.CostUSD, 0)
		if strictStored && !feeKnown {
			if event.CostUSD == nil || event.CostAvailable == nil {
				return nil, nil, 0, fmt.Errorf("usage event %d cost_usd/cost_available is not backfilled", event.ID)
			}
			return nil, nil, 0, fmt.Errorf("usage event %d cost_usd is not finite", event.ID)
		}
		if event.ID > maxEventID {
			maxEventID = event.ID
		}
		hourKey, dayKey := BucketKeysForEvent(event)

		if hourly[hourKey] == nil {
			hourly[hourKey] = &entities.UsageOverviewHourlyStat{
				BucketStart: hourKey.BucketStart, APIGroupKey: hourKey.APIGroupKey, Model: hourKey.Model,
				AuthIndex: hourKey.AuthIndex, ServiceTier: hourKey.ServiceTier, ReasoningEffort: hourKey.ReasoningEffort,
			}
		}
		if daily[dayKey] == nil {
			daily[dayKey] = &entities.UsageOverviewDailyStat{
				BucketStart: dayKey.BucketStart, APIGroupKey: dayKey.APIGroupKey, Model: dayKey.Model,
				AuthIndex: dayKey.AuthIndex, ServiceTier: dayKey.ServiceTier, ReasoningEffort: dayKey.ReasoningEffort,
			}
		}
		if strictStored || feeKnown {
			if !hourlyUnknown[hourKey] {
				ensureFeePointers(&hourly[hourKey].CostUSD, &hourly[hourKey].UnavailableCostCount)
				addEventFee(hourly[hourKey].CostUSD, hourly[hourKey].UnavailableCostCount, event)
			}
			if !dailyUnknown[dayKey] {
				ensureFeePointers(&daily[dayKey].CostUSD, &daily[dayKey].UnavailableCostCount)
				addEventFee(daily[dayKey].CostUSD, daily[dayKey].UnavailableCostCount, event)
			}
		} else {
			hourlyUnknown[hourKey] = true
			dailyUnknown[dayKey] = true
			hourly[hourKey].CostUSD = nil
			hourly[hourKey].UnavailableCostCount = nil
			daily[dayKey].CostUSD = nil
			daily[dayKey].UnavailableCostCount = nil
		}
		addEventFactsToHourlyRow(hourly[hourKey], event)
		addEventFactsToDailyRow(daily[dayKey], event)
		if event.OutputTokens > 0 && event.LatencyMS > 0 {
			speed := float64(event.OutputTokens) * 1000 / float64(event.LatencyMS)
			hourly[hourKey].SpeedTPSSum += speed
			hourly[hourKey].SpeedSampleCount++
			daily[dayKey].SpeedTPSSum += speed
			daily[dayKey].SpeedSampleCount++
			if event.TTFTMS != nil && *event.TTFTMS > 0 && *event.TTFTMS < event.LatencyMS {
				decodeSpeed := float64(event.OutputTokens) * 1000 / float64(event.LatencyMS-*event.TTFTMS)
				hourly[hourKey].DecodeSpeedTPSSum += decodeSpeed
				hourly[hourKey].DecodeSpeedSampleCount++
				daily[dayKey].DecodeSpeedTPSSum += decodeSpeed
				daily[dayKey].DecodeSpeedSampleCount++
			}
		}
	}

	hourlyRows := make([]entities.UsageOverviewHourlyStat, 0, len(hourly))
	for _, row := range hourly {
		hourlyRows = append(hourlyRows, *row)
	}
	dailyRows := make([]entities.UsageOverviewDailyStat, 0, len(daily))
	for _, row := range daily {
		dailyRows = append(dailyRows, *row)
	}
	sort.Slice(hourlyRows, func(left, right int) bool {
		return hourlyRowLess(hourlyRows[left], hourlyRows[right])
	})
	sort.Slice(dailyRows, func(left, right int) bool {
		return dailyRowLess(dailyRows[left], dailyRows[right])
	})
	return hourlyRows, dailyRows, maxEventID, nil
}

// BucketKeysForEvent 供正常聚合和显式费用重算共用维度规范化与项目时区分桶。
func BucketKeysForEvent(event entities.UsageEvent) (BucketKey, BucketKey) {
	dimensions := BucketKey{
		APIGroupKey:     normalizeRequiredDimension(event.APIGroupKey),
		Model:           normalizeRequiredDimension(event.Model),
		AuthIndex:       normalizeOptionalDimension(event.AuthIndex),
		ServiceTier:     normalizeOptionalDimension(event.ServiceTier),
		ReasoningEffort: normalizeOptionalDimension(event.ReasoningEffort),
	}
	timestamp := timeutil.NormalizeStorageTime(event.Timestamp)
	hourKey := dimensions
	hourKey.BucketStart = timestamp.Truncate(time.Hour)
	dayKey := dimensions
	dayKey.BucketStart = time.Date(timestamp.Year(), timestamp.Month(), timestamp.Day(), 0, 0, 0, 0, timestamp.Location())
	return hourKey, dayKey
}

func normalizeRequiredDimension(value string) string {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "unknown"
	}
	return trimmed
}

func normalizeOptionalDimension(value string) string {
	return strings.TrimSpace(value)
}

func ensureFeePointers(cost **float64, unavailable **int64) {
	if *cost == nil {
		zero := 0.0
		*cost = &zero
	}
	if *unavailable == nil {
		zero := int64(0)
		*unavailable = &zero
	}
}

func addEventFactsToHourlyRow(row *entities.UsageOverviewHourlyStat, event entities.UsageEvent) {
	row.RequestCount++
	if event.Failed {
		row.FailureCount++
	} else {
		row.SuccessCount++
	}
	row.InputTokens += event.InputTokens
	row.OutputTokens += event.OutputTokens
	row.ReasoningTokens += event.ReasoningTokens
	row.CachedTokens += event.CachedTokens
	row.CacheReadTokens += event.CacheReadTokens
	row.CacheCreationTokens += event.CacheCreationTokens
	row.TotalTokens += event.TotalTokens
}

func addEventFactsToDailyRow(row *entities.UsageOverviewDailyStat, event entities.UsageEvent) {
	row.RequestCount++
	if event.Failed {
		row.FailureCount++
	} else {
		row.SuccessCount++
	}
	row.InputTokens += event.InputTokens
	row.OutputTokens += event.OutputTokens
	row.ReasoningTokens += event.ReasoningTokens
	row.CachedTokens += event.CachedTokens
	row.CacheReadTokens += event.CacheReadTokens
	row.CacheCreationTokens += event.CacheCreationTokens
	row.TotalTokens += event.TotalTokens
}

func addEventFee(cost *float64, unavailable *int64, event entities.UsageEvent) {
	*cost += *event.CostUSD
	if !*event.CostAvailable {
		*unavailable += 1
	}
}

func hourlyRowLess(left, right entities.UsageOverviewHourlyStat) bool {
	return dimensionsLess(
		BucketKey{left.BucketStart, left.APIGroupKey, left.Model, left.AuthIndex, left.ServiceTier, left.ReasoningEffort},
		BucketKey{right.BucketStart, right.APIGroupKey, right.Model, right.AuthIndex, right.ServiceTier, right.ReasoningEffort},
	)
}

func dailyRowLess(left, right entities.UsageOverviewDailyStat) bool {
	return dimensionsLess(
		BucketKey{left.BucketStart, left.APIGroupKey, left.Model, left.AuthIndex, left.ServiceTier, left.ReasoningEffort},
		BucketKey{right.BucketStart, right.APIGroupKey, right.Model, right.AuthIndex, right.ServiceTier, right.ReasoningEffort},
	)
}

func dimensionsLess(left, right BucketKey) bool {
	if !left.BucketStart.Equal(right.BucketStart) {
		return left.BucketStart.Before(right.BucketStart)
	}
	leftValues := [...]string{left.APIGroupKey, left.Model, left.AuthIndex, left.ServiceTier, left.ReasoningEffort}
	rightValues := [...]string{right.APIGroupKey, right.Model, right.AuthIndex, right.ServiceTier, right.ReasoningEffort}
	for index := range leftValues {
		if leftValues[index] != rightValues[index] {
			return leftValues[index] < rightValues[index]
		}
	}
	return false
}
