package app

import "errors"

// modelCapabilityArgumentError preserves the machine-readable field that caused
// a capability rejection while keeping the normal 400 AppError projection for
// non-Agent task callers.
type modelCapabilityArgumentError struct {
	*AppError
	Field         string
	Issue         string
	AllowedValues any
}

func (e *modelCapabilityArgumentError) Unwrap() error {
	if e == nil {
		return nil
	}
	return e.AppError
}

func newModelCapabilityArgumentError(field, issue string, cause error) *modelCapabilityArgumentError {
	if cause == nil {
		cause = BadAuthRequest("模型能力参数无效")
	}
	return &modelCapabilityArgumentError{AppError: BadAuthRequest(cause.Error()), Field: field, Issue: issue}
}

func (e *modelCapabilityArgumentError) withAllowed(values any) *modelCapabilityArgumentError {
	e.AllowedValues = values
	return e
}

func modelCapabilityMismatchError(match CapabilityMatch) error {
	details := map[string]any{"capabilityIssues": match.Issues}
	for _, issue := range match.Issues {
		if issue.Kind != "option" && issue.Kind != "image_parameter" {
			continue
		}
		field := issue.Name
		switch field {
		case "vquality":
			field = "quality"
		case "videoSeconds":
			field = "durationSeconds"
		}
		details["field"] = field
		details["issue"] = "unsupported_value"
		details["message"] = issue.Reason
		if issue.Allowed != nil {
			details["allowedValues"] = issue.Allowed
		}
		break
	}
	return NewModelError(ErrCodeModelCapabilityNotSupported, "所选模型不支持当前请求").WithDetails(details)
}

func cloudAgentMediaCapabilityArgumentError(err error) error {
	if err == nil {
		return nil
	}
	var argumentErr *modelCapabilityArgumentError
	if errors.As(err, &argumentErr) && argumentErr != nil && argumentErr.Field != "" {
		return cloudAgentFieldErrorWithAllowed(argumentErr.Field, argumentErr.Issue, argumentErr.Error(), argumentErr.AllowedValues)
	}
	var modelErr *ModelError
	if errors.As(err, &modelErr) && modelErr != nil {
		field, _ := modelErr.Details["field"].(string)
		issue, _ := modelErr.Details["issue"].(string)
		if field != "" && issue != "" {
			message, _ := modelErr.Details["message"].(string)
			if message == "" {
				message = modelErr.Error()
			}
			return cloudAgentFieldErrorWithAllowed(field, issue, message+"；请按本回合 model_list 返回的能力参数修正后重试", modelErr.Details["allowedValues"])
		}
	}
	return nil
}
