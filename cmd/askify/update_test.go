package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func buildTestTarGz(t *testing.T, filename string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gzw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gzw)
	if err := tw.WriteHeader(&tar.Header{
		Name: filename,
		Mode: 0o755,
		Size: int64(len(payload)),
	}); err != nil {
		t.Fatalf("tar WriteHeader: %v", err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatalf("tar Write: %v", err)
	}
	if err := tw.Close(); err != nil {
		t.Fatalf("tar Close: %v", err)
	}
	if err := gzw.Close(); err != nil {
		t.Fatalf("gzip Close: %v", err)
	}
	return buf.Bytes()
}

func buildTestZip(t *testing.T, filename string, payload []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create(filename)
	if err != nil {
		t.Fatalf("zip Create: %v", err)
	}
	if _, err := w.Write(payload); err != nil {
		t.Fatalf("zip Write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip Close: %v", err)
	}
	return buf.Bytes()
}

func sha256HexBytes(data []byte) string {
	d := sha256.Sum256(data)
	return hex.EncodeToString(d[:])
}

func TestUpdateSemverAndInstallDetection(t *testing.T) {
	t.Parallel()
	if compareSemver("0.7.0", "0.7.1") >= 0 {
		t.Fatalf("expected 0.7.0 < 0.7.1")
	}
	if compareSemver("0.7.1-dev", "0.7.1") >= 0 {
		t.Fatalf("expected 0.7.1-dev < 0.7.1")
	}
	if compareSemver("0.7.1", "0.7.1") != 0 {
		t.Fatalf("expected 0.7.1 == 0.7.1")
	}
	if compareSemver("0.8.0", "0.7.1") <= 0 {
		t.Fatalf("expected 0.8.0 > 0.7.1")
	}

	m, hint := detectInstallMethod("/usr/local/lib/node_modules/@mudssky/askify-linux-x64/bin/askify")
	if m != updateInstallNPM || !strings.Contains(hint, "@mudssky/askify") {
		t.Fatalf("expected npm detection, got method=%q hint=%q", m, hint)
	}
	m2, hint2 := detectInstallMethod("/opt/homebrew/Cellar/askify/0.7.1/bin/askify")
	if m2 != updateInstallHomebrew || !strings.Contains(hint2, "brew upgrade") {
		t.Fatalf("expected homebrew detection, got method=%q hint=%q", m2, hint2)
	}
	mScoop, hintScoop := detectInstallMethod("C:/Users/dev/scoop/apps/askify/current/askify.exe")
	if mScoop != updateInstallScoop || !strings.Contains(hintScoop, "scoop update") {
		t.Fatalf("expected scoop detection, got method=%q hint=%q", mScoop, hintScoop)
	}
	m3, _ := detectInstallMethod("/home/user/.local/bin/askify")
	if m3 != updateInstallBinary {
		t.Fatalf("expected binary detection, got %q", m3)
	}
}

