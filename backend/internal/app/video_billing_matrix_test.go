package app

import (
	"strings"
	"testing"

	"yingce/backend/internal/model"
)

// 经过真实选路和下单，再用单独的账户核对结算与重试。预期值独立于计费实现。
func TestUnifiedVideoBillingMatrix(t *testing.T) {
	modes := []string{"fixed_request", "per_second", "token"}
	for _, sale := range modes {
		for _, cost := range modes {
			for _, ref := range []bool{false, true} {
				name := sale + "/" + cost + "/plain"
				if ref {
					name = sale + "/" + cost + "/reference"
				}
				t.Run(name, func(t *testing.T) {
					s, db, logical, route := newUnifiedVideoFixture(t)
					probes := setupUnifiedVideoReference(t, db, "10.000")
					if err := db.Model(&logical).Updates(map[string]any{"billing_mode": sale, "unit_price_microcredits": 90}).Error; err != nil {
						t.Fatal(err)
					}
					if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", route.ChannelModelID).Updates(map[string]any{
						"billing_mode": cost, "cost_configured": true, "cost_reference_video_unit_price_microcredits": 30, "cost_unit_price_microcredits": 60,
						"cost_reference_video_output_token_price_microcredits": 12_000_000, "cost_output_token_price_microcredits": 6_000_000,
					}).Error; err != nil {
						t.Fatal(err)
					}
					intent := ModelRequestIntent{Capability: "video"}
					raw := map[string]any{"mode": "video", "config": map[string]any{}}
					if ref {
						intent.Inputs = map[string]int{"video": 1}
						intent.ReferenceVideoDurationsMs = []int64{10000}
						// 虚报 1 秒，服务端实际探测为 10 秒。
						raw["referenceVideos"] = []any{map[string]any{"storageKey": "resource:ref", "mimeType": "video/mp4", "durationMs": 1000}}
					}
					quote, err := s.QuoteLogicalModel("quote-user", logical.ID, intent)
					if err != nil {
						t.Fatal(err)
					}
					_, input, err := s.resolveTaskModelSelection("quote-user", raw, logical.ID, "canvas_video", "", true)
					if err != nil {
						t.Fatal(err)
					}
					task := model.Task{ID: "task", Type: "canvas_video", UserID: "quote-user", LogicalModelID: logical.ID, LogicalModelRevisionID: logical.ActiveRevisionID, RouteID: route.ID, ChannelModelID: route.ChannelModelID}
					order, err := s.taskBillingOrder(task.UserID, &task, input)
					if err != nil {
						t.Fatal(err)
					}
					wantProbes := 0
					if ref && (sale == "token" || cost != "fixed_request") {
						wantProbes = 1
					}
					probes(wantProbes)
					assertVideoQuoteHasNoFinancialWrites(t, db)
					reservedTokens, formulaInput := int64(52842), int64(0)
					if ref {
						reservedTokens, formulaInput = 158525, 96075
					}
					reserved := map[string]int64{"fixed_request": 90, "per_second": 450, "token": reservedTokens * 16}[sale]
					if order.AmountMicrocredits != reserved || order.ReservedAmountMicrocredits != reserved || quote.AmountMicrocredits != reserved || quote.Quantity != order.Quantity {
						t.Fatalf("quote=%d quantity=%d reserve=%d quantity=%d want=%d", quote.AmountMicrocredits, quote.Quantity, order.ReservedAmountMicrocredits, order.Quantity, reserved)
					}
					if cost == "token" && (order.CostVideoInputFormulaTokens != formulaInput || order.CostVideoFormulaTokens != formulaInput+48038) {
						t.Errorf("cost formula input=%d total=%d", order.CostVideoInputFormulaTokens, order.CostVideoFormulaTokens)
					}
					if ref && cost == "per_second" && order.CostVideoInputSeconds != 10 {
						t.Errorf("cost seconds=%d", order.CostVideoInputSeconds)
					}
					if sale == "fixed_request" && (order.Quantity != 1 || order.ReferenceVideoBilled) {
						t.Fatal("fixed sale changed")
					}
					task.ResultJSON = `{"usage":{"output_video_duration":3.2}}`
					for _, receipt := range []bool{true, false} {
						if !receipt && sale != "token" && cost != "token" {
							continue
						}
						inputTokens, outputTokens, secondsCost := int64(0), int64(20000), int64(5*60)
						usage := `{"output_video_tokens":20000}`
						if ref {
							inputTokens, secondsCost = 40000, 10*30+4*60
							usage = `{"input_video_tokens":40000,"output_video_tokens":20000}`
						}
						if !receipt {
							usage = ""
							inputTokens, outputTokens = formulaInput, 48038
						}
						charge := map[string]int64{"fixed_request": 90, "per_second": 450, "token": (inputTokens + outputTokens) * 16}[sale]
						expense := map[string]int64{"fixed_request": 60, "per_second": secondsCost, "token": inputTokens*12 + outputTokens*6}[cost]
						checkVideoSettlementPaths(t, *order, task, usage, charge, expense)
					}
				})
			}
		}
	}
}

