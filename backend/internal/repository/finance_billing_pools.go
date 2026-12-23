package repository

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"yingce/backend/internal/model"
)

type creditPool uint8

const (
	poolGeneral creditPool = iota + 1
	poolImage
	poolVideo
)

// creditSource 是个人通用余额的来源分桶。团队账户的通用余额始终记入 legacy。
type creditSource uint8

const (
	sourceGift creditSource = iota + 1
	sourceTopup
	sourceLegacy
)

// generalSourceOrder 定义通用余额的扣减顺序：先赠后充，最后才是来源未明的历史余额。
// 退款和释放按相反顺序归还，保证未消费部分回到预留时的来源。
var generalSourceOrder = []creditSource{sourceGift, sourceTopup, sourceLegacy}

var (
	errPoolSupplementInsufficient = errors.New("insufficient pool supplement")
	errPoolReservedInconsistent   = errors.New("reserved credit balance is inconsistent")
)

// generalSplit 保存通用池在三个来源上的金额分布。
type generalSplit struct {
	Gift   int64
	Topup  int64
	Legacy int64
}

func (g generalSplit) total() int64 { return g.Gift + g.Topup + g.Legacy }

func (g generalSplit) get(source creditSource) int64 {
	switch source {
	case sourceGift:
		return g.Gift
	case sourceTopup:
		return g.Topup
	default:
		return g.Legacy
	}
}

func (g *generalSplit) add(source creditSource, delta int64) {
	switch source {
	case sourceGift:
		g.Gift += delta
	case sourceTopup:
		g.Topup += delta
	default:
		g.Legacy += delta
	}
}

func (g *generalSplit) addSplit(other generalSplit) {
	g.Gift += other.Gift
	g.Topup += other.Topup
	g.Legacy += other.Legacy
}

func (g generalSplit) negate() generalSplit {
	return generalSplit{Gift: -g.Gift, Topup: -g.Topup, Legacy: -g.Legacy}
}

func (g generalSplit) minus(other generalSplit) generalSplit {
	return generalSplit{Gift: g.Gift - other.Gift, Topup: g.Topup - other.Topup, Legacy: g.Legacy - other.Legacy}
}

type poolAllocation struct {
	General generalSplit
	Image   int64
	Video   int64
}

func (a poolAllocation) total() int64 {
	return a.General.total() + a.Image + a.Video
}

func negateAllocation(a poolAllocation) poolAllocation {
	return poolAllocation{General: a.General.negate(), Image: -a.Image, Video: -a.Video}
}

func (a poolAllocation) plus(other poolAllocation) poolAllocation {
	return poolAllocation{
		General: generalSplit{
			Gift:   a.General.Gift + other.General.Gift,
			Topup:  a.General.Topup + other.General.Topup,
			Legacy: a.General.Legacy + other.General.Legacy,
		},
		Image: a.Image + other.Image,
		Video: a.Video + other.Video,
	}
}

func (a poolAllocation) minus(other poolAllocation) poolAllocation {
	return poolAllocation{
		General: generalSplit{
			Gift:   a.General.Gift - other.General.Gift,
			Topup:  a.General.Topup - other.General.Topup,
			Legacy: a.General.Legacy - other.General.Legacy,
		},
		Image: a.Image - other.Image,
		Video: a.Video - other.Video,
	}
}

// InsufficientPoolCreditsError 标识总积分中含能力受限积分，但符合当前任务能力的可用积分不足。
// Unwrap 保持匹配 ErrInsufficientCredits，兼容既有的错误分支判断。
type InsufficientPoolCreditsError struct {
	Capability       string
	GeneralAvailable int64
	ImageAvailable   int64
	VideoAvailable   int64
}

func (e *InsufficientPoolCreditsError) Unwrap() error {
	return ErrInsufficientCredits
}

func (e *InsufficientPoolCreditsError) Error() string {
	switch e.Capability {
	case model.RedeemCapabilityImage:
		return "可用通用积分及图片专享积分不足，请先充值（仅限视频卡密的积分不能用于图片）"
	case model.RedeemCapabilityVideo:
		if e.ImageAvailable > 0 {
			return "视频消耗仅支持通用积分或视频专享积分，您账号中的「仅限图片」卡密积分不可用于视频生成，请先充值"
		}
		return "可用通用积分及视频专享积分不足，请先充值"
	default:
		return "可用通用积分不足（仅限图片或仅限视频的卡密积分不可用于该能力），请先充值"
	}
}

