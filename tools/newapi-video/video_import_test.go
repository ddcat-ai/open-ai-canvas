package controller

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/jsplugin"
	_ "github.com/QuantumNous/new-api/plugins"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestVideoImportPublish(t *testing.T) {
	db := setupModelListControllerTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.SystemTask{}))
	upstream := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		switch request.URL.Path {
		case "/api/pricing":
			require.Empty(t, request.Header.Get("Authorization"))
			response.Write([]byte(`{"success":true,"data":[{"model_name":"deal","supported_endpoint_types":["video"],"billing_expr":"tier(\"base\", 3)"},{"model_name":"chat","supported_endpoint_types":["openai"]}]}`))
		case "/v1/models":
			require.Equal(t, "Bearer fixture", request.Header.Get("Authorization"))
			response.Write([]byte(`{"data":[{"id":"deal"},{"id":"chat"}]}`))
		default:
			http.NotFound(response, request)
		}
	}))
	defer upstream.Close()
	videoSources["fixture"] = videoSource{upstream.URL, "video"}
	defer delete(videoSources, "fixture")
	setting := `{"task_plugin_key":"yingce-video"}`
	channel := model.Channel{Type: 61, Key: "fixture", Name: "video fixture", Group: "default", Status: 1, BaseURL: &upstream.URL, Setting: &setting, Models: videoRouter}
	require.NoError(t, db.Create(&channel).Error)
	engine := gin.New()
	engine.GET("/:id", VideoImport)
	engine.POST("/:id", VideoImport)
	call := func(method string, payload any) struct {
		Success bool
		Message string
		Data    struct {
			Revision string
			Rows     []videoCatalogRow
			Saved    []videoRow
		}
	} {
		raw, err := common.Marshal(payload)
		require.NoError(t, err)
		response := httptest.NewRecorder()
		request := httptest.NewRequest(method, "/"+strconv.Itoa(channel.Id), bytes.NewReader(raw))
		request.Header.Set("Content-Type", "application/json")
		engine.ServeHTTP(response, request)
		var result struct {
			Success bool
			Message string
			Data    struct {
				Revision string
				Rows     []videoCatalogRow
				Saved    []videoRow
			}
		}
		require.NoError(t, common.Unmarshal(response.Body.Bytes(), &result))
		return result
	}
	preview := call("GET", nil)
	require.True(t, preview.Success, preview.Message)
	require.Len(t, preview.Data.Rows, 1)
	row := videoRow{ID: "deal", Alias: "yx-film", Unit: "task", Prices: map[string]float64{"base": 3.9}}
	metadata := map[string]videoMetadata{"deal": {Icon: "Jimeng.Color", Description: "测试描述"}}
	selection := gin.H{"revision": preview.Data.Revision, "rows": []videoRow{row}, "metadata": metadata}
	published := call("POST", selection)
	require.True(t, published.Success, published.Message)
	served, declared, found := model.ResolveTaskPluginModel(jsplugin.DefaultRegistry.Generation(), row.Alias, []string{videoRouter})
	require.True(t, found)
	require.Equal(t, row.Alias, served)
	require.Equal(t, videoRouter, declared)
	var abilities []model.Ability
	require.NoError(t, db.Where("channel_id = ?", channel.Id).Find(&abilities).Error)
	require.Len(t, abilities, 1)
	require.Equal(t, row.Alias, abilities[0].Model)
	require.False(t, call("POST", selection).Success)
	refreshed := call("GET", nil)
	require.Equal(t, []videoRow{row}, refreshed.Data.Saved)
	row.Alias = "renamed-film"
	row.Prices["base"] = 2.75
	updated := call("POST", gin.H{"revision": refreshed.Data.Revision, "rows": []videoRow{row}, "metadata": metadata})
	require.True(t, updated.Success, updated.Message)
	require.Equal(t, []videoRow{row}, call("GET", nil).Data.Saved)
	model.InvalidatePricingCache()
	prices := model.GetPricing()
	require.Len(t, prices, 1)
	require.Equal(t, `tier("base", u("video_count") * 2.75)`, prices[0].BillingExpr)
	require.Equal(t, "Jimeng.Color", prices[0].Icon)
	require.Equal(t, "测试描述", prices[0].Description)
	recorder := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/v1/models", nil)
	common.SetContextKey(ctx, constant.ContextKeyTokenGroup, "default")
	ListModels(ctx, constant.ChannelTypeOpenAI)
	listed := decodeListModelsPayload(t, recorder)
	require.Len(t, listed.Data, 1)
	require.Equal(t, row.Alias, listed.Data[0].Id)
}

func TestVideoImportSelection(t *testing.T) {
	offer := videoTariff("shared", `u("resolution") == "480p" ? tier("480p", u("seconds") * 0.32) : tier("720p", u("seconds") * 0.55)`)
	require.Equal(t, "second", offer.Unit)
	require.Equal(t, map[string]float64{"480p": 0.32, "720p": 0.55}, offer.Costs)
	other := videoRow{ID: "old", Alias: "keep", Unit: "task", Prices: map[string]float64{"base": 0.1}}
	update := videoRow{ID: "shared", Alias: "yx-video", Unit: "second", Prices: map[string]float64{"480p": 0.4, "720p": 0.7}}
	apply := func(saved []videoRow, row videoRow) ([]videoRow, error) {
		return mergeVideoRows(saved, []videoRow{row}, []videoCatalogRow{offer}, map[string]bool{"bobby-video": true})
	}
	first, err := apply([]videoRow{other}, update)
	require.NoError(t, err)
	repeat, err := apply(first, update)
	require.NoError(t, err)
	require.Equal(t, first, repeat)
	update.Alias = "custom"
	renamed, err := apply(first, update)
	require.NoError(t, err)
	require.Equal(t, []videoRow{other, update}, renamed)
	update.Alias = "BOBBY-video"
	_, err = apply(first, update)
	require.Error(t, err)
	update.Alias = "keep"
	_, err = apply(first, update)
	require.Error(t, err)
	update.Alias = "custom"
	delete(update.Prices, "480p")
	_, err = apply(first, update)
	require.Error(t, err)
	require.NotEmpty(t, videoTariff("future", `fixed(20)`).Issue)
	require.Equal(t, map[string]float64{"720p": 6}, videoTariff("db", `u("resolution") == "480p" ? tier("480p", 0) : tier("720p", 6)`).Costs)
}

func TestVideoImportPublicCatalog(t *testing.T) {
	if os.Getenv("VIDEO_IMPORT_LIVE") != "1" {
		t.Skip("opt in to public catalog requests")
	}
	for name, source := range videoSources {
		t.Run(name, func(t *testing.T) {
			rows, err := videoCatalog(context.Background(), source, nil)
			require.NoError(t, err)
			require.NotEmpty(t, rows)
			for _, row := range rows {
				require.Empty(t, row.Issue, row.ID)
			}
			t.Logf("%d video models", len(rows))
		})
	}
}
