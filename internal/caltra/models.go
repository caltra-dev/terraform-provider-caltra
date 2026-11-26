package caltra

type Organization struct {
	ID             string  `json:"id"`
	Name           string  `json:"name"`
	ModelID        *string `json:"model_id"`
	ReasoningLevel *string `json:"reasoning_level"`
}

// UpdateOrganization omits unconfigured defaults so that the API preserves them.
type UpdateOrganization struct {
	Name           string  `json:"name"`
	ModelID        *string `json:"model_id,omitempty"`
	ReasoningLevel *string `json:"reasoning_level,omitempty"`
}