func isAgentBillingScene(scene string) bool {
	switch strings.TrimSpace(scene) {
	case "cloud_agent", "cloud_agent_step", "cloud_agent_context_compaction":
		return true
	default:
		return false
	}
}

func billingPoolOrder(order model.BillingOrder) []creditPool {
	if order.TeamID != "" {
		return []creditPool{poolGeneral}
	}
	// Agent 对话步骤不受专用卡密限制：优先用通用积分，不足时允许由图片/视频专享积分补充推理步骤消耗。
	if isAgentBillingScene(order.Scene) {
		return []creditPool{poolGeneral, poolImage, poolVideo}
	}
	switch strings.ToLower(strings.TrimSpace(order.Capability)) {
	case model.RedeemCapabilityImage:
		return []creditPool{poolImage, poolGeneral}
	case model.RedeemCapabilityVideo:
		return []creditPool{poolVideo, poolGeneral}
	default:
		return []creditPool{poolGeneral}
	}
}

// generalAvailableSplit 读取通用可用余额的来源分布。legacy 作为残差，使分桶之和始终等于通用总额，
// 从而兼容尚未写入分桶的旧数据。
func generalAvailableSplit(account model.CreditAccount) generalSplit {
	return generalSplit{
		Gift:   account.GiftAvailableMicrocredits,
		Topup:  account.TopupAvailableMicrocredits,
		Legacy: account.AvailableMicrocredits - account.GiftAvailableMicrocredits - account.TopupAvailableMicrocredits,
	}
}

func generalReservedSplit(account model.CreditAccount) generalSplit {
	return generalSplit{
		Gift:   account.GiftReservedMicrocredits,
		Topup:  account.TopupReservedMicrocredits,
		Legacy: account.ReservedMicrocredits - account.GiftReservedMicrocredits - account.TopupReservedMicrocredits,
	}
}

func generalAvailableColumn(source creditSource) string {
	switch source {
	case sourceGift:
		return "gift_available_microcredits"
	case sourceTopup:
		return "topup_available_microcredits"
	default:
		return "legacy_available_microcredits"
	}
}

// creditSourceForLedgerType 把入账类型映射到来源：实付充值为充值，可确认的会员赠送、
// 注册/签到奖励和邀请返佣为赠送；兑换码、管理员调整和团队划转无法证明来源，记入 legacy。
func creditSourceForLedgerType(entryType model.CreditLedgerType) creditSource {
	switch entryType {
	case model.CreditLedgerPaymentTopup:
		return sourceTopup
	case model.CreditLedgerMembershipBonus, model.CreditLedgerSignupBonus, model.CreditLedgerCheckinBonus, model.CreditLedgerReferral:
		return sourceGift
	default:
		return sourceLegacy
	}
}

func allocateGeneral(available, reserved generalSplit, amount int64) (generalSplit, int64) {
	var taken generalSplit
	rem := amount
	// legacy 允许为负（Token 透支记在其上），单个来源的正余额不能抵消这笔透支。
	// 只能按通用净额分配，否则会取走超出净额的 topup/gift，使总额变负而整体被拒。
	netAvailable := available.total()
	for _, source := range generalSourceOrder {
		if rem <= 0 || netAvailable <= 0 {
			break
		}
		avail := available.get(source)
		res := reserved.get(source)
		if avail <= 0 || res < 0 || res == math.MaxInt64 {
			continue
		}
		maxRoom := int64(math.MaxInt64) - res
		take := min(rem, min(avail, maxRoom))
		if take > netAvailable {
			take = netAvailable
		}
		if take <= 0 {
			continue
		}
		taken.add(source, take)
		rem -= take
		netAvailable -= take
	}
	return taken, rem
}

// consumeGeneralSplit 按扣减顺序从已持有的通用预留中消耗。
func consumeGeneralSplit(held generalSplit, amount int64) (generalSplit, int64) {
	var taken generalSplit
	rem := amount
	for _, source := range generalSourceOrder {
		if rem <= 0 {
			break
		}
		available := held.get(source)
		if available <= 0 {
			continue
		}
		take := min(rem, available)
		taken.add(source, take)
		rem -= take
	}
	return taken, rem
}

