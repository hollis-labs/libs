package extract

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

// OCR recognizes text in an image file. It is the port through which this
// package shells out to an OCR engine, so the module itself stays portable:
// [TesseractOCR] is the default engine, [AppleVisionOCR] is used first on macOS
// by [DefaultOCR], and an application may supply any other implementation.
type OCR interface {
	// Recognize returns the text found in the image at path and the name of the
	// engine that produced it. An engine that finds no text returns an error.
	Recognize(ctx context.Context, path string) (text, engine string, err error)
}

// DefaultOCR is the engine chain used when no OCR is configured: Apple Vision
// first on macOS, then Tesseract found on PATH.
func DefaultOCR() OCR {
	if runtime.GOOS == "darwin" {
		return OCRChain{AppleVisionOCR{}, TesseractOCR{}}
	}
	return TesseractOCR{}
}

// OCRChain tries each engine in order and returns the first text recognized.
// When every engine fails, the error of the last one is returned.
type OCRChain []OCR

// Recognize implements [OCR].
func (c OCRChain) Recognize(ctx context.Context, path string) (string, string, error) {
	err := errors.New("no OCR engine configured")
	for _, engine := range c {
		if engine == nil {
			continue
		}
		var text, name string
		text, name, err = engine.Recognize(ctx, path)
		if err == nil {
			return text, name, nil
		}
	}
	return "", "", err
}

const defaultTesseractCommand = "tesseract"

// TesseractOCR runs the Tesseract OCR engine as a subprocess.
type TesseractOCR struct {
	// Command is the program to run. Empty means: probe every PATH entry (and
	// common system locations) for a "tesseract" that identifies as the OCR
	// engine, since another program of that name can shadow it on PATH. A
	// non-empty Command is used as given and a missing one fails.
	Command string
}

// Recognize implements [OCR].
func (t TesseractOCR) Recognize(ctx context.Context, path string) (string, string, error) {
	bin, err := t.resolve()
	if err != nil {
		return "", "", fmt.Errorf("tesseract unavailable: %w", err)
	}
	// tesseract takes "imagename outputbase" and is not guaranteed to honour
	// "--", so make a dash-leading path unambiguous by absolutizing it.
	arg := path
	if abs, aerr := filepath.Abs(path); aerr == nil {
		arg = abs
	} else if strings.HasPrefix(path, "-") {
		arg = "./" + path
	}
	cmd := exec.CommandContext(ctx, bin, arg, "stdout")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return "", "", fmt.Errorf("run tesseract: %s", summarizeTesseractFailure(path, strings.TrimSpace(stderr.String()), err))
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", "", fmt.Errorf("tesseract produced no text")
	}
	return text, "tesseract", nil
}

func (t TesseractOCR) resolve() (string, error) {
	if command := strings.TrimSpace(t.Command); command != "" {
		return exec.LookPath(command)
	}
	dirs := append(filepath.SplitList(os.Getenv("PATH")), "/usr/bin", "/usr/local/bin")
	seen := map[string]bool{}
	for _, dir := range dirs {
		if dir == "" || seen[dir] {
			continue
		}
		seen[dir] = true
		candidate := filepath.Join(dir, defaultTesseractCommand)
		if isTesseractOCR(candidate) {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("no Tesseract OCR engine found (a different %q may be shadowing it on PATH)", defaultTesseractCommand)
}

var tesseractOCRVersion = regexp.MustCompile(`(?m)^tesseract \d`)

func isTesseractOCR(candidate string) bool {
	info, err := os.Stat(candidate)
	if err != nil || info.IsDir() {
		return false
	}
	out, err := exec.Command(candidate, "--version").CombinedOutput()
	return err == nil && tesseractOCRVersion.Match(out)
}

func summarizeTesseractFailure(path, stderr string, fallback error) string {
	msg := strings.TrimSpace(stderr)
	if msg == "" && fallback != nil {
		msg = fallback.Error()
	}
	if strings.Contains(msg, "image file not found") && fileExists(path) {
		return "local tesseract cannot read image files on this machine"
	}
	return msg
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

// AppleVisionOCR runs the macOS Vision framework through a short Swift script.
type AppleVisionOCR struct {
	// SwiftCommand is the swift interpreter; empty means "swift" on PATH.
	SwiftCommand string
}

// Recognize implements [OCR].
func (a AppleVisionOCR) Recognize(ctx context.Context, path string) (string, string, error) {
	swift := strings.TrimSpace(a.SwiftCommand)
	if swift == "" {
		swift = "swift"
	}
	bin, err := exec.LookPath(swift)
	if err != nil {
		return "", "", fmt.Errorf("apple vision swift unavailable: %w", err)
	}
	script, err := os.CreateTemp("", "extract-apple-vision-ocr-*.swift")
	if err != nil {
		return "", "", fmt.Errorf("create apple vision script: %w", err)
	}
	defer os.Remove(script.Name())
	if _, err := script.WriteString(appleVisionOCRScript); err != nil {
		_ = script.Close()
		return "", "", fmt.Errorf("write apple vision script: %w", err)
	}
	if err := script.Close(); err != nil {
		return "", "", fmt.Errorf("write apple vision script: %w", err)
	}
	// As for Tesseract: an absolute path, so a dash-leading name is never read as
	// an option by swift.
	arg := path
	if abs, aerr := filepath.Abs(path); aerr == nil {
		arg = abs
	} else if strings.HasPrefix(path, "-") {
		arg = "./" + path
	}
	cmd := exec.CommandContext(ctx, bin, script.Name(), arg)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", "", fmt.Errorf("run apple vision ocr: %s", msg)
	}
	text := strings.TrimSpace(stdout.String())
	if text == "" {
		return "", "", fmt.Errorf("apple vision produced no text")
	}
	return text, "apple_vision", nil
}

const appleVisionOCRScript = `import Foundation
import Vision
import AppKit
let path = CommandLine.arguments[1]
guard let image = NSImage(contentsOfFile: path) else { fputs("load failed\n", stderr); exit(1) }
guard let tiff = image.tiffRepresentation, let bitmap = NSBitmapImageRep(data: tiff), let cg = bitmap.cgImage else { fputs("cg failed\n", stderr); exit(1) }
let request = VNRecognizeTextRequest()
request.recognitionLevel = .accurate
let handler = VNImageRequestHandler(cgImage: cg, options: [:])
do { try handler.perform([request]) } catch { fputs("vision failed: \(error)\n", stderr); exit(1) }
let texts = (request.results ?? []).compactMap { $0.topCandidates(1).first?.string }
print(texts.joined(separator: "\n"))`
