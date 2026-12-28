package requests

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/ghmeier/operator/internal/plugin/plugintest"
)

func TestToolsListRequestsWithoutBodiesAndReadOneWithIts(t *testing.T) {
	address := plugintest.FreeAddress(t)
	host := hostFor(t, "[mcp]\naddress = \""+address+"\"\n", map[string]*fakeProvider{"first": listing(exportBug)})
	client := plugintest.ServeTools(t, host.ToolServerURL(), host.Model())

	listedText, listFailed := client.Call(t, "list_requests", nil)
	readText, readFailed := client.Call(t, "read_request", map[string]string{"url": exportBug.URL})

	var listed []map[string]any
	if err := json.Unmarshal([]byte(listedText), &listed); listFailed || err != nil || len(listed) != 1 {
		t.Fatalf("list = %q, error = %v", listedText, err)
	}
	if listed[0]["id"] != exportBug.ID || listed[0]["url"] != exportBug.URL || listed[0]["body"] != nil {
		t.Errorf("listed = %v", listed[0])
	}
	var read requestContents
	if err := json.Unmarshal([]byte(readText), &read); readFailed || err != nil {
		t.Fatalf("read = %q, error = %v", readText, err)
	}
	if read.ID != exportBug.ID || read.Body != exportBug.Body || !slices.Equal(read.Owners, exportBug.Owners) {
		t.Errorf("read = %+v", read)
	}
}