// releaseGeneralSplit 按扣减的相反顺序释放预留，保留“先赠后充”的剩余分布。
func releaseGeneralSplit(held generalSplit, amount int64) (generalSplit, int64) {
	var released generalSplit
	rem := amount
	for index := len(generalSourceOrder) - 1; index >= 0; index-- {
		if rem <= 0 {
			break
		}
		source := generalSourceOrder[index]
		available := held.get(source)
		if available <= 0 {
			continue
		}
		take := min(rem, available)
		released.add(source, take)
		rem -= take
	}
	return released, rem
}

func orderReservedAllocation(order model.BillingOrder, reservedTotal int64) poolAllocation {
	if reservedTotal <= 0 {
		reservedTotal = order.ReservedAmountMicrocredits
	}
	if reservedTotal <= 0 {
		reservedTotal = order.AmountMicrocredits
	}
	imageRes := max(order.ImageReservedMicrocredits, int64(0))
	videoRes := max(order.VideoReservedMicrocredits, int64(0))
	generalRes := max(reservedTotal-imageRes-videoRes, int64(0))
	split := reconcileGeneralSplit(generalSplit{
		Gift:   order.GiftReservedMicrocredits,
		Topup:  order.TopupReservedMicrocredits,
		Legacy: order.LegacyReservedMicrocredits,
	}, generalRes)
	return poolAllocation{General: split, Image: imageRes, Video: videoRes}
}

// reconcileGeneralSplit 让分桶之和等于给定的通用总额；余量并入 legacy，兼容没有分桶的旧订单。
func reconcileGeneralSplit(split generalSplit, total int64) generalSplit {
	if split.Gift < 0 {
		split.Gift = 0
	}
	if split.Topup < 0 {
		split.Topup = 0
	}
	split.Legacy = total - split.Gift - split.Topup
	return split
}

func applyAccountPoolDeltas(tx *gorm.DB, order model.BillingOrder, availDelta poolAllocation, resDelta poolAllocation, requireAvailNonNegative bool, requireResNonNegative bool) (model.CreditAccount, error) {
	query := billingAccountQuery(tx, order)
	updates := map[string]any{
		"version":    gorm.Expr("version + 1"),
		"updated_at": time.Now(),
	}
	addColumn := func(column string, delta int64, requireNonNegative bool) {
		if delta == 0 {
			return
		}
		if requireNonNegative && delta < 0 {
			query = query.Where(column+" >= ?", -delta)
		}
		if delta > 0 {
			query = query.Where(column+" <= ?", int64(math.MaxInt64)-delta)
		}
		updates[column] = gorm.Expr(column+" + ?", delta)
	}
	applyGeneralSide := func(avail generalSplit, res generalSplit, requireAvailNonNegative bool, requireResNonNegative bool) {
		if total := avail.total(); total != 0 {
			// 总额先做约束，分桶只跟踪可确认来源；legacy 作为残差承接漂移或透支，不再单独约束。
			if requireAvailNonNegative && total < 0 {
				query = query.Where("available_microcredits >= ?", -total)
			}
			if total > 0 {
				query = query.Where("available_microcredits <= ?", int64(math.MaxInt64)-total)
			}
			updates["available_microcredits"] = gorm.Expr("available_microcredits + ?", total)
		}
		if total := res.total(); total != 0 {
			if requireResNonNegative && total < 0 {
				query = query.Where("reserved_microcredits >= ?", -total)
			}
			if total > 0 {
				query = query.Where("reserved_microcredits <= ?", int64(math.MaxInt64)-total)
			}
			updates["reserved_microcredits"] = gorm.Expr("reserved_microcredits + ?", total)
		}
		if avail.Gift != 0 {
			if requireAvailNonNegative && avail.Gift < 0 {
				query = query.Where("gift_available_microcredits >= ?", -avail.Gift)
			}
			if avail.Gift > 0 {
				query = query.Where("gift_available_microcredits <= ?", int64(math.MaxInt64)-avail.Gift)
			}
			updates["gift_available_microcredits"] = gorm.Expr("gift_available_microcredits + ?", avail.Gift)
		}
		if avail.Topup != 0 {
			if requireAvailNonNegative && avail.Topup < 0 {
				query = query.Where("topup_available_microcredits >= ?", -avail.Topup)
			}
			if avail.Topup > 0 {
				query = query.Where("topup_available_microcredits <= ?", int64(math.MaxInt64)-avail.Topup)
			}
			updates["topup_available_microcredits"] = gorm.Expr("topup_available_microcredits + ?", avail.Topup)
		}
		if legacyDelta := avail.total() - avail.Gift - avail.Topup; legacyDelta != 0 {
			updates["legacy_available_microcredits"] = gorm.Expr("legacy_available_microcredits + ?", legacyDelta)
		}
		if res.Gift != 0 {
			if requireResNonNegative && res.Gift < 0 {
				query = query.Where("gift_reserved_microcredits >= ?", -res.Gift)
			}
			if res.Gift > 0 {
				query = query.Where("gift_reserved_microcredits <= ?", int64(math.MaxInt64)-res.Gift)
			}
			updates["gift_reserved_microcredits"] = gorm.Expr("gift_reserved_microcredits + ?", res.Gift)
		}
		if res.Topup != 0 {
			if requireResNonNegative && res.Topup < 0 {
				query = query.Where("topup_reserved_microcredits >= ?", -res.Topup)
			}
			if res.Topup > 0 {
				query = query.Where("topup_reserved_microcredits <= ?", int64(math.MaxInt64)-res.Topup)
			}
			updates["topup_reserved_microcredits"] = gorm.Expr("topup_reserved_microcredits + ?", res.Topup)
		}
		if legacyDelta := res.total() - res.Gift - res.Topup; legacyDelta != 0 {
			updates["legacy_reserved_microcredits"] = gorm.Expr("legacy_reserved_microcredits + ?", legacyDelta)
		}
	}
	applyGeneralSide(availDelta.General, resDelta.General, requireAvailNonNegative, requireResNonNegative)
	addColumn("image_available_microcredits", availDelta.Image, requireAvailNonNegative)
	addColumn("image_reserved_microcredits", resDelta.Image, requireResNonNegative)
	addColumn("video_available_microcredits", availDelta.Video, requireAvailNonNegative)
	addColumn("video_reserved_microcredits", resDelta.Video, requireResNonNegative)

	updated := query.Updates(updates)
	if updated.Error != nil {
		return model.CreditAccount{}, updated.Error
	}
	if updated.RowsAffected != 1 {
		return model.CreditAccount{}, ErrBillingStateConflict
	}
	var account model.CreditAccount
	if err := billingAccountQuery(tx, order).First(&account).Error; err != nil {
		return model.CreditAccount{}, err
	}
	return account, nil
}

