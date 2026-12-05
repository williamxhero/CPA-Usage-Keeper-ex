package repository

import (
	"cpa-usage-keeper/internal/entities"
	"cpa-usage-keeper/internal/helper"
	"cpa-usage-keeper/internal/pricing"
	"cpa-usage-keeper/internal/repository/dto"
)

// UsageEventCostSubject maps a normalized event to the current-price resolver.
func UsageEventCostSubject(event entities.UsageEvent) pricing.CostSubject {
	modelAlias := ""
	if event.ModelAlias != nil {
		modelAlias = *event.ModelAlias
	}
	subject := newUsagePricingCostSubject(event.APIGroupKey, event.Model, event.AuthIndex, modelAlias,
		event.ServiceTier, event.ResponseServiceTier, event.ReasoningEffort, event.Endpoint, event.ExecutorType,
		event.InputTokens, event.OutputTokens, event.CacheReadTokens, event.CacheCreationTokens)
	subject.AuthType = event.AuthType
	subject.ObservedIdentity = true
	subject.Timestamp = event.Timestamp
	return subject
}

func UsageEventRecordCostSubject(record dto.UsageEventRecord) pricing.CostSubject {
	subject := newUsagePricingCostSubject(record.APIGroupKey, record.Model, record.AuthIndex, record.ModelAlias,
		record.ServiceTier, record.ResponseServiceTier, record.ReasoningEffort, record.Endpoint, record.ExecutorType,
		record.InputTokens, record.OutputTokens, record.CacheReadTokens, record.CacheCreationTokens)
	subject.AuthType = record.AuthType
	subject.ObservedIdentity = true
	if record.PricingIdentityObserved {
		subject.AuthType = record.PricingAuthType
		subject.IdentityAuthIndex = record.PricingAuthIndex
	}
	subject.Timestamp = record.Timestamp
	return subject
}

func UsageOverviewHourlyCostSubject(row entities.UsageOverviewHourlyStat) pricing.CostSubject {
	// Runtime overview buckets are six-dimensional; alias/response/endpoint/executor stay empty.
	return newUsagePricingCostSubject(row.APIGroupKey, row.Model, row.AuthIndex, "",
		row.ServiceTier, "", row.ReasoningEffort, "", "",
		row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheCreationTokens)
}

func UsageOverviewDailyCostSubject(row entities.UsageOverviewDailyStat) pricing.CostSubject {
	// Runtime overview buckets are six-dimensional; alias/response/endpoint/executor stay empty.
	return newUsagePricingCostSubject(row.APIGroupKey, row.Model, row.AuthIndex, "",
		row.ServiceTier, "", row.ReasoningEffort, "", "",
		row.InputTokens, row.OutputTokens, row.CacheReadTokens, row.CacheCreationTokens)
}

func newUsagePricingCostSubject(
	apiGroupKey, model, authIndex, modelAlias, serviceTier, responseServiceTier, reasoningEffort, endpoint, executorType string,
	inputTokens, outputTokens, cacheReadTokens, cacheCreationTokens int64,
) pricing.CostSubject {
	return pricing.NewCostSubject(pricing.UsageDimensions{
		APIGroupKey: apiGroupKey, Model: model, AuthIndex: authIndex, ModelAlias: modelAlias,
		ServiceTier: serviceTier, ResponseServiceTier: responseServiceTier, ReasoningEffort: reasoningEffort,
		Endpoint: endpoint, ExecutorType: executorType,
	}, helper.UsageTokenCostInput{
		InputTokens: inputTokens, OutputTokens: outputTokens,
		CacheReadTokens: cacheReadTokens, CacheCreationTokens: cacheCreationTokens,
	})
}
