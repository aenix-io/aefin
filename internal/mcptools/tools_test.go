package mcptools

import (
	"context"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/aenix-io/aefin/internal/service"
)

// The tool set never offers to confirm a categorisation or to close a month:
// those stay with the owner in the browser.
func TestNoConfirmOrCloseTools(t *testing.T) {
	ctx := context.Background()
	srv := mcp.NewServer(&mcp.Implementation{Name: "aefin", Version: "test"}, nil)
	AddTools(srv, nil, func(context.Context) (service.Visitor, error) { return service.Visitor{}, nil })
	st, ct := mcp.NewInMemoryTransports()
	if _, err := srv.Connect(ctx, st, nil); err != nil {
		t.Fatal(err)
	}
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "test"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Tools) < 10 {
		t.Fatalf("only %d tools", len(res.Tools))
	}
	for _, tool := range res.Tools {
		n := tool.Name
		if strings.Contains(n, "confirm") || strings.HasSuffix(n, "_close") || strings.Contains(n, "close_month") || strings.Contains(n, "reopen") {
			t.Errorf("MCP offers %s", n)
		}
	}
}
