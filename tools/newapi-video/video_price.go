package billing_setting

func init() {
	builtinBillingExpr["yingce-video-router"] = `tier("video", u("sale"))`
}
