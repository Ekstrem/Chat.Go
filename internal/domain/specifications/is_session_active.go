package specifications

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
)

// IsSessionActive — спецификация: операции возможны только на активной (не новой) сессии.
type IsSessionActive struct{}

func NewIsSessionActive() *IsSessionActive {
	return &IsSessionActive{}
}

func (s *IsSessionActive) IsSatisfiedBy(data *result.OperationData) bool {
	return data.Aggregate.Version() > 0
}

func (s *IsSessionActive) Reason() string {
	return "Операция невозможна: сессия не активна (агрегат не создан)"
}

func (s *IsSessionActive) DomainResult() result.DomainOperationResult {
	return result.Exception
}
