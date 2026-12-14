package gogram

import (
	"net/url"
	"testing"
	"time"
)

const testToken = "123456:TESTTOKEN"

func TestValidateWebAppInitData(t *testing.T) {
	initData := "auth_date=1700000000&query_id=AAH&user=%7B%22id%22%3A123%7D&hash=205b015947c930fbfd08a5099b9dcebe72a31c0a3b1d69a1c85a0a9b55577b95"
	if err := ValidateWebAppInitData(initData, testToken, 0); err != nil {
		t.Fatalf("valid init data rejected: %v", err)
	}
	if err := ValidateWebAppInitData(initData, "999:OTHER", 0); err == nil {
		t.Fatal("wrong token accepted")
	}
	tampered := "auth_date=1700000000&query_id=AAH&user=%7B%22id%22%3A999%7D&hash=205b015947c930fbfd08a5099b9dcebe72a31c0a3b1d69a1c85a0a9b55577b95"
	if err := ValidateWebAppInitData(tampered, testToken, 0); err == nil {
		t.Fatal("tampered data accepted")
	}
	if err := ValidateWebAppInitData(initData, testToken, time.Hour); err == nil {
		t.Fatal("old init data accepted")
	}
	if err := ValidateWebAppInitData("auth_date=1700000000", testToken, 0); err == nil {
		t.Fatal("missing hash accepted")
	}
}

func TestValidateLoginQuery(t *testing.T) {
	raw := "id=1&first_name=Test&auth_date=1700000000&hash=faab36309f969b66c5c73ac80ca556fef56624276a9ddba358cb84999003ecd4"
	q, err := url.ParseQuery(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateLoginQuery(q, testToken); err != nil {
		t.Fatalf("valid login query rejected: %v", err)
	}
	q.Set("first_name", "Other")
	if err := ValidateLoginQuery(q, testToken); err == nil {
		t.Fatal("tampered login query accepted")
	}
}
