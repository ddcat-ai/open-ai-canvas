package model

import "encoding/hex"

// PromotionCompanyKey keeps company subjects distinct from personal user IDs in the existing 36-byte binding and summary keys.
func PromotionCompanyKey(companyID string) string {
	if len(companyID) != 32 {
		return ""
	}
	if _, err := hex.DecodeString(companyID); err != nil {
		return ""
	}
	return "co:" + companyID
}
