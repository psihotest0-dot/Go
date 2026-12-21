package webfetch

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestValidateFetchURL(t *testing.T) {
	good := []string{
		"https://example.com",
		"http://example.com/path?a=b#c",
		"https://sub.domain.example.co.uk/x",
		"https://example.com:8443/",
		"HTTPS://EXAMPLE.COM/",
		"https://8.8.8.8/",
		"https://[2001:4860:4860::8888]/",
		"https://xn--e1afmkfd.xn--p1ai/",
		"  https://example.com/trimmed  ",
	}
	for _, u := range good {
		_, err := ValidateURL(u)
		assert.NoError(t, err, u)
	}

	bad := []string{
		"", "example.com", "//example.com", "https://",
		"http://localhost", "http://LOCALHOST:3000", "http://app.localhost/", "http://foo.local/",
		"http://printer.lan/", "http://db.internal/", "http://router.home.arpa/",
		"http://intranet/", "http://127.0.0.1/", "http://127.1/", "http://0x7f.1/", "http://2130706433/",
		"http://0.0.0.0/", "http://10.1.2.3/", "http://172.16.0.1/", "http://192.168.1.1/",
		"http://169.254.169.254/latest/meta-data", "http://[::1]/", "http://[fe80::1]/", "http://[fc00::1]/",
		"http://[::ffff:127.0.0.1]/", "http://224.0.0.1/",
		"https://user@example.com/", "ftp://example.com/", "gopher://example.com/", "data:text/plain,hi",
	}
	for _, u := range bad {
		_, err := ValidateURL(u)
		assert.Error(t, err, u)
	}
}