func allocateFromPools(account model.CreditAccount, pools []creditPool, amount int64) (poolAllocation, int64) {
	var alloc poolAllocation
	rem := amount
	generalAvailable := generalAvailableSplit(account)
	generalReserved := generalReservedSplit(account)
	for _, p := range pools {
		if rem <= 0 {
			break
		}
		switch p {
		case poolGeneral:
			taken, leftover := allocateGeneral(generalAvailable, generalReserved, rem)
			alloc.General.addSplit(taken)
			rem = leftover
		case poolImage:
			avail := account.ImageAvailableMicrocredits
			res := account.ImageReservedMicrocredits
			if avail <= 0 || res < 0 || res == math.MaxInt64 {
				continue
			}
			maxRoom := int64(math.MaxInt64) - res
			take := min(rem, min(avail, maxRoom))
			if take <= 0 {
				continue
			}
			alloc.Image += take
			rem -= take
		case poolVideo:
			avail := account.VideoAvailableMicrocredits
			res := account.VideoReservedMicrocredits
			if avail <= 0 || res < 0 || res == math.MaxInt64 {
				continue
			}
			maxRoom := int64(math.MaxInt64) - res
			take := min(rem, min(avail, maxRoom))
			if take <= 0 {
				continue
			}
			alloc.Video += take
			rem -= take
		}
	}
	return alloc, rem
}

