package service

import "net/http"

type HTTPUpstream interface {
	Do(req *http.Request, proxyURL string, accountID int64, accountConcurrency int) (*http.Response, error)
}
