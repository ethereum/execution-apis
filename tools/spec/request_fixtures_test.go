package spec_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/ethereum/execution-apis/tools/iofile"
	"github.com/ethereum/execution-apis/tools/spec"
)

// Hive's rpc-compat runner uses this checker before running fixture scripts.
// Replay the actual fixtures through both stages so a checker dependency bump
// can be verified independently of client differences in error messages.
func TestRequestValidationFixturesThroughChecker(t *testing.T) {
	s, err := spec.Load("../../openrpc.json")
	if err != nil {
		t.Fatal("run make build before testing: ", err)
	}
	paths, err := filepath.Glob("../../tests/request_validation/*.io")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 14 {
		t.Fatalf("expected 14 request-validation fixtures, found %d", len(paths))
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			file, err := os.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			fixture, err := iofile.Load(path, file)
			if err != nil {
				t.Fatal(err)
			}
			checker := spec.NewChecker(s)
			var responses []json.RawMessage
			for _, message := range fixture.Messages {
				if message.Send {
					err = checker.Request(message.Data)
				} else {
					err = checker.Response(message.Data)
					responses = append(responses, message.Data)
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := fixture.RunScript(iofile.ScriptConfig{OpenRPC: s}, responses); err != nil {
				t.Fatal(err)
			}
		})
	}
}
