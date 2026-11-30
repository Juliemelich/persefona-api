package domain

type Response[T any] struct {
	Data T `json:"data"`
} // @name Response

type ErrorResponse struct {
	Message string `json:"message"`
} // @name ErrorResponse

type ValidationErrorResponse struct {
	Message string            `json:"message"`
	Errors  []ValidationError `json:"errors"`
} // @name ValidationErrorResponse

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
} // @name ValidationError

type SuccessResponse struct {
	Message string `json:"message"`
}

// StaffMember is the public representation of an authenticated staff account.
type StaffMember struct {
	ID       int    `json:"id"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
}

// Session describes the lifetime of the cookies issued on login and refresh.
// The tokens themselves are only ever delivered as HttpOnly cookies.
type Session struct {
	Staff            StaffMember `json:"staff"`
	AccessExpiresIn  float64     `json:"access_expires_in"`
	RefreshExpiresIn float64     `json:"refresh_expires_in"`
}
