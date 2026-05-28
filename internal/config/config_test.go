package config

import (
	"os"
	"testing"
)

func TestParseConfig(t *testing.T) {
	data, err := os.ReadFile("../../testdata/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Cluster.Name != "test-lab" {
		t.Fatalf("cluster name = %q", cfg.Cluster.Name)
	}
	if cfg.Polling.Interval.String() != "5s" {
		t.Fatalf("interval = %s", cfg.Polling.Interval)
	}
	if !cfg.TrackingAllowed("alice") {
		t.Fatal("alice should be tracked")
	}
	if cfg.TrackingAllowed("nobody") {
		t.Fatal("nobody should be denied")
	}
}

func TestExampleYAMLParses(t *testing.T) {
	cfg, err := Parse([]byte(ExampleYAML))
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Probes.NvidiaSMI || !cfg.Probes.AMDGPU || !cfg.Probes.AppleSilicon {
		t.Fatalf("expected all GPU vendor probes enabled: %+v", cfg.Probes)
	}
}
