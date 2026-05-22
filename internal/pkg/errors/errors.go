package errors

type APIError struct {
	Code    string
	Message string
}

func (e APIError) Error() string {
	return e.Message
}

func New(code string, message string) APIError {
	return APIError{Code: code, Message: message}
}
