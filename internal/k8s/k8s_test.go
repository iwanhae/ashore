package k8s

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"ashore/internal/config"
	"z.gfire.dev/gvx/pkg/gvx"
)

func TestSandboxConfigDefaults(t *testing.T) {
	stateDir := t.TempDir()
	cfg := config.Default(stateDir)
	cfg.K8s.MemoryMB = 4096
	cfg.Mounts = []config.Bind{
		{Host: "/Users/test/work", Guest: "/workspace"},
		{Host: "/Users/test/skip", Guest: config.GuestK3sOutput},
	}

	gcfg, err := sandboxConfig(stateDir, cfg, nil)
	if err != nil {
		t.Fatalf("sandboxConfig: %v", err)
	}
	if gcfg.OCIImage != config.DefaultK8sImage {
		t.Errorf("OCIImage = %q, want %q", gcfg.OCIImage, config.DefaultK8sImage)
	}
	if !gcfg.NetRaw || !gcfg.AllowPacketSocketWrite || !gcfg.AllowSUID {
		t.Errorf("expected privileged network/SUID flags enabled")
	}
	if !gcfg.AutoPublishPorts {
		t.Errorf("expected AutoPublishPorts true by default")
	}
	if !slices.Contains(gcfg.Envv, "IPTABLES_MODE=legacy") {
		t.Errorf("Envv = %v, missing IPTABLES_MODE=legacy", gcfg.Envv)
	}
	if gcfg.Resources.MemoryBytes != 4096<<20 {
		t.Errorf("MemoryBytes = %d, want %d", gcfg.Resources.MemoryBytes, 4096<<20)
	}
	if len(gcfg.PortForwards) != 1 || gcfg.PortForwards[0].HostPort != 6443 || gcfg.PortForwards[0].BindAddress != "127.0.0.1" {
		t.Errorf("unexpected PortForwards: %+v", gcfg.PortForwards)
	}
	// Expect volume mount + /output bind + /workspace bind (skipping colliding /output).
	if len(gcfg.Mounts) != 3 {
		t.Fatalf("len(Mounts) = %d, want 3: %+v", len(gcfg.Mounts), gcfg.Mounts)
	}
	if gcfg.Mounts[0].Kind != gvx.MountVolume || gcfg.Mounts[0].VolumeName != config.DefaultK8sVolume || gcfg.Mounts[0].GuestPath != config.GuestK3sData {
		t.Errorf("Mounts[0] = %+v", gcfg.Mounts[0])
	}
	if gcfg.Mounts[1].Kind != gvx.MountBind || gcfg.Mounts[1].GuestPath != config.GuestK3sOutput {
		t.Errorf("Mounts[1] = %+v", gcfg.Mounts[1])
	}
	if gcfg.Mounts[2].GuestPath != "/workspace" {
		t.Errorf("Mounts[2] = %+v", gcfg.Mounts[2])
	}
}

func TestK3sServerArgsCustomPort(t *testing.T) {
	cfg := config.Default(t.TempDir())
	cfg.K8s.Port = 7443
	args := k3sServerArgs(cfg)
	if !slices.Contains(args, "--https-listen-port=7443") {
		t.Errorf("args = %v, missing --https-listen-port=7443", args)
	}
	if !slices.Contains(args, "--flannel-backend=host-gw") {
		t.Errorf("args = %v, missing --flannel-backend=host-gw", args)
	}
}

func TestReadyAgainstMTLSServer(t *testing.T) {
	caPEM, certPEM, keyPEM := generateTestCerts(t)
	kcPath := filepath.Join(t.TempDir(), "kubeconfig.yaml")
	kc := fmt.Sprintf(`apiVersion: v1
clusters:
- cluster:
    certificate-authority-data: %s
    server: https://127.0.0.1:6443
  name: default
users:
- name: default
  user:
    client-certificate-data: %s
    client-key-data: %s
`, base64.StdEncoding.EncodeToString(caPEM),
		base64.StdEncoding.EncodeToString(certPEM),
		base64.StdEncoding.EncodeToString(keyPEM))
	if err := os.WriteFile(kcPath, []byte(kc), 0o600); err != nil {
		t.Fatal(err)
	}

	serverCert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	caPool := x509.NewCertPool()
	caPool.AppendCertsFromPEM(caPEM)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	tlsLn := tls.NewListener(ln, &tls.Config{
		Certificates: []tls.Certificate{serverCert},
		ClientCAs:    caPool,
		ClientAuth:   tls.RequireAndVerifyClientCert,
	})
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/readyz" {
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte("ok"))
				return
			}
			w.WriteHeader(http.StatusNotFound)
		}),
	}
	go srv.Serve(tlsLn)
	defer srv.Close()

	if !Ready(kcPath, port) {
		t.Fatalf("Ready(%s, %d) = false, want true", kcPath, port)
	}
	if Ready(filepath.Join(t.TempDir(), "missing.yaml"), port) {
		t.Fatalf("Ready with missing kubeconfig = true, want false")
	}
}

func TestOpenDockerImageStreamErrors(t *testing.T) {
	dir, err := os.MkdirTemp("/tmp", "ashore-k8s-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "docker.sock")

	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/get") && strings.Contains(r.URL.RawPath+r.URL.Path, "missing") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("tar-bytes"))
		}),
	}
	go srv.Serve(ln)
	defer srv.Close()

	if _, err := openDockerImageStream(context.Background(), sock, "missing:latest"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found error, got %v", err)
	}
	resp, err := openDockerImageStream(context.Background(), sock, "myapp:dev")
	if err != nil {
		t.Fatalf("openDockerImageStream: %v", err)
	}
	_ = resp.Body.Close()
}

func generateTestCerts(t *testing.T) (caPEM, certPEM, keyPEM []byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "ashore-test"},
		NotBefore:             time.Now().Add(-time.Hour),
		NotAfter:              time.Now().Add(time.Hour),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
		IPAddresses:           []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	caPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	certPEM = caPEM
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return caPEM, certPEM, keyPEM
}
