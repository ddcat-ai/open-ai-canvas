package service

import "yingce/backend/internal/app"

// BillingAspect 是计费切面的稳定面（宿主只依赖接口，不依赖实现）。
type BillingAspect = app.BillingAspect