func checkVideoSettlementPaths(t *testing.T, o model.BillingOrder, task model.Task, usage string, charge, expense int64) {
	t.Helper()
	task.BillingOrderID, task.Status = o.ID, model.TaskStatusSucceeded
	for _, status := range []model.BillingStatus{model.BillingStatusRunning, model.BillingStatusUncertain, model.BillingStatusRefunded} {
		name := string(status)
		if usage == "" {
			name += "/no-receipt"
		}
		t.Run(name, func(t *testing.T) {
			o.Status = status
			s, db := videoSettlementFixture(t, o)
			if err := db.Create(&task).Error; err != nil {
				t.Fatal(err)
			}
			if usage != "" {
				log := model.ApiCallLog{ID: "log", BillingOrderID: o.ID, UserID: o.UserID, Capability: "video", Billable: true, Status: model.ApiCallStatusSucceeded}
				s.EnrichAPICallLog(&log, []byte(`{"status":"succeeded","usage":`+usage+`}`))
				if err := db.Create(&log).Error; err != nil {
					t.Fatal(err)
				}
			}
			var err error
			switch status {
			case model.BillingStatusUncertain:
				_, err = s.resolveBillingOrder(&model.User{ID: "admin"}, o.ID, "settle", "核对视频")
			case model.BillingStatusRefunded:
				err = s.settleRecoveredBilling(&task, "provider")
			default:
				var handled bool
				handled, err = s.settleVideoProcessingBilling(task, "provider")
				if !handled && err == nil {
					err = s.SettleBilling(o.ID, "provider")
				}
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := s.settleRecoveredBilling(&task, "provider"); err != nil {
				t.Fatal(err)
			}
			got, err := s.repo.BillingOrder(o.ID)
			if err != nil {
				t.Fatal(err)
			}
			var account model.CreditAccount
			if err := db.First(&account).Error; err != nil {
				t.Fatal(err)
			}
			if got.Status != model.BillingStatusSettled || got.ActualAmountMicrocredits != charge || account.AvailableMicrocredits != 20_000_000-charge || account.ReservedMicrocredits != 0 {
				t.Fatalf("state=%s charge=%d want=%d available=%d reserved=%d", got.Status, got.ActualAmountMicrocredits, charge, account.AvailableMicrocredits, account.ReservedMicrocredits)
			}
			c, err := billingCreditCost(*got)
			if err != nil || c == nil {
				t.Fatalf("missing cost: %v", err)
			}
			var totals AnalyticsFinance
			totals.add(analyticsFinancialRecord{Revenue: got.ActualAmountMicrocredits, Cost: c})
			if *c != expense || totals.ProfitMicrocredits == nil || *totals.ProfitMicrocredits != charge-expense {
				t.Fatalf("cost=%d want=%d (quantity=%d source=%s) want profit=%d", *c, expense, got.CostQuantity, got.CostVideoUsageSource, charge-expense)
			}
		})
	}
}

func TestReferenceVideoChannelBillingMatrix(t *testing.T) {
	for _, mode := range []string{"fixed_request", "per_second", "token"} {
		for _, tc := range []struct {
			name               string
			enabled, ref, free bool
		}{
			{"disabled-plain", false, false, false},
			{"disabled-reference", false, true, false},
			{"enabled-plain", true, false, false},
			{"enabled-reference", true, true, false},
			{"free-input", true, true, true},
		} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				s, db, channel, item, _ := newVideoTokenQuoteFixture(t)
				probes := setupUnifiedVideoReference(t, db, "10.000")
				if err := db.Model(&item).Update("reference_video_billing", tc.enabled).Error; err != nil {
					t.Fatal(err)
				}
				inputRate, tokenRate := int64(54), int64(32)
				if tc.free {
					inputRate, tokenRate = 0, 0
				}
				if err := db.Model(&model.ChannelModelPriceTier{}).Where("channel_model_id = ?", item.ID).Updates(map[string]any{
					"billing_mode": mode, "unit_price_microcredits": 90, "reference_video_unit_price_microcredits": inputRate,
					"reference_video_output_token_price_microcredits": tokenRate * 1_000_000,
					"cost_configured": true, "cost_unit_price_microcredits": 60, "cost_reference_video_unit_price_microcredits": 30,
					"cost_reference_video_output_token_price_microcredits": 12_000_000, "cost_output_token_price_microcredits": 6_000_000,
				}).Error; err != nil {
					t.Fatal(err)
				}
				intent := ModelRequestIntent{Capability: "video", Options: map[string]any{"vquality": "720p", "size": "16:9", "videoSeconds": 5, "videoGenerateAudio": true}}
				if tc.ref {
					intent.Inputs = map[string]int{"video": 1}
					intent.ReferenceVideoDurationsMs = []int64{10000}
				}
				quote, err := s.QuoteChannelModel("quote-user", ChannelModelQuoteRequest{ChannelID: channel.ID, ModelKey: item.ModelKey, Intent: intent})
				if err != nil {
					t.Fatal(err)
				}
				input := quoteInput(intent, item.ModelKey)
				input["config"].(map[string]any)["channelId"] = channel.ID
				if tc.ref {
					input["referenceVideos"] = []any{map[string]any{"storageKey": "resource:ref", "mimeType": "video/mp4", "durationMs": 1000}}
				}
				resolved, err := s.resolveSystemChannelModelSelection(testGroupAccess(s), input, "canvas_video", "")
				if err != nil {
					t.Fatal(err)
				}
				task := model.Task{ID: "video-task", UserID: "quote-user", Type: "canvas_video", ResultJSON: `{"usage":{"output_video_duration":3.2}}`}
				order, err := s.taskBillingOrder(task.UserID, &task, resolved)
				if err != nil {
					t.Fatal(err)
				}
				var wantProbes int
				if tc.ref && mode != "fixed_request" {
					wantProbes = 1
				}
				probes(wantProbes)
				assertVideoQuoteHasNoFinancialWrites(t, db)
				billed := tc.enabled && tc.ref && mode != "fixed_request"
				if quote.Estimated != (mode == "token" || mode == "per_second" && billed) {
					t.Fatalf("mode=%s billed=%t estimated=%t", mode, billed, quote.Estimated)
				}
				if tc.ref && mode != "fixed_request" && (quote.ReferenceVideo == nil || quote.ReferenceVideo.InputFree != (billed && tc.free)) {
					t.Fatalf("unexpected free input flag: %+v, billed=%v free=%v", quote.ReferenceVideo, billed, tc.free)
				}
				reserve, charge, expense := int64(90), int64(90), int64(60)
				usage := `{"output_video_tokens":20000}`
				switch mode {
				case "per_second":
					reserve, charge, expense = 5*90, 5*90, 5*60
					if billed {
						reserve, charge = 5*90+10*inputRate, 4*90+10*inputRate
					}
					if tc.ref {
						expense = 4*60 + 10*30
					}
				case "token":
					reserve, charge, expense = 118800*16, 20000*16, 20000*6
					if tc.ref {
						usage = `{"input_video_tokens":40000,"output_video_tokens":20000}`
						expense += 40000 * 12
						if billed {
							reserve += 237600 * tokenRate
							charge += 40000 * tokenRate
						} else {
							// 关闭参考收费的售价只使用输出公式，成本仍用真实明细。
							charge = 108000 * 16
						}
					}
				}
				if quote.AmountMicrocredits != reserve || order.AmountMicrocredits != reserve || order.ReservedAmountMicrocredits != reserve || quote.Quantity != order.Quantity || order.ReferenceVideoBilled != billed {
					t.Fatalf("quote=%d quantity=%d reserved=%d quantity=%d billed=%t want=%d/%t", quote.AmountMicrocredits, quote.Quantity, order.ReservedAmountMicrocredits, order.Quantity, order.ReferenceVideoBilled, reserve, billed)
				}
				checkVideoSettlementPaths(t, *order, task, usage, charge, expense)
				if mode == "per_second" && billed {
					t.Run("longer-output", func(t *testing.T) {
						longer := task
						longer.ResultJSON = `{"usage":{"output_video_duration":6.2}}`
						checkVideoSettlementPaths(t, *order, longer, usage, 7*90+10*inputRate, 7*60+10*30)
					})
				}
				if mode == "token" {
					charge, expense = 108000*16, 108000*6
					if billed {
						charge += 216000 * tokenRate
					}
					if tc.ref {
						expense += 216000 * 12
					}
					checkVideoSettlementPaths(t, *order, task, "", charge, expense)
				}
			})
		}
	}
}

