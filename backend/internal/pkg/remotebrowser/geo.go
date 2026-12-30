package remotebrowser

import "strings"

type Geography struct {
	Timezone       string
	Locale         string
	AcceptLanguage string
}

// Only use local, known locale values. The proxy probe is optional and its
// results must never supply arbitrary Chromium arguments or request headers.
func Geo(country string) Geography {
	switch strings.ToUpper(strings.TrimSpace(country)) {
	case "US":
		return Geography{"America/Los_Angeles", "en-US", "en-US,en;q=0.9"}
	case "GB":
		return Geography{"Europe/London", "en-GB", "en-GB,en;q=0.9"}
	case "JP":
		return Geography{"Asia/Tokyo", "ja-JP", "ja-JP,ja;q=0.9,en;q=0.8"}
	case "SG":
		return Geography{"Asia/Singapore", "en-SG", "en-SG,en;q=0.9"}
	case "DE":
		return Geography{"Europe/Berlin", "de-DE", "de-DE,de;q=0.9,en;q=0.8"}
	case "HK":
		return Geography{"Asia/Hong_Kong", "zh-HK", "zh-HK,zh;q=0.9,en;q=0.8"}
	case "TW":
		return Geography{"Asia/Taipei", "zh-TW", "zh-TW,zh;q=0.9,en;q=0.8"}
	case "KR":
		return Geography{"Asia/Seoul", "ko-KR", "ko-KR,ko;q=0.9,en;q=0.8"}
	case "CA":
		return Geography{"America/Toronto", "en-CA", "en-CA,en;q=0.9"}
	case "AU":
		return Geography{"Australia/Sydney", "en-AU", "en-AU,en;q=0.9"}
	case "FR":
		return Geography{"Europe/Paris", "fr-FR", "fr-FR,fr;q=0.9,en;q=0.8"}
	default:
		return Geography{"UTC", "en-US", "en-US,en;q=0.9"}
	}
}
