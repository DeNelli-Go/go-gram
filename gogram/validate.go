package gogram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

var ErrBadSignature = errors.New("gogram: signature does not match")

func dataCheckString(values url.Values) string {
	keys := make([]string, 0, len(values))
	for k := range values {
		if k == "hash" {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	lines := make([]string, 0, len(keys))
	for _, k := range keys {
		lines = append(lines, k+"="+values.Get(k))
	}
	return strings.Join(lines, "\n")
}

func hmacSHA256(key, data []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(data)
	return m.Sum(nil)
}

// ValidateWebAppInitData checks the initData a Web App receives from Telegram.
// maxAge above zero also rejects data older than that.
func ValidateWebAppInitData(initData, botToken string, maxAge time.Duration) error {
	values, err := url.ParseQuery(initData)
	if err != nil {
		return err
	}
	got := values.Get("hash")
	if got == "" {
		return ErrBadSignature
	}
	secret := hmacSHA256([]byte("WebAppData"), []byte(botToken))
	want := hex.EncodeToString(hmacSHA256(secret, []byte(dataCheckString(values))))
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(got))) {
		return ErrBadSignature
	}
	if maxAge > 0 {
		authDate, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
		if err != nil {
			return errors.New("gogram: init data has no auth_date")
		}
		if time.Since(time.Unix(authDate, 0)) > maxAge {
			return errors.New("gogram: init data is too old")
		}
	}
	return nil
}

// ValidateLoginQuery checks the query string of the Telegram login widget.
func ValidateLoginQuery(query url.Values, botToken string) error {
	got := query.Get("hash")
	if got == "" {
		return ErrBadSignature
	}
	sum := sha256.Sum256([]byte(botToken))
	want := hex.EncodeToString(hmacSHA256(sum[:], []byte(dataCheckString(query))))
	if !hmac.Equal([]byte(want), []byte(strings.ToLower(got))) {
		return ErrBadSignature
	}
	return nil
}
