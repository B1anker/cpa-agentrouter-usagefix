package main

import (
	"encoding/json"
	"testing"
)

func TestRegistrationUsesCPACompatibleMetadataFieldNames(t *testing.T) {
	raw, errMarshal := json.Marshal(pluginRegistration())
	if errMarshal != nil {
		t.Fatal(errMarshal)
	}
	var decoded struct {
		Metadata struct {
			Name             string
			Version          string
			Author           string
			GitHubRepository string
		}
		Capabilities struct {
			ManagementAPI bool `json:"management_api"`
		} `json:"capabilities"`
	}
	if errUnmarshal := json.Unmarshal(raw, &decoded); errUnmarshal != nil {
		t.Fatal(errUnmarshal)
	}
	if decoded.Metadata.Name != pluginName || decoded.Metadata.Author == "" || decoded.Metadata.GitHubRepository == "" {
		t.Fatalf("invalid metadata: %s", raw)
	}
	if !decoded.Capabilities.ManagementAPI {
		t.Fatalf("management capability missing: %s", raw)
	}
}
