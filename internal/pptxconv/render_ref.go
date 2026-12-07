package pptxconv

import (
	"context"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/neyasbltb88/figbridge/internal/htmlconv"
)

func renderSlideReferences(ctx context.Context, absPPTX, outDir string, frameRefs []htmlconv.FrameRef, slideIndices []int) (usedRenderer string, warn string) {
	if len(frameRefs) == 0 || len(frameRefs) != len(slideIndices) {
		return "", ""
	}
	framesDir := filepath.Join(outDir, "frames")
	if err := os.MkdirAll(framesDir, 0755); err != nil {
		return "", fmt.Sprintf("create frames dir: %v", err)
	}

	if runtime.GOOS == "windows" {
		if err := exportWithPowerPointCOM(ctx, absPPTX, framesDir, frameRefs, slideIndices); err == nil {
			// Populate fr.File for all exported slides.
			exported := 0
			for i := range frameRefs {
				rel := fmt.Sprintf("frames/%02d-%s.png", slideIndices[i], slug(frameRefs[i].Title, "slide"))
				if _, statErr := os.Stat(filepath.Join(outDir, filepath.FromSlash(rel))); statErr == nil {
					frameRefs[i].File = rel
					exported++
				}
			}
			if exported > 0 {
				return "powerpoint", ""
			}
		}
	}

	if soffice := findSoffice(); soffice != "" {
		if err := exportWithLibreOffice(ctx, soffice, absPPTX, outDir, framesDir, frameRefs, slideIndices); err == nil {
			return "libreoffice", ""
		}
	}

	return "", "no slide renderer available (PowerPoint/LibreOffice not found or export failed) — frames/ references skipped"
}

func exportWithPowerPointCOM(ctx context.Context, absPPTX, framesDir string, frameRefs []htmlconv.FrameRef, slideIndices []int) error {
	rCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	var items []string
	for i := range frameRefs {
		name := fmt.Sprintf("%02d-%s.png", slideIndices[i], slug(frameRefs[i].Title, "slide"))
		outPNG := filepath.Join(framesDir, name)
		w := int(math.Max(1, math.Round(frameRefs[i].W)))
		h := int(math.Max(1, math.Round(frameRefs[i].H)))
		items = append(items, fmt.Sprintf("@{Idx=%d; Out=%s; W=%d; H=%d}",
			slideIndices[i], psSingleQuote(outPNG), w, h))
	}

	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$pp = $null
$pres = $null
try {
    $pp = New-Object -ComObject PowerPoint.Application
    $pres = $pp.Presentations.Open(%s, $true, $false, $false)
    $jobs = @(%s)
    foreach ($j in $jobs) {
        $pres.Slides.Item($j.Idx).Export($j.Out, 'PNG', $j.W, $j.H)
    }
} finally {
    if ($pres -ne $null) {
        try { $pres.Close() } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($pres)
    }
    if ($pp -ne $null) {
        try { $pp.Quit() } catch {}
        [void][System.Runtime.InteropServices.Marshal]::ReleaseComObject($pp)
    }
}`, psSingleQuote(absPPTX), strings.Join(items, ", "))

	cmd := exec.CommandContext(rCtx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("powerpoint com export: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func psSingleQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func findSoffice() string {
	if p, err := exec.LookPath("soffice"); err == nil {
		return p
	}
	candidates := []string{
		`C:\Program Files\LibreOffice\program\soffice.exe`,
		`C:\Program Files (x86)\LibreOffice\program\soffice.exe`,
		`/Applications/LibreOffice.app/Contents/MacOS/soffice`,
		`/usr/bin/soffice`,
	}
	for _, c := range candidates {
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return ""
}

func exportWithLibreOffice(ctx context.Context, soffice, absPPTX, outDir, framesDir string, frameRefs []htmlconv.FrameRef, slideIndices []int) error {
	rCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	tmpDir := filepath.Join(outDir, ".lo-export")
	if err := os.MkdirAll(tmpDir, 0755); err != nil {
		return err
	}
	defer os.RemoveAll(tmpDir)

	cmd := exec.CommandContext(rCtx, soffice, "--headless", "--convert-to", "png", "--outdir", tmpDir, absPPTX)
	if err := cmd.Run(); err != nil {
		return err
	}

	// LibreOffice --convert-to png outputs <base>.png for single-slide or <base>_1.png etc.
	base := strings.TrimSuffix(filepath.Base(absPPTX), filepath.Ext(absPPTX))
	single := filepath.Join(tmpDir, base+".png")
	if len(slideIndices) == 1 && slideIndices[0] == 1 {
		if data, err := os.ReadFile(single); err == nil {
			rel := fmt.Sprintf("frames/%02d-%s.png", slideIndices[0], slug(frameRefs[0].Title, "slide"))
			if err := os.WriteFile(filepath.Join(outDir, filepath.FromSlash(rel)), data, 0644); err == nil {
				frameRefs[0].File = rel
				return nil
			}
		}
	}

	// If pdftoppm is available, convert via PDF for multi-slide decks.
	pdftoppm, err := exec.LookPath("pdftoppm")
	if err != nil {
		return fmt.Errorf("libreoffice multi-slide png export requires pdftoppm")
	}
	pdfCmd := exec.CommandContext(rCtx, soffice, "--headless", "--convert-to", "pdf", "--outdir", tmpDir, absPPTX)
	if err := pdfCmd.Run(); err != nil {
		return err
	}
	pdfPath := filepath.Join(tmpDir, base+".pdf")
	for i, idx := range slideIndices {
		prefix := filepath.Join(tmpDir, fmt.Sprintf("slide-%d", idx))
		ppmCmd := exec.CommandContext(rCtx, pdftoppm, "-png", "-f", strconv.Itoa(idx), "-l", strconv.Itoa(idx), "-singlefile", pdfPath, prefix)
		if err := ppmCmd.Run(); err != nil {
			continue
		}
		if data, err := os.ReadFile(prefix + ".png"); err == nil {
			rel := fmt.Sprintf("frames/%02d-%s.png", idx, slug(frameRefs[i].Title, "slide"))
			if err := os.WriteFile(filepath.Join(outDir, filepath.FromSlash(rel)), data, 0644); err == nil {
				frameRefs[i].File = rel
			}
		}
	}
	_ = framesDir
	return nil
}
