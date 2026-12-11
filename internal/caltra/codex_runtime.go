package caltra

import (
	"context"
	"net/http"
	"net/url"
)

// CodexSettings contains only deployable settings. OpenAI credentials stay on the Caltra server.
type CodexSettings struct {
	WorkspaceID             string            `json:"workspace_id"`
	PrincipalID             string            `json:"principal_id"`
	Name                    string            `json:"name"`
	Instructions            *string           `json:"instructions"`
	AutoNameSessions        bool              `json:"auto_name_sessions"`
	Model                   string            `json:"model"`
	ReasoningEffort         *string           `json:"reasoning_effort"`
	WebSearch               string            `json:"web_search"`
	SubagentsEnabled        bool              `json:"subagents_enabled"`
	MaxConcurrentSubagents  *int64            `json:"max_concurrent_subagents"`
	ProgrammaticToolCalling bool              `json:"programmatic_tool_calling"`
	Environment             *CodexEnvironment `json:"environment"`
}

type CodexRuntime struct {
	ID string `json:"id"`
	CodexSettings
}

type CodexEnvironment struct {
	Size        string       `json:"size"`
	ComputerUse bool         `json:"computer_use"`
	Network     CodexNetwork `json:"network"`
}

type CodexNetwork struct {
	Access         string   `json:"access"`
	AllowedDomains []string `json:"allowed_domains"`
}

const codexPath = "/codex-runtimes"

func (c *Client) CodexRuntime(ctx context.Context, id string) (CodexRuntime, error) {
	var result CodexRuntime
	err := c.request(ctx, http.MethodGet, codexPath+"/"+url.PathEscape(id), nil, &result)
	return result, err
}

func (c *Client) CreateCodexRuntime(ctx context.Context, settings CodexSettings) (CodexRuntime, error) {
	var result CodexRuntime
	err := c.request(ctx, http.MethodPost, codexPath, settings, &result)
	return result, err
}

func (c *Client) UpdateCodexRuntime(ctx context.Context, id string, settings CodexSettings) (CodexRuntime, error) {
	var result CodexRuntime
	err := c.request(ctx, http.MethodPut, codexPath+"/"+url.PathEscape(id), settings, &result)
	return result, err
}

func (c *Client) DeleteCodexRuntime(ctx context.Context, id string) error {
	return c.request(ctx, http.MethodDelete, codexPath+"/"+url.PathEscape(id), nil, nil)
}