func TestUpdateEndToEndTarGzCheckReplaceAndMirrorFallback(t *testing.T) {
	t.Parallel()
	newELF := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("askify-0.7.2-test-binary")...)
	assetName := "askify_0.7.2_linux_amd64.tar.gz"
	archive := buildTestTarGz(t, "askify", newELF)
	sumsTxt := sha256HexBytes(archive) + "  " + assetName + "\n"

	mirrorFail := true
	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mudssky/askify/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(githubReleasePayload{
				TagName: "v0.7.2",
				Assets: []githubReleaseAsset{
					{Name: assetName, BrowserDownloadURL: ts.URL + "/gh/" + assetName},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: ts.URL + "/gh/SHA256SUMS.txt"},
				},
			})
		case "/mirror/v0.7.2/SHA256SUMS.txt":
			if mirrorFail {
				http.Error(w, "mirror unavailable", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(sumsTxt))
		case "/mirror/v0.7.2/" + assetName:
			_, _ = w.Write(archive)
		case "/gh/SHA256SUMS.txt":
			_, _ = w.Write([]byte(sumsTxt))
		case "/gh/" + assetName:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)

	dir := t.TempDir()
	exePath := filepath.Join(dir, "askify")
	origELF := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("askify-0.7.1-old")...)
	if err := os.WriteFile(exePath, origELF, 0o755); err != nil {
		t.Fatalf("write orig binary: %v", err)
	}

	env := updateEnv{
		currentVersion: "0.7.1",
		goos:           "linux",
		goarch:         "amd64",
		exePath:        exePath,
		httpClient:     ts.Client(),
		getenv:         func(string) string { return "" },
	}

	// 1. --check --json must not modify binary.
	var out, errBuf bytes.Buffer
	if err := runUpdateWithEnv(
		[]string{"--check", "--json", "--api-base", ts.URL},
		cliIO{out: &out, err: &errBuf},
		env,
	); err != nil {
		t.Fatalf("update --check failed: %v", err)
	}
	var checkRes updateResult
	if err := json.Unmarshal(out.Bytes(), &checkRes); err != nil {
		t.Fatalf("decode check JSON: %v", err)
	}
	if !checkRes.UpdateAvailable || checkRes.Updated || checkRes.LatestVersion != "0.7.2" {
		t.Fatalf("unexpected check result: %+v", checkRes)
	}
	afterCheck, _ := os.ReadFile(exePath)
	if !bytes.Equal(afterCheck, origELF) {
		t.Fatalf("--check must not touch executable")
	}

	// 2. Real update with failing mirror falls back to GitHub and replaces binary atomically.
	out.Reset()
	errBuf.Reset()
	if err := runUpdateWithEnv(
		[]string{"--json", "--api-base", ts.URL, "--download-base", ts.URL + "/mirror"},
		cliIO{out: &out, err: &errBuf},
		env,
	); err != nil {
		t.Fatalf("update with fallback failed: %v", err)
	}
	var updRes updateResult
	if err := json.Unmarshal(out.Bytes(), &updRes); err != nil {
		t.Fatalf("decode update JSON: %v", err)
	}
	if !updRes.Updated || updRes.Source != updateSourceGitHub {
		t.Fatalf("expected github fallback update, got %+v", updRes)
	}
	gotBytes, err := os.ReadFile(exePath)
	if err != nil || !bytes.Equal(gotBytes, newELF) {
		t.Fatalf("binary not replaced properly: err=%v len=%d", err, len(gotBytes))
	}

	// 3. When mirror is healthy, prefer mirror with --force.
	mirrorFail = false
	out.Reset()
	if err := runUpdateWithEnv(
		[]string{"--force", "--json", "--api-base", ts.URL, "--download-base", ts.URL + "/mirror"},
		cliIO{out: &out, err: &errBuf},
		env,
	); err != nil {
		t.Fatalf("update from mirror failed: %v", err)
	}
	var mirrorRes updateResult
	_ = json.Unmarshal(out.Bytes(), &mirrorRes)
	if !mirrorRes.Updated || mirrorRes.Source != updateSourceMirror {
		t.Fatalf("expected mirror source, got %+v", mirrorRes)
	}
}

func TestUpdateRejectsTamperedSHA256AndManagedNPM(t *testing.T) {
	t.Parallel()
	newELF := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("tampered")...)
	assetName := "askify_0.7.2_linux_amd64.tar.gz"
	archive := buildTestTarGz(t, "askify", newELF)

	var ts *httptest.Server
	ts = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/mudssky/askify/releases/latest":
			_ = json.NewEncoder(w).Encode(githubReleasePayload{
				TagName: "v0.7.2",
				Assets: []githubReleaseAsset{
					{Name: assetName, BrowserDownloadURL: ts.URL + "/gh/" + assetName},
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: ts.URL + "/gh/SHA256SUMS.txt"},
				},
			})
		case "/gh/SHA256SUMS.txt":
			_, _ = w.Write([]byte(strings.Repeat("0", 64) + "  " + assetName + "\n"))
		case "/gh/" + assetName:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)

	dir := t.TempDir()
	exePath := filepath.Join(dir, "askify")
	origELF := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("original")...)
	if err := os.WriteFile(exePath, origELF, 0o755); err != nil {
		t.Fatalf("write orig binary: %v", err)
	}

	env := updateEnv{
		currentVersion: "0.7.1",
		goos:           "linux",
		goarch:         "amd64",
		exePath:        exePath,
		httpClient:     ts.Client(),
		getenv:         func(string) string { return "" },
	}
	var out, errBuf bytes.Buffer
	err := runUpdateWithEnv([]string{"--api-base", ts.URL}, cliIO{out: &out, err: &errBuf}, env)
	if err == nil || !strings.Contains(err.Error(), "SHA256") {
		t.Fatalf("expected SHA256 mismatch error, got %v", err)
	}
	after, _ := os.ReadFile(exePath)
	if !bytes.Equal(after, origELF) {
		t.Fatalf("tampered archive must not overwrite original binary")
	}

	// Managed npm path must refuse without --force.
	npmDir := filepath.Join(dir, "node_modules", "@mudssky", "askify-linux-x64", "bin")
	if err := os.MkdirAll(npmDir, 0o755); err != nil {
		t.Fatalf("mkdir npm dir: %v", err)
	}
	npmExe := filepath.Join(npmDir, "askify")
	_ = os.WriteFile(npmExe, origELF, 0o755)
	env.exePath = npmExe
	err = runUpdateWithEnv([]string{"--api-base", ts.URL}, cliIO{out: &out, err: &errBuf}, env)
	if err == nil || !strings.Contains(err.Error(), "npm install -g @mudssky/askify@latest") {
		t.Fatalf("expected npm managed refusal error, got %v", err)
	}
}