func reserveAccountForOrder(tx *gorm.DB, order *model.BillingOrder) (model.CreditAccount, poolAllocation, error) {
	var account model.CreditAccount
	if err := billingAccountQuery(tx, *order).Clauses(clause.Locking{Strength: "UPDATE"}).First(&account).Error; err != nil {
		return account, poolAllocation{}, err
	}
	alloc, rem := allocateFromPools(account, billingPoolOrder(*order), order.AmountMicrocredits)
	if rem > 0 {
		totalAllPools := max(account.AvailableMicrocredits, int64(0)) + max(account.ImageAvailableMicrocredits, int64(0)) + max(account.VideoAvailableMicrocredits, int64(0))
		if order.TeamID == "" && totalAllPools >= order.AmountMicrocredits && (account.ImageAvailableMicrocredits > 0 || account.VideoAvailableMicrocredits > 0) {
			return account, poolAllocation{}, &InsufficientPoolCreditsError{
				Capability:       strings.ToLower(strings.TrimSpace(order.Capability)),
				GeneralAvailable: account.AvailableMicrocredits,
				ImageAvailable:   account.ImageAvailableMicrocredits,
				VideoAvailable:   account.VideoAvailableMicrocredits,
			}
		}
		return account, poolAllocation{}, ErrInsufficientCredits
	}
	updatedAccount, err := applyAccountPoolDeltas(tx, *order, negateAllocation(alloc), alloc, true, false)
	if errors.Is(err, ErrBillingStateConflict) {
		return updatedAccount, poolAllocation{}, ErrInsufficientCredits
	}
	if err != nil {
		return updatedAccount, poolAllocation{}, err
	}
	order.GiftReservedMicrocredits = alloc.General.Gift
	order.TopupReservedMicrocredits = alloc.General.Topup
	order.LegacyReservedMicrocredits = alloc.General.Legacy
	order.ImageReservedMicrocredits = alloc.Image
	order.VideoReservedMicrocredits = alloc.Video
	return updatedAccount, alloc, nil
}

func adjustOrderReservation(tx *gorm.DB, order model.BillingOrder, oldReserved, newReserved int64) (model.CreditAccount, poolAllocation, poolAllocation, error) {
	delta := newReserved - oldReserved
	var account model.CreditAccount
	if err := billingAccountQuery(tx, order).Clauses(clause.Locking{Strength: "UPDATE"}).First(&account).Error; err != nil {
		return account, poolAllocation{}, poolAllocation{}, err
	}
	currentRes := orderReservedAllocation(order, oldReserved)
	if delta == 0 {
		return account, poolAllocation{}, currentRes, nil
	}
	pools := billingPoolOrder(order)
	if delta > 0 {
		taken, rem := allocateFromPools(account, pools, delta)
		if rem > 0 {
			return account, poolAllocation{}, currentRes, ErrInsufficientCredits
		}
		updatedAccount, err := applyAccountPoolDeltas(tx, order, negateAllocation(taken), taken, true, false)
		if errors.Is(err, ErrBillingStateConflict) {
			return updatedAccount, poolAllocation{}, currentRes, ErrInsufficientCredits
		}
		if err != nil {
			return updatedAccount, poolAllocation{}, currentRes, err
		}
		return updatedAccount, taken, currentRes.plus(taken), nil
	}
	release := -delta
	var relAlloc poolAllocation
	rem := release
	for index := len(pools) - 1; index >= 0; index-- {
		if rem <= 0 {
			break
		}
		switch pools[index] {
		case poolGeneral:
			released, leftover := releaseGeneralSplit(currentRes.General, rem)
			relAlloc.General.addSplit(released)
			rem = leftover
		case poolImage:
			giveBack := min(rem, currentRes.Image)
			if giveBack <= 0 {
				continue
			}
			relAlloc.Image += giveBack
			rem -= giveBack
		case poolVideo:
			giveBack := min(rem, currentRes.Video)
			if giveBack <= 0 {
				continue
			}
			relAlloc.Video += giveBack
			rem -= giveBack
		}
	}
	if rem > 0 {
		return account, poolAllocation{}, currentRes, errors.New("reserved credit balance is inconsistent")
	}
	updatedAccount, err := applyAccountPoolDeltas(tx, order, relAlloc, negateAllocation(relAlloc), false, true)
	if errors.Is(err, ErrBillingStateConflict) {
		return updatedAccount, poolAllocation{}, currentRes, errors.New("reserved credit balance is inconsistent")
	}
	if err != nil {
		return updatedAccount, poolAllocation{}, currentRes, err
	}
	return updatedAccount, negateAllocation(relAlloc), currentRes.minus(relAlloc), nil
}

type poolSettlementResult struct {
	Account        model.CreditAccount
	OrderReserved  poolAllocation
	Actual         poolAllocation
	Refund         poolAllocation
	Supplement     poolAllocation
	TotalRefund    int64
	TotalSupplemnt int64
}

