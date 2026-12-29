// Package ctxkey 定义用于 context.Value 的类型安全 key
package ctxkey

// Key 定义 context key 的类型，避免使用内置 string 类型（staticcheck SA1029）
type Key string

const (
	RequestID       Key = "ctx_request_id"
	ClientRequestID Key = "ctx_client_request_id"
	Model           Key = "ctx_model"
	Platform        Key = "ctx_platform"
	AccountID       Key = "ctx_account_id"
	Group           Key = "ctx_group"
	UserID          Key = "ctx_user_id"
)