func TestVideoProxyBilling(t *testing.T) {
	const withRef = `{"model":"agnes-video-2.5","mode":"reference","seconds":"5","videos":[{"url":"https://cdn.example/api/resources/ref/file","durationMs":1,"storageKey":"resource:ref"}]}`
	const plain = `{"model":"agnes-video-2.5","seconds":"5","videos":[],"images":["https://cdn.example/frame.png"]}`
	for _, tc := range []struct {
		name, mode, body string
		enabled, cost    bool
		want             int64
	}{
		{"fixed", "fixed_request", withRef, true, true, 90},
		{"plain", "per_second", plain, true, true, 450},
		{"disabled", "per_second", withRef, false, false, 450},
		{"input", "per_second", withRef, true, false, 0},
		{"cost", "per_second", withRef, false, true, 0},
		{"invalid", "per_second", `{"videos":"invalid"}`, true, false, 0},
		{"nested", "per_second", `{"instances":[{"video":{"uri":"https://cdn.example/ref"}}]}`, true, false, 0},
		{"typed", "per_second", `{"input":{"media":[{"type":"reference_video","url":"https://cdn.example/v"}]}}`, true, false, 0},
		{"multi", "per_second", `{"referenceVideos":[{"durationMs":10},{"durationMs":1}]}`, true, false, 0},
		{"unknown", "per_second", "not-json", true, false, 0},
		{"tokens", "token", withRef, true, true, 0},
		{"async", "token", plain, false, false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, db, channel, item, _ := newVideoTokenQuoteFixture(t)
			if err := db.Model(&item).Updates(map[string]any{"protocol": model.ChannelInterfaceAgnesVideo, "reference_video_billing": tc.enabled}).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.ChannelModelPriceTier{}).Where("id = ?", "video-audio").Updates(map[string]any{
				"selector_json": "{}", "selector_key": "{}", "billing_mode": tc.mode, "unit_price_microcredits": 90, "reference_video_unit_price_microcredits": 54,
				"cost_configured": tc.cost, "cost_unit_price_microcredits": 60, "cost_reference_video_unit_price_microcredits": 30,
			}).Error; err != nil {
				t.Fatal(err)
			}
			order, err := s.ReserveProxyBillingWithBody("quote-user", channel.ID, item.ModelKey, "video", "test", "proxy", 5, []byte(tc.body))
			if tc.want == 0 {
				if err == nil || !strings.Contains(err.Error(), "视频生成任务") || order != nil {
					t.Fatalf("unsafe proxy order accepted or wrong error: %v", err)
				}
				assertVideoQuoteHasNoFinancialWrites(t, db)
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if order == nil || order.AmountMicrocredits != tc.want || order.ReferenceVideoBilled || order.ReferenceVideoCount != 0 {
				t.Fatalf("proxy order=%+v want %d", order, tc.want)
			}
		})
	}
}