func settleOrderPools(tx *gorm.DB, order model.BillingOrder, reservedTotal int64, actualTotal int64, allowOverdraft bool, inconsistentErrMsg string, insufficientSupplementMsg string) (poolSettlementResult, error) {
	var result poolSettlementResult
	var account model.CreditAccount
	if err := billingAccountQuery(tx, order).Clauses(clause.Locking{Strength: "UPDATE"}).First(&account).Error; err != nil {
		return result, err
	}
	orderRes := orderReservedAllocation(order, reservedTotal)
	result.OrderReserved = orderRes
	pools := billingPoolOrder(order)
	remActual := actualTotal
	var actualAlloc poolAllocation
	for _, p := range pools {
		if remActual <= 0 {
			break
		}
		switch p {
		case poolGeneral:
			taken, leftover := consumeGeneralSplit(orderRes.General, remActual)
			actualAlloc.General.addSplit(taken)
			remActual = leftover
		case poolImage:
			if orderRes.Image <= 0 {
				continue
			}
			used := min(remActual, orderRes.Image)
			actualAlloc.Image += used
			remActual -= used
		case poolVideo:
			if orderRes.Video <= 0 {
				continue
			}
			used := min(remActual, orderRes.Video)
			actualAlloc.Video += used
			remActual -= used
		}
	}
	refundAlloc := poolAllocation{
		General: orderRes.General.minus(actualAlloc.General),
		Image:   orderRes.Image - actualAlloc.Image,
		Video:   orderRes.Video - actualAlloc.Video,
	}
	var supplementAlloc poolAllocation
	if remActual > 0 {
		takenExtra, leftover := allocateFromPools(account, pools, remActual)
		supplementAlloc = takenExtra
		actualAlloc.General.addSplit(takenExtra.General)
		actualAlloc.Image += takenExtra.Image
		actualAlloc.Video += takenExtra.Video
		if leftover > 0 {
			if !allowOverdraft {
				return result, fmt.Errorf("%w: %s", errPoolSupplementInsufficient, insufficientSupplementMsg)
			}
			// Token 后置补差允许通用余额记账透支，但绝不透支专用券池；透支记入 legacy 残差。
			supplementAlloc.General.Legacy += leftover
			actualAlloc.General.Legacy += leftover
		}
	}
	availDelta := poolAllocation{
		General: refundAlloc.General.minus(supplementAlloc.General),
		Image:   refundAlloc.Image - supplementAlloc.Image,
		Video:   refundAlloc.Video - supplementAlloc.Video,
	}
	resDelta := negateAllocation(orderRes)
	updatedAccount, err := applyAccountPoolDeltas(tx, order, availDelta, resDelta, false, true)
	if errors.Is(err, ErrBillingStateConflict) {
		return result, fmt.Errorf("%w: %s", errPoolReservedInconsistent, inconsistentErrMsg)
	}
	if err != nil {
		return result, err
	}
	result.Account = updatedAccount
	result.Actual = actualAlloc
	result.Refund = refundAlloc
	result.Supplement = supplementAlloc
	result.TotalRefund = refundAlloc.total()
	result.TotalSupplemnt = supplementAlloc.total()
	return result, nil
}

func refundReservedOrderPools(tx *gorm.DB, order model.BillingOrder) (model.CreditAccount, poolAllocation, error) {
	var account model.CreditAccount
	if err := billingAccountQuery(tx, order).Clauses(clause.Locking{Strength: "UPDATE"}).First(&account).Error; err != nil {
		return account, poolAllocation{}, err
	}
	orderRes := orderReservedAllocation(order, 0)
	updatedAccount, err := applyAccountPoolDeltas(tx, order, orderRes, negateAllocation(orderRes), false, true)
	if errors.Is(err, ErrBillingStateConflict) {
		return updatedAccount, poolAllocation{}, errors.New("reserved credit balance is inconsistent")
	}
	return updatedAccount, orderRes, err
}

func chargeRestoredOrderPools(tx *gorm.DB, order model.BillingOrder, actualTotal int64) (model.CreditAccount, poolAllocation, error) {
	var account model.CreditAccount
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&account, "user_id = ?", order.UserID).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return account, poolAllocation{}, errors.New("credit account does not exist")
		}
		return account, poolAllocation{}, err
	}
	taken, rem := allocateFromPools(account, billingPoolOrder(order), actualTotal)
	if rem > 0 {
		// 恢复扣款时若可用不足，剩余额从通用余额记账扣减，绝不让专享池变负；透支记入 legacy 残差。
		taken.General.Legacy += rem
	}
	updatedAccount, err := applyAccountPoolDeltas(tx, order, negateAllocation(taken), poolAllocation{}, false, false)
	if errors.Is(err, ErrBillingStateConflict) {
		return updatedAccount, poolAllocation{}, errors.New("credit account does not exist")
	}
	return updatedAccount, taken, err
}
