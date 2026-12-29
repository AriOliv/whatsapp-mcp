package mcpserver

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/AriOliv/whatsapp-mcp/internal/redact"
)

// redactResults masks card numbers, one-time codes, passwords and similar in
// every tool result. Results go to the AI provider, so this runs for all tools
// and has no off switch. Images and files are passed through unread.
func redactResults(next mcp.MethodHandler) mcp.MethodHandler {
	return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
		res, err := next(ctx, method, req)
		if method != "tools/call" {
			return res, err
		}
		if err != nil {
			if m := redact.Text(err.Error()); m != err.Error() {
				err = errors.New(m)
			}
			return res, err
		}
		call, ok := res.(*mcp.CallToolResult)
		if !ok || call == nil {
			return res, nil
		}
		for _, c := range call.Content {
			if t, ok := c.(*mcp.TextContent); ok {
				if b, isJSON := redact.JSON([]byte(t.Text)); isJSON {
					t.Text = string(b)
				} else {
					t.Text = redact.Text(t.Text)
				}
			}
		}
		if call.StructuredContent != nil {
			raw, err := json.Marshal(call.StructuredContent)
			if err != nil {
				return nil, errors.New("could not check the result for sensitive data")
			}
			b, _ := redact.JSON(raw)
			call.StructuredContent = json.RawMessage(b)
		}
		return call, nil
	}
}
