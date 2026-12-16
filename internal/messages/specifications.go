package messages

import (
	"regexp"
	"strings"

	"github.com/Ekstrem/DigiTFactory.Go.Libraries/seedworks/result"
)

// exceptionRule is a pure specification whose business severity is explicit.
// Concrete direct returns keep the rule provable by the QG-018 analyzer.
type exceptionRule struct {
	check  func(*result.OperationData) bool
	reason string
}

func (r exceptionRule) IsSatisfiedBy(data *result.OperationData) bool {
	return r.check != nil && r.check(data)
}

func (r exceptionRule) Reason() string { return r.reason }

func (r exceptionRule) DomainResult() result.DomainOperationResult {
	return result.Exception
}

// warningRule is the explicitly publishable warning counterpart.
type warningRule struct {
	check  func(*result.OperationData) bool
	reason string
}

func (r warningRule) IsSatisfiedBy(data *result.OperationData) bool {
	return r.check != nil && r.check(data)
}

func (r warningRule) Reason() string { return r.reason }

func (r warningRule) DomainResult() result.DomainOperationResult {
	return result.WithWarnings
}

func rejectionRule(reason string) exceptionRule {
	return exceptionRule{
		check:  func(*result.OperationData) bool { return false },
		reason: reason,
	}
}

func versionWarningRule(reason string) warningRule {
	return warningRule{
		check:  func(*result.OperationData) bool { return false },
		reason: reason,
	}
}

func messageRootRule() exceptionRule {
	return exceptionRule{
		check: func(data *result.OperationData) bool {
			model := operationModel(data)
			return model != nil && strings.TrimSpace(model.root.Product) != "" && strings.TrimSpace(model.root.Role) != ""
		},
		reason: "product/role: проект и роль автора обязательны и не могут быть whitespace",
	}
}

func messageTextRule() exceptionRule {
	return exceptionRule{
		check: func(data *result.OperationData) bool {
			model := operationModel(data)
			return model != nil && validateMessageText(model.text.Value) == nil
		},
		reason: "text: текст обязателен, ≤ 32 КБ UTF-8, без BOM и символов-заменителей",
	}
}

func addresseeRule() exceptionRule {
	return exceptionRule{
		check: func(data *result.OperationData) bool {
			model := operationModel(data)
			return model != nil && validateAddressee(model.addressee) == nil
		},
		reason: "to: невалидная адресация (product, role)",
	}
}

func newMessageRule() exceptionRule {
	return exceptionRule{
		check: func(data *result.OperationData) bool {
			if data == nil {
				return false
			}
			model, ok := data.Aggregate.(*AnemicModel)
			return ok && model != nil && len(model.text.Value) == 0
		},
		reason: "message: сообщение уже создано",
	}
}

func existingMessageRule() exceptionRule {
	return exceptionRule{
		check: func(data *result.OperationData) bool {
			if data == nil {
				return false
			}
			model, ok := data.Aggregate.(*AnemicModel)
			return ok && model != nil && len(model.text.Value) > 0
		},
		reason: "message: сообщение не найдено",
	}
}

func secretFreeRule() exceptionRule {
	return exceptionRule{
		check: func(data *result.OperationData) bool {
			model := operationModel(data)
			return model != nil && isSecretFree(model.text.Value)
		},
		reason: "text: обнаружен секрет — секреты запрещены (ротация обязательна)",
	}
}

func operationModel(data *result.OperationData) *AnemicModel {
	if data == nil {
		return nil
	}
	model, _ := data.Model.(*AnemicModel)
	return model
}

// These expressions are a direct port of the active .NET
// SecretFreeSpecification. They intentionally cover only its high-confidence
// GitHub token, private-key, AWS access-key and JWT shapes; keyword examples are
// not a general-purpose infrastructure scanner.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`\bghp_[A-Za-z0-9]{36,}\b`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{22,}\b`),
	regexp.MustCompile(`-----BEGIN (OPENSSH|RSA|DSA|EC|PGP) PRIVATE KEY-----`),
	regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{20,}\b`),
}

func isSecretFree(text string) bool {
	if strings.TrimSpace(text) == "" {
		return true
	}
	for _, pattern := range secretPatterns {
		if pattern.MatchString(text) {
			return false
		}
	}
	return true
}
