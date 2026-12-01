package main

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
)

const releaseSourceEnvironment = "KITSURAY_RELEASE_URL"

func resolveReleaseSource(flagValue, environmentValue string) (string, error) {
	source := strings.TrimSpace(flagValue)
	if source == "" {
		source = strings.TrimSpace(environmentValue)
	}
	if source == "" {
		return "", nil
	}
	return validateReleaseSource(source)
}

func releaseSourceFromEnvironment(flagValue string) (string, error) {
	environmentValue := os.Getenv(releaseSourceEnvironment)
	if strings.TrimSpace(environmentValue) == "" {
		environmentValue = os.Getenv("VLESS_EEVEE_RELEASE_URL")
	}
	return resolveReleaseSource(flagValue, environmentValue)
}

func validateReleaseSource(value string) (string, error) {
	value = strings.TrimSpace(value)
	parsed, err := url.Parse(value)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" || parsed.Opaque != "" {
		return "", fmt.Errorf("invalid release URL %q: expected an absolute HTTPS or loopback HTTP URL", value)
	}
	if parsed.User != nil || parsed.RawQuery != "" || parsed.ForceQuery || parsed.Fragment != "" {
		return "", fmt.Errorf("invalid release URL %q: credentials, query, and fragment are not allowed", value)
	}
	if strings.Contains(value, "\\") {
		return "", fmt.Errorf("invalid release URL %q: backslashes are not allowed", value)
	}
	if err := validateReleaseDownloadURL(parsed); err != nil {
		return "", fmt.Errorf("invalid release URL %q: %w", value, err)
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/")
	parsed.RawPath = ""
	return parsed.String(), nil
}

func validateReleaseDownloadURL(parsed *url.URL) error {
	switch strings.ToLower(parsed.Scheme) {
	case "https":
		if parsed.Hostname() == "" || parsed.User != nil {
			return fmt.Errorf("URL must not contain credentials and must have a host")
		}
		return nil
	case "http":
		host := strings.ToLower(parsed.Hostname())
		ip := net.ParseIP(host)
		if host != "localhost" && (ip == nil || (!ip.Equal(net.ParseIP("127.0.0.1")) && !ip.Equal(net.ParseIP("::1")))) {
			return fmt.Errorf("HTTP is allowed only for 127.0.0.1, localhost, or ::1")
		}
		if parsed.User != nil {
			return fmt.Errorf("URL must not contain credentials")
		}
		return nil
	default:
		return fmt.Errorf("only HTTPS and loopback HTTP URLs are allowed")
	}
}
