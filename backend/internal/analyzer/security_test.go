package analyzer

import (
	"context"
	"net"
	"testing"
)

func TestValidateRepoURLRejectsPrivateHosts(t *testing.T) {
	for _, raw := range []string{
		"http://127.0.0.1/repo",
		"http://[::1]/repo",
		"http://169.254.169.254/latest/meta-data",
		"http://10.0.0.1/repo",
	} {
		if _, err := validateRepoURL(context.Background(), raw); err == nil {
			t.Fatalf("expected private URL to be rejected: %s", raw)
		}
	}
}

func TestValidateRepoURLPinsPublicPort(t *testing.T) {
	target, err := validateRepoURL(context.Background(), "https://1.1.1.1/example/repo.git")
	if err != nil {
		t.Fatal(err)
	}
	if target.Port != "443" || target.Host != "1.1.1.1" || target.Address.String() != "1.1.1.1" {
		t.Fatalf("unexpected target: %#v", target)
	}
}

func TestPublicAddressClassification(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "10.0.0.1", "100.64.0.1", "169.254.1.1", "::1"} {
		if isPublicAddress(net.ParseIP(raw)) {
			t.Fatalf("expected non-public address: %s", raw)
		}
	}
	for _, raw := range []string{"1.1.1.1", "8.8.8.8", "2606:4700:4700::1111"} {
		if !isPublicAddress(net.ParseIP(raw)) {
			t.Fatalf("expected public address: %s", raw)
		}
	}
}
