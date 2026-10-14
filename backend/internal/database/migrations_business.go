package database

import (
	cryptorand "crypto/rand"
	"errors"
	"fmt"

	"yingce/backend/internal/model"

	"gorm.io/gorm"
)

func migrateSubscriptionPlans(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.SubscriptionPlan{}, &model.SubscriptionPlanSpec{},
		&model.UserSubscription{}, &model.SubscriptionQuotaGrant{}); err != nil {
		return err
	}
	for _, entity := range []struct {
		model  any
		fields []string
	}{
		{&model.Task{}, []string{"Priority"}},
		{&model.BillingOrder{}, []string{"PlanSubscriptionID", "PlanReservedMicrocredits"}},
		{&model.RedeemBatch{}, []string{"PrizeType", "PlanID", "SpecID"}},
		{&model.PaymentOrder{}, []string{"OrderKind", "PlanSpecID"}},
		{&model.LogicalModel{}, []string{"EarlyAccess"}},
	} {
		if !tx.Migrator().HasTable(entity.model) {
			continue
		}
		for _, field := range entity.fields {
			if !tx.Migrator().HasColumn(entity.model, field) {
				if err := tx.Migrator().AddColumn(entity.model, field); err != nil {
					return fmt.Errorf("增加套餐字段 %T.%s：%w", entity.model, field, err)
				}
			}
		}
	}
	if tx.Migrator().HasTable(&model.Task{}) && !tx.Migrator().HasIndex(&model.Task{}, "Priority") {
		return tx.Migrator().CreateIndex(&model.Task{}, "Priority")
	}
	return nil
}

func migrateInviteRewards(tx *gorm.DB) error {
	if err := tx.AutoMigrate(&model.InviteRecord{}, &model.RewardAccount{}, &model.InviteRewardRecord{},
		&model.WithdrawRequest{}, &model.WithdrawAccount{}, &model.TransferRecord{}); err != nil {
		return fmt.Errorf("创建邀请奖励结构：%w", err)
	}
	if tx.Migrator().HasTable(&model.OAuthState{}) {
		for _, field := range []string{"InviteCode", "AgreeToTerms"} {
			if !tx.Migrator().HasColumn(&model.OAuthState{}, field) {
				if err := tx.Migrator().AddColumn(&model.OAuthState{}, field); err != nil {
					return fmt.Errorf("增加 OAuth 注册字段 %s：%w", field, err)
				}
			}
		}
	}
	if !tx.Migrator().HasTable(&model.User{}) {
		return nil
	}
	if !tx.Migrator().HasColumn(&model.User{}, "InviteCode") {
		if err := tx.Migrator().AddColumn(&model.User{}, "InviteCode"); err != nil {
			return fmt.Errorf("增加用户邀请码：%w", err)
		}
	}
	if err := tx.Exec("CREATE UNIQUE INDEX IF NOT EXISTS idx_users_invite_code_nonempty ON users(invite_code) WHERE invite_code <> ''").Error; err != nil {
		return fmt.Errorf("创建邀请码唯一索引：%w", err)
	}
	var ids []string
	if err := tx.Model(&model.User{}).Where("invite_code = '' OR invite_code IS NULL").Order("id").Pluck("id", &ids).Error; err != nil {
		return err
	}
	for _, id := range ids {
		code, err := generateInviteCodeDB(tx)
		if err != nil {
			return err
		}
		if err := tx.Model(&model.User{}).Where("id = ? AND (invite_code = '' OR invite_code IS NULL)", id).UpdateColumn("invite_code", code).Error; err != nil {
			return fmt.Errorf("回填用户邀请码：%w", err)
		}
	}
	return nil
}

func generateInviteCodeDB(tx *gorm.DB) (string, error) {
	const alphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
	var entropy [8]byte
	for attempt := 0; attempt < 32; attempt++ {
		if _, err := cryptorand.Read(entropy[:]); err != nil {
			return "", err
		}
		code := make([]byte, len(entropy))
		for i, value := range entropy {
			code[i] = alphabet[int(value)%len(alphabet)]
		}
		var count int64
		if err := tx.Model(&model.User{}).Where("invite_code = ?", string(code)).Count(&count).Error; err != nil {
			return "", err
		}
		if count == 0 {
			return string(code), nil
		}
	}
	return "", errors.New("邀请码生成冲突次数过多")
}
