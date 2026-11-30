package extract

import (
	"archive/zip"
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// argvScript writes a fake program that records its argv, one per line.
func argvScript(t *testing.T, name string) (script, argvFile string) {
	t.Helper()
	dir := t.TempDir()
	script = filepath.Join(dir, name)
	argvFile = filepath.Join(dir, "argv")
	body := "#!/bin/sh\nfor a in \"$@\"; do printf '%s\\n' \"$a\" >> '" + argvFile + "'; done\n" +
		"out=\"\"\nwhile [ \"$#\" -gt 0 ]; do if [ \"$1\" = \"--output\" ]; then shift; out=\"$1\"; fi; shift; done\n" +
		"[ -n \"$out\" ] && printf 'WEBVTT\\n\\n00:00:00.000 --> 00:00:02.000\\nhi\\n' > \"$(dirname \"$out\")/v.en.vtt\"\nexit 0\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	return script, argvFile
}

func TestVideoURLValidation(t *testing.T) {
	for _, bad := range []string{"--config-locations=/tmp/x.mp4", "-o/tmp/x.mp4", "vimeo.com/1", "file:///tmp/a.mp4", "ftp://vimeo.com/1", "https:///a.mp4", ""} {
		if IsVideoTranscriptCandidateURL(bad) {
			t.Errorf("candidate(%q) = true, want false", bad)
		}
	}
	if !IsVideoTranscriptCandidateURL("http://cdn.example.com/a.mp4") {
		t.Error("http mp4 should be a candidate")
	}
}

func TestYTDLPRejectsOptionLikeURL(t *testing.T) {
	script, argv := argvScript(t, "yt-dlp")
	defer setYTDLPCommandForTest(script)()
	bad := "--config-locations=/tmp/x.mp4"
	if _, err := ExtractVideoTranscript(context.Background(), bad); err == nil {
		t.Fatal("video: expected rejection")
	}
	if _, err := extractYouTubeTranscriptWithYTDLP(context.Background(), bad); err == nil {
		t.Fatal("youtube: expected rejection")
	}
	if _, err := New(Config{}).Extract(context.Background(), Input{URL: bad}); err == nil {
		// whichever path handles it, yt-dlp must not have seen it
		t.Log("extractor accepted via link provider")
	}
	if _, err := os.Stat(argv); err == nil {
		b, _ := os.ReadFile(argv)
		t.Fatalf("yt-dlp was invoked: %s", b)
	}
}

func TestYTDLPSeparatesURLWithDoubleDash(t *testing.T) {
	script, argv := argvScript(t, "yt-dlp")
	defer setYTDLPCommandForTest(script)()
	if _, err := ExtractVideoTranscript(context.Background(), "https://vimeo.com/123"); err != nil {
		t.Fatal(err)
	}
	if _, err := extractYouTubeTranscriptWithYTDLP(context.Background(), "https://youtu.be/abc"); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(argv)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	for _, u := range []string{"https://vimeo.com/123", "https://youtu.be/abc"} {
		for i, l := range lines {
			if l == u && (i == 0 || lines[i-1] != "--") {
				t.Errorf("%s not preceded by --: %v", u, lines)
			}
		}
	}
}

func TestTesseractPathNeverOption(t *testing.T) {
	script, argv := argvScript(t, "tesseract")
	dir := t.TempDir()
	img := filepath.Join(dir, "-evil.png")
	if err := os.WriteFile(img, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cwd, _ := os.Getwd()
	defer os.Chdir(cwd)
	os.Chdir(dir)
	// fake prints nothing, so Recognize errors; we only inspect argv.
	_, _, _ = TesseractOCR{Command: script}.Recognize(context.Background(), "-evil.png")
	b, _ := os.ReadFile(argv)
	first := strings.Split(string(b), "\n")[0]
	if strings.HasPrefix(first, "-") || !filepath.IsAbs(first) {
		t.Fatalf("image arg %q can be read as an option", first)
	}
}

func TestYouTubeResponseReadIsCapped(t *testing.T) {
	huge := strings.Repeat("a", maxYouTubeResponseBytes+4096)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(huge))
	}))
	defer srv.Close()
	restore := setYouTubeBaseURLsForTest(srv.URL+"/watch?v=%s", srv.URL+"/oembed?v=%s")
	defer restore()
	defer setYTDLPCommandForTest(filepath.Join(t.TempDir(), "missing"))()
	_, _, _, _, err := fetchYouTubeWatchTranscript(context.Background(), &http.Client{Timeout: 10 * time.Second}, "abc", "")
	if err == nil || !strings.Contains(err.Error(), "no youtube caption track") {
		t.Fatalf("err = %v", err)
	}
}

func TestReadZipFileCapsEntry(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("word/document.xml")
	w.Write(bytes.Repeat([]byte("a"), maxDOCXEntryBytes+1))
	zw.Close()
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readZipFile(zr, "word/document.xml"); err == nil {
		t.Fatal("expected oversized entry to be rejected")
	}
}
