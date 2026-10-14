package app

import (
	"testing"

	"yingce/backend/internal/model"
)

// 子套餐显式值覆盖父值，未配置项由父值填充；布尔权益取并集。
func TestMergePlanBenefitsInheritance(t *testing.T) {
	child := model.PlanBenefitsConfig{PriorityLevel: 5, RequestsPerMinute: 90}
	parent := model.PlanBenefitsConfig{
		PriorityLevel: 8, MaxConcurrentTasks: 12, RequestsPerMinute: 60,
		StorageBytes: 1 << 40, NewModelEarlyAccess: true,
	}
	merged := mergePlanBenefits(child, parent)
	if merged.PriorityLevel != 5 {
		t.Fatalf("child explicit priority should win: %d", merged.PriorityLevel)
	}
	if merged.MaxConcurrentTasks != 12 {
		t.Fatalf("parent fills concurrency: %d", merged.MaxConcurrentTasks)
	}
	if merged.RequestsPerMinute != 90 {
		t.Fatalf("child explicit rpm should win: %d", merged.RequestsPerMinute)
	}
	if merged.StorageBytes != 1<<40 {
		t.Fatalf("parent fills storage: %d", merged.StorageBytes)
	}
	if !merged.NewModelEarlyAccess {
		t.Fatal("early access should inherit from parent")
	}
}

// 无继承时合并保持原样（nil 父级不改变子配置）。
func TestMergePlanBenefitsEmptyParent(t *testing.T) {
	child := model.PlanBenefitsConfig{PriorityLevel: 3}
	merged := mergePlanBenefits(child, model.PlanBenefitsConfig{})
	if merged.PriorityLevel != 3 || merged.MaxConcurrentTasks != 0 || merged.NewModelEarlyAccess {
		t.Fatalf("unexpected merge result: %+v", merged)
	}
}

// 系统值兜底：权益未配置或低于系统值时取系统值；优先级夹取 1-99。
func TestResolveBenefitValuesSystemFallback(t *testing.T) {
	// 系统值：并发 5、每分钟 30、存储 20GB。
	priority, maxConcurrent, rpm, storage := resolveBenefitValues(
		model.PlanBenefitsConfig{}, 5, 30, 20<<30)
	if priority != 1 || maxConcurrent != 5 || rpm != 30 || storage != 20<<30 {
		t.Fatalf("defaults: %d %d %d %d", priority, maxConcurrent, rpm, storage)
	}

	// 权益提升高于系统值：取 max；并发低于系统值：仍取系统值。
	priority, maxConcurrent, rpm, storage = resolveBenefitValues(
		model.PlanBenefitsConfig{PriorityLevel: 3, MaxConcurrentTasks: 3, RequestsPerMinute: 120, StorageBytes: 100 << 30},
		5, 30, 20<<30)
	if priority != 3 || maxConcurrent != 5 || rpm != 120 || storage != 100<<30 {
		t.Fatalf("mixed: %d %d %d %d", priority, maxConcurrent, rpm, storage)
	}

	// 优先级越界夹取。
	priority, _, _, _ = resolveBenefitValues(model.PlanBenefitsConfig{PriorityLevel: 150}, 5, 30, 0)
	if priority != 99 {
		t.Fatalf("priority clamp: %d", priority)
	}

	// 允许低于系统存储值（管理员自担），仅在未配置时兜底。
	_, _, _, storage = resolveBenefitValues(model.PlanBenefitsConfig{StorageBytes: 1 << 30}, 5, 30, 20<<30)
	if storage != 1<<30 {
		t.Fatalf("plan storage may be below system value: %d", storage)
	}
}
