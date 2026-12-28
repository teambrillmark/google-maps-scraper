package leads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
)

const (
	claudeModel   = "sonnet"
	mcpServerName = "google-maps-scraper"
	cliWaitDelay  = 5 * time.Second
	maxErrorText  = 400
)

// request is one headless Claude Code call. Answers must follow Schema.
type request struct {
	Prompt string
	Schema string
	// Search gives Claude the scraper's search tools. Without it Claude has no tools.
	Search bool
}

type claudeFunc func(ctx context.Context, req request, answer any) error

type cliResult struct {
	IsError bool            `json:"is_error"`
	Result  string          `json:"result"`
	Output  json.RawMessage `json:"structured_output"`
}

// claudeCLI runs Claude Code with only the tools the step needs. Listing text
// comes from strangers, so Claude never gets file or shell access here.
func claudeCLI(scraper, scrapeDir string) claudeFunc {
	return func(ctx context.Context, req request, answer any) error {
		path, err := exec.LookPath("claude")
		if err != nil {
			return errors.New("the claude command was not found; install Claude Code and sign in, then restart the dashboard")
		}

		args := []string{
			"-p", "--output-format", "json", "--json-schema", req.Schema, "--model", claudeModel,
			"--tools", "", "--setting-sources", "", "--permission-mode", "dontAsk",
			"--no-session-persistence", "--strict-mcp-config",
		}

		if req.Search {
			config, err := json.Marshal(map[string]any{"mcpServers": map[string]any{
				mcpServerName: map[string]any{
					"type": "stdio", "command": scraper, "args": []string{"-mcp", "-data-folder", scrapeDir},
				},
			}})
			if err != nil {
				return fmt.Errorf("encode MCP config: %w", err)
			}

			prefix := "mcp__" + mcpServerName + "__"
			args = append(args, "--mcp-config", string(config),
				"--allowedTools", prefix+"start_scrape,"+prefix+"get_scrape_results")
		}

		cmd := exec.CommandContext(ctx, path, args...) //nolint:gosec // Arguments are built here; user text goes to stdin.
		cmd.Dir = os.TempDir()
		cmd.Stdin = strings.NewReader(req.Prompt)
		cmd.WaitDelay = cliWaitDelay

		var stdout, stderr bytes.Buffer

		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr := cmd.Run()

		if ctx.Err() != nil {
			return ctx.Err()
		}

		return decodeAnswer(stdout.Bytes(), stderr.String(), runErr, answer)
	}
}

func decodeAnswer(stdout []byte, stderr string, runErr error, answer any) error {
	var result cliResult
	if err := json.Unmarshal(stdout, &result); err != nil {
		if runErr == nil {
			runErr = err
		}

		return fmt.Errorf("Claude Code failed: %w: %s", runErr, shorten(stderr))
	}

	if result.IsError || runErr != nil {
		return fmt.Errorf("Claude Code failed: %s", shorten(result.Result))
	}

	if len(result.Output) == 0 {
		return errors.New("Claude Code returned no structured answer")
	}

	if err := json.Unmarshal(result.Output, answer); err != nil {
		return fmt.Errorf("read Claude Code answer: %w", err)
	}

	return nil
}

func shorten(text string) string {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > maxErrorText {
		return string(runes[:maxErrorText]) + "..."
	}

	return string(runes)
}