func TestVideoProcessingMixedDuration(t *testing.T) {
	for _, mode := range []string{"fixed_request", "token", "per_second"} {
		t.Run(mode, func(t *testing.T) {
			order := model.BillingOrder{ID: "order", TaskID: "task", UserID: "user", Status: model.BillingStatusRunning, Capability: "video", BillingMode: mode,
				Quantity: 1, UnitPriceMicrocredits: 90, MultiplierBasisPoints: 10000, AmountMicrocredits: 90,
				BillingCostSnapshot: model.BillingCostSnapshot{CostBillingMode: "per_second", CostQuantity: 5, CostPricing: model.CreditCostPricing{Configured: true, UnitPriceMicrocredits: 60}}}
			charge := int64(90)
			if mode == "token" {
				order.OutputTokenPriceMicrocredits, order.VideoFormulaTokens, order.Quantity, order.AmountMicrocredits = 16_000_000, 48038, 52842, 52842*16
				charge = 20000 * 16
			} else if mode == "per_second" {
				order.Quantity, order.AmountMicrocredits, charge = 5, 450, 4*90
			}
			task := model.Task{ID: order.TaskID, UserID: order.UserID, BillingOrderID: order.ID, Type: "canvas_video", Status: model.TaskStatusSucceeded, InputJSON: `{"mode":"video","metadata":{"videoProcessing":true}}`, ResultJSON: `{"usage":{"outputDurationSeconds":3.2}}`}
			checkVideoSettlementPaths(t, order, task, `{"output_video_tokens":20000}`, charge, 4*60)
			s, _ := videoSettlementFixture(t, order)
			task.ResultJSON = "{}"
			if err := s.settleRecoveredBilling(&task, "provider"); err == nil || !strings.Contains(err.Error(), "输出时长") {
				t.Fatalf("missing duration accepted: %v", err)
			}
		})
	}
}
