package application

// IsSuccessful возвращает true если операция успешна.
func (r ChatOperationResult) IsSuccessful() bool {
	return r.IsSuccess
}
