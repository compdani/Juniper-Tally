package project

import (
	"os"
	"strings"
	"testing"
)

func TestVersionIsTheSameEverywhere(t *testing.T) {
	for file, want := range map[string][]string{
		"api/openapi.yaml":               {`  version: "` + Version + `"`},
		"web/package.json":               {`"version": "` + Version + `"`},
		"web/package-lock.json":          {"\"name\": \"juniper-tally-web\",\n  \"version\": \"" + Version + `"`, "\"name\": \"juniper-tally-web\",\n      \"version\": \"" + Version + `"`},
		"deploy/pocketbase/Dockerfile":   {"ARG VERSION=" + Version + "\nARG TARGETOS", "ARG VERSION=" + Version + "\nARG SOURCE_URL"},
		"deploy/pocketbase/compose.yaml": {"JUNIPER_TALLY_VERSION:-" + Version + "}"},
		"CHANGELOG.md":                   {"## " + Version},
	} {
		raw, err := os.ReadFile("../../" + file)
		if err != nil {
			t.Fatal(err)
		}
		for _, text := range want {
			if !strings.Contains(string(raw), text) {
				t.Errorf("%s doesn't say version %s", file, Version)
			}
		}
	}
}