func TestUpdateZipWindowsAndRootAlias(t *testing.T) {
	t.Parallel()
	winPE := append([]byte{'M', 'Z', 0x90, 0x00}, []byte("askify-win-test")...)
	zipBytes := buildTestZip(t, "askify.exe", winPE)
	extracted, err := extractCLIBinaryFromArchive(zipBytes, "askify_0.7.2_windows_amd64.zip", "windows")
	if err != nil || !bytes.Equal(extracted, winPE) {
		t.Fatalf("extract zip failed: err=%v len=%d", err, len(extracted))
	}
	if err := validateCLIBinaryHeader("windows", extracted); err != nil {
		t.Fatalf("validate PE header failed: %v", err)
	}

	// Verify `upgrade` alias is registered in Cobra root.
	var out, errBuf bytes.Buffer
	root := newRootCmd(cliIO{out: &out, err: &errBuf})
	root.SetArgs([]string{"upgrade", "--help"})
	if err := root.Execute(); err != nil {
		t.Fatalf("upgrade --help failed: %v", err)
	}
	if !strings.Contains(out.String(), "-check") && !strings.Contains(errBuf.String(), "-check") {
		t.Fatalf("expected -check in help output, out=%q err=%q", out.String(), errBuf.String())
	}
}

func TestUpdateExplicitProxyRoutingAndValidation(t *testing.T) {
	t.Parallel()
	newELF := append([]byte{0x7f, 'E', 'L', 'F'}, []byte("askify-0.7.4-via-proxy")...)
	assetName := "askify_0.7.4_linux_amd64.tar.gz"
	archive := buildTestTarGz(t, "askify", newELF)
	sumsTxt := sha256HexBytes(archive) + "  " + assetName + "\n"

	proxyHits := 0
	proxySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyHits++
		switch r.URL.Path {
		case "/repos/mudssky/askify/releases/latest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(githubReleasePayload{
				TagName: "v0.7.4",
				Assets: []githubReleaseAsset{
					{Name: "SHA256SUMS.txt", BrowserDownloadURL: "http://downloads.example.invalid/SHA256SUMS.txt"},
					{Name: assetName, BrowserDownloadURL: "http://downloads.example.invalid/" + assetName},
				},
			})
		case "/SHA256SUMS.txt":
			_, _ = w.Write([]byte(sumsTxt))
		case "/" + assetName:
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(proxySrv.Close)

	exePath := filepath.Join(t.TempDir(), "askify")
	if err := os.WriteFile(exePath, append([]byte{0x7f, 'E', 'L', 'F'}, []byte("old")...), 0o755); err != nil {
		t.Fatalf("write exe: %v", err)
	}

	env := updateEnv{
		currentVersion: "0.7.3",
		goos:           "linux",
		goarch:         "amd64",
		exePath:        exePath,
		getenv:         func(string) string { return "" },
	}

	// 1. Invalid proxy URL is rejected cleanly.
	err := runUpdateWithEnv([]string{"--proxy", "ftp://127.0.0.1:21", "--check"}, cliIO{out: &bytes.Buffer{}, err: &bytes.Buffer{}}, env)
	if err == nil || !strings.Contains(err.Error(), "--proxy") {
		t.Fatalf("expected invalid --proxy error, got %v", err)
	}

	// 2. Valid --proxy routes API + download requests through proxy and updates binary.
	var out, errBuf bytes.Buffer
	err = runUpdateWithEnv([]string{
		"--api-base", "http://api.example.invalid",
		"--proxy", proxySrv.URL,
		"--json",
	}, cliIO{out: &out, err: &errBuf}, env)
	if err != nil {
		t.Fatalf("update via --proxy failed: %v (stderr=%s)", err, errBuf.String())
	}
	var res updateResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil {
		t.Fatalf("decode json: %v (%s)", err, out.String())
	}
	if !res.Updated || res.LatestVersion != "0.7.4" || !strings.HasPrefix(res.Proxy, "flag (") {
		t.Fatalf("unexpected proxy update result: %+v", res)
	}
	if proxyHits != 3 {
		t.Fatalf("expected 3 proxied requests (release + sums + archive), got %d", proxyHits)
	}
}
