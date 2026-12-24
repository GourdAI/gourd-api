//go:build unit

package service

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestJoycodeFallbackPricingCoversCatalog 守卫用例：JoyCode 目录 5 个
// chatApiModel（"-agent" 后缀命名线）必须都能在计费兜底价卡链上解析出价格，
// 否则会被「未定价即拒绝」闸门整批拦截、/v1/models 与模型广场不展示。
// 对照 TestTraeFallbackPricingCoversCatalog / TestQoderFallbackPricingCoversCatalog。
func TestJoycodeFallbackPricingCoversCatalog(t *testing.T) {
	t.Parallel()
	svc := newTestBillingService()

	for _, id := range DefaultJoycodeModelIDs() {
		pricing := svc.getFallbackPricing(id)
		require.NotNilf(t, pricing, "JoyCode 目录型号 %s 必须有 fallback 价卡（否则被定价闸门整批剔除）", id)
		require.Greaterf(t, pricing.InputPricePerToken, 0.0, "%s input 价必须 > 0", id)
		require.Greaterf(t, pricing.OutputPricePerToken, 0.0, "%s output 价必须 > 0", id)
	}
}

// TestJoycodePricingGatePassesWholeCatalog 闸门口径：目录全部放行。断言用
// gate.HasPricing（与准入中间件/广场/列表同一判定源），而不只是 getFallbackPricing。
func TestJoycodePricingGatePassesWholeCatalog(t *testing.T) {
	t.Parallel()
	gate := newGateForTest(t, true)
	require.True(t, gate.Enabled())

	group := &Group{ID: 88, Platform: PlatformJoycode}
	for _, id := range DefaultJoycodeModelIDs() {
		require.Truef(t, gate.HasPricing(context.Background(), id, group),
			"JoyCode 目录型号 %s 必须通过定价闸门", id)
	}
}

// TestJoycodePricingAliasClosedSet 闭集纪律：目录外型号不得被猜测计价
// （fail-closed），未知 "-agent" 名维持无价语义。
func TestJoycodePricingAliasClosedSet(t *testing.T) {
	t.Parallel()

	key, ok := normalizeJoycodeModelPricingKey("GLM-5.3-agent")
	require.True(t, ok)
	require.Equal(t, "glm-5.3", key)

	_, ok = normalizeJoycodeModelPricingKey("GLM-9.9-agent")
	require.False(t, ok)

	svc := newTestBillingService()
	require.Nil(t, svc.getFallbackPricing("GLM-9.9-agent"))
}
