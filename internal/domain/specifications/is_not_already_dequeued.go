package specifications

import (
	"encoding/json"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
)

// IsNotAlreadyDequeued — спецификация: OperatorDequeueRequest невозможен, если оператор уже назначен.
type IsNotAlreadyDequeued struct{}

func NewIsNotAlreadyDequeued() *IsNotAlreadyDequeued {
	return &IsNotAlreadyDequeued{}
}

func (s *IsNotAlreadyDequeued) IsSatisfiedBy(data *result.OperationData) bool {
	vos := data.Aggregate.GetValueObjects()
	actorRaw, ok := vos["Actor"]
	if !ok {
		return true
	}

	actorType := extractActorType(actorRaw)
	// UserType Operator = 2
	return actorType != 2
}

func extractActorType(actorRaw any) int {
	// Try map[string]any first
	if actorMap, ok := actorRaw.(map[string]any); ok {
		return toIntVal(actorMap["Type"])
	}

	// Try marshalling struct to map
	data, err := json.Marshal(actorRaw)
	if err != nil {
		return -1
	}
	var actorMap map[string]any
	if err := json.Unmarshal(data, &actorMap); err != nil {
		return -1
	}
	return toIntVal(actorMap["Type"])
}

func toIntVal(v any) int {
	switch typed := v.(type) {
	case int:
		return typed
	case int64:
		return int(typed)
	case float64:
		return int(typed)
	case json.Number:
		i, _ := typed.Int64()
		return int(i)
	default:
		return -1
	}
}

func (s *IsNotAlreadyDequeued) Reason() string {
	return "Оператор уже назначен на данное обращение"
}

func (s *IsNotAlreadyDequeued) DomainResult() result.DomainOperationResult {
	return result.Exception
}
