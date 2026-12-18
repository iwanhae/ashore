package k8s

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	readyCheckTimeout = 2 * time.Second
	defaultHTTPTimeout = 5 * time.Second
)

// NewHTTPClient builds an HTTP client configured with the TLS credentials from
// kubeconfigPath. If timeout <= 0, it defaults to 5 seconds.
func NewHTTPClient(kubeconfigPath string, timeout time.Duration) (*http.Client, error) {
	if kubeconfigPath == "" {
		return nil, fmt.Errorf("kubeconfig path is empty")
	}
	data, err := os.ReadFile(kubeconfigPath)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("kubeconfig is empty")
	}
	tlsCfg, err := tlsConfigFromKubeconfig(data)
	if err != nil {
		return nil, err
	}
	if timeout <= 0 {
		timeout = defaultHTTPTimeout
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
			DialContext: (&net.Dialer{
				Timeout: timeout,
			}).DialContext,
		},
	}, nil
}

// Ready reports whether the k3s API server on 127.0.0.1:port is answering
// /readyz with HTTP 200 using the credentials from kubeconfigPath.
func Ready(kubeconfigPath string, port int) bool {
	if kubeconfigPath == "" || port <= 0 {
		return false
	}
	client, err := NewHTTPClient(kubeconfigPath, readyCheckTimeout)
	if err != nil {
		return false
	}
	defer client.CloseIdleConnections()

	url := fmt.Sprintf("https://127.0.0.1:%d/readyz", port)
	resp, err := client.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// PortInUse reports whether a process is already listening on 127.0.0.1:port.
func PortInUse(port int) bool {
	if port <= 0 {
		return false
	}
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func tlsConfigFromKubeconfig(data []byte) (*tls.Config, error) {
	caB64 := extractYAMLField(data, "certificate-authority-data")
	certB64 := extractYAMLField(data, "client-certificate-data")
	keyB64 := extractYAMLField(data, "client-key-data")
	if caB64 == "" || certB64 == "" || keyB64 == "" {
		return nil, fmt.Errorf("kubeconfig missing TLS data")
	}
	caPEM, err := base64.StdEncoding.DecodeString(caB64)
	if err != nil {
		return nil, err
	}
	certPEM, err := base64.StdEncoding.DecodeString(certB64)
	if err != nil {
		return nil, err
	}
	keyPEM, err := base64.StdEncoding.DecodeString(keyB64)
	if err != nil {
		return nil, err
	}
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, fmt.Errorf("invalid CA PEM in kubeconfig")
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		RootCAs:      pool,
		Certificates: []tls.Certificate{cert},
	}, nil
}

func extractYAMLField(data []byte, key string) string {
	prefix := key + ":"
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if after, ok := strings.CutPrefix(trimmed, prefix); ok {
			val := strings.TrimSpace(after)
			val = strings.Trim(val, `"'`)
			if val != "" {
				return val
			}
		}
	}
	return ""
}
