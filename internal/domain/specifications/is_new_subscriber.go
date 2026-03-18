package specifications

import (
	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
)

// IsNewSubscriberRequest — спецификация: SubscriberRequestQuestion допустим только для нового агрегата.
type IsNewSubscriberRequest struct{}

func NewIsNewSubscriberRequest() *IsNewSubscriberRequest {
	return &IsNewSubscriberRequest{}
}

func (s *IsNewSubscriberRequest) IsSatisfiedBy(data *result.OperationData) bool {
	return data.Aggregate.Version() == 0
}

func (s *IsNewSubscriberRequest) Reason() string {
	return "SubscriberRequestQuestion допустим только для нового агрегата (версия 0)"
}

func (s *IsNewSubscriberRequest) DomainResult() result.DomainOperationResult {
	return result.Exception
}
