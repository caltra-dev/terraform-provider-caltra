package provider

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/caltra-dev/terraform-provider-caltra/internal/caltra"
)

// Exercise the real framework protocol, including nested block nulls, plan
// defaults, set order, drift refresh and an import without prior state.
func TestCodexLifecycle(t *testing.T) {
	// The full release suite sets CALTRA_PROVIDER_BINARY to the provider
	// unpacked from a built release archive, so it tests that exact binary.
	artifact := os.Getenv("CALTRA_PROVIDER_BINARY")
	tf, err := exec.LookPath("terraform")
	if err != nil {
		if artifact != "" {
			t.Fatal("Terraform CLI is required to test a release artifact")
		}
		t.Skip("Terraform CLI unavailable")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "bin")
	if err = os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	if artifact != "" {
		if err = os.Symlink(artifact, filepath.Join(bin, "terraform-provider-caltra")); err != nil {
			t.Fatal(err)
		}
	} else {
		build := exec.Command("go", "build", "-o", filepath.Join(bin, "terraform-provider-caltra"), "../..")
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("build: %v %s", err, out)
		}
	}
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("terraform.rc", fmt.Sprintf("provider_installation {\n dev_overrides {\n \"caltra-dev/caltra\" = %q\n }\n direct {}\n}\n", bin))
	const id = "fdef2dc0-d969-4ce4-8393-c2423a6b51d7"
	var mu sync.Mutex
	var remote *caltra.CodexRuntime
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		route := "/management/v1/codex-runtimes"
		if r.Method != "POST" {
			route += "/" + id
		}
		if r.URL.Path != route || r.Header.Get("Authorization") != "Bearer test-key" {
			http.Error(w, "unexpected route", 400)
			return
		}
		if r.Method != "POST" && remote == nil {
			w.WriteHeader(404)
			fmt.Fprint(w, `{"code":"resource_not_found"}`)
			return
		}
		switch r.Method {
		case "POST", "PUT":
			var body caltra.CodexSettings
			decoder := json.NewDecoder(r.Body)
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if body.Environment != nil {
				slices.Reverse(body.Environment.Network.AllowedDomains)
			}
			remote = &caltra.CodexRuntime{ID: id, CodexSettings: body}
		case "GET":
		case "DELETE":
			remote = nil
			w.WriteHeader(204)
			return
		default:
			w.WriteHeader(405)
			return
		}
		if err := json.NewEncoder(w).Encode(remote); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	run := func(want int, args ...string) {
		t.Helper()
		cmd := exec.Command(tf, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "TF_CLI_CONFIG_FILE="+filepath.Join(dir, "terraform.rc"), "CALTRA_API_URL="+server.URL, "CALTRA_API_TOKEN=test-key", "CHECKPOINT_DISABLE=1", "TF_INPUT=0")
		out, _ := cmd.CombinedOutput()
		if cmd.ProcessState.ExitCode() != want {
			t.Fatalf("%s expected %d: %s", strings.Join(args, " "), want, out)
		}
	}
	configure := func(extra string) {
		write("main.tf", `
terraform {
 required_providers {
  caltra = { source = "caltra-dev/caltra" }
 }
}
resource "caltra_codex_runtime" "test" {
 workspace_id = "b7729ad7-1ca6-440f-b3d6-7605e36df4a1"
 principal_id = "2db55a2b-23da-4bc0-8d5e-3a6211287523"
 name = "Test"
 model = "gpt-6-astra"
`+extra+"\n}\n")
	}
	configure("")
	run(0, "apply", "-auto-approve")
	mu.Lock()
	if remote == nil || remote.Environment != nil || remote.WebSearch != "disabled" || !remote.ProgrammaticToolCalling {
		t.Error("incorrect defaults")
	}
	mu.Unlock()
	configure(`environment {
  size = "medium"
  computer_use = true
  network {
   access = "restricted"
   allowed_domains = ["npmjs.org","github.com"]
  }
 }
 subagents_enabled = true
 max_concurrent_subagents = 2
 reasoning_effort = "high"
 web_search = "live"
 programmatic_tool_calling = false
 auto_name_sessions = true
 instructions = "Plan"`)
	run(0, "apply", "-auto-approve")
	run(0, "plan", "-detailed-exitcode")
	run(0, "state", "rm", "caltra_codex_runtime.test")
	run(0, "import", "caltra_codex_runtime.test", id)
	run(0, "plan", "-detailed-exitcode")
	mu.Lock()
	remote.Environment.Network.AllowedDomains = []string{"example.org"}
	mu.Unlock()
	run(2, "plan", "-detailed-exitcode")
	run(0, "apply", "-auto-approve")
	configure(`environment { size = "small" }`)
	run(0, "apply", "-auto-approve")
	run(0, "plan", "-detailed-exitcode")
	configure("")
	run(0, "apply", "-auto-approve")
	run(0, "destroy", "-auto-approve")
	mu.Lock()
	if remote != nil {
		t.Error("destroy did not remove runtime")
	}
	mu.Unlock()
	configure(`environment {
 size = "medium"
 computer_use = true
 }`)
	run(1, "validate")
	configure(`environment {
 size = "medium"
 network {
 access = "restricted"
 allowed_domains = ["*.example.org"]
 }
 }`)
	run(1, "validate")
}
