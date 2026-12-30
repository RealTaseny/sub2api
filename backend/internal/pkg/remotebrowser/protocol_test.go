package remotebrowser

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteBrowserProtocol(t *testing.T) {
	secret := strings.Repeat("x", 32)
	require.True(t, ValidSecret(secret, secret))
	require.False(t, ValidSecret("", ""))
	require.False(t, ValidSecret("short", "short"))
	require.False(t, ValidSecret(secret, strings.Repeat("y", 32)))
	require.Equal(t, []byte{1, 0x12, 0x34, 0x56, 0x78, 0xff, 0xd8, 0xff}, EncodeFrame(0x12345678, []byte{0xff, 0xd8, 0xff}))
	require.Equal(t, Viewport{800, 1000}, (Viewport{0, 3000}).Clamp())
	require.Equal(t, Viewport{1600, 600}, (Viewport{3000, -1}).Clamp())
}

func TestRemoteBrowserSafeGeography(t *testing.T) {
	for country, zone := range map[string]string{"US": "America/Los_Angeles", "jp": "Asia/Tokyo", "SG": "Asia/Singapore", "GB": "Europe/London", "DE": "Europe/Berlin", "HK": "Asia/Hong_Kong", "TW": "Asia/Taipei", "": "UTC", "USA\r\nx-leak: bad": "UTC"} {
		geo := Geo(country)
		require.Equal(t, zone, geo.Timezone)
		require.True(t, strings.HasPrefix(geo.AcceptLanguage, geo.Locale))
		require.NotContains(t, geo.Locale, "\r")
	}
}
