package app

import "testing"

// TestNormalizeImagePriceQualityMatchesImageResolutionFromSize 证明价格档归一化与尺寸解析共用同一实现。
func TestNormalizeImagePriceQualityMatchesImageResolutionFromSize(t *testing.T) {
	for _, size := range []string{"1024x1024", "1536x1536", "2048x2048", "3840x2160", "bogus", "0x10", "10x0", "999999x999999"} {
		if got, want := normalizeImagePriceQuality("", size), imageResolutionFromSize(size); got != want {
			t.Fatalf("normalizeImagePriceQuality(%q) = %q, want %q", size, got, want)
		}
	}
}

// TestIsImageResolutionTierMatchesDeclaredTier 证明分辨率档位判定只有一套来源。
func TestIsImageResolutionTierMatchesDeclaredTier(t *testing.T) {
	for _, value := range []string{"1k", "1.5K", "2k", "4k", "8k", "", " auto "} {
		if got, want := isImageResolutionTier(value), declaredImageResolutionTier(value) != ""; got != want {
			t.Fatalf("isImageResolutionTier(%q) = %v, want %v", value, got, want)
		}
	}
}
