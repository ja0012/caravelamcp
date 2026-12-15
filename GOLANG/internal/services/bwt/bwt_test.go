package bwt

import (
	"encoding/json"
	"testing"
)

func TestCleanSitesStripsNoise(t *testing.T) {
	raw := json.RawMessage(`[
		{"Url":"https://a.com/","IsVerified":true,
		 "AuthenticationCode":"secret1","DnsVerificationCode":"secret2",
		 "VerificationCode":"secret3","__type":"Site:#Api"},
		{"Url":"https://b.com/","IsVerified":false,"AuthenticationCode":"x"}
	]`)
	out := cleanSites(raw)

	sites, ok := out["sites"].([]map[string]json.RawMessage)
	if !ok || len(sites) != 2 {
		t.Fatalf("sites = %#v", out["sites"])
	}
	for _, s := range sites {
		for _, noise := range noiseFields {
			if _, present := s[noise]; present {
				t.Errorf("noise field %q survived: %v", noise, s)
			}
		}
		if _, ok := s["Url"]; !ok {
			t.Errorf("real field dropped: %v", s)
		}
	}
	if string(sites[0]["IsVerified"]) != "true" {
		t.Errorf("IsVerified mangled: %s", sites[0]["IsVerified"])
	}
}

func TestCleanSitesUnknownShapePassthrough(t *testing.T) {
	raw := json.RawMessage(`{"unexpected":"object"}`)
	out := cleanSites(raw)
	if _, ok := out["sites"].(json.RawMessage); !ok {
		t.Errorf("unrecognised payload should pass through as raw, got %T", out["sites"])
	}
}
