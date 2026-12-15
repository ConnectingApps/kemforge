package main

import (
	"strings"
	"testing"
)

func TestPrintFormattedManual(t *testing.T) {
	md := "# KemForge\n## Usage\n### Sub\n`inline` text\n```\ncode line\n\n```\n---\n| Option | Description |\n| --- | --- |\n| -v | Verbose |\n- item\n"
	out := captureStdout(t, func() { PrintFormattedManual(md) })
	for _, want := range []string{
		"# KemForge Manual", // main header marker
		"USAGE\n=====",
		"Sub\n---",
		"inline text",
		"    code line",
		strings.Repeat("*", 80),
		"OPTION",
		"-v                             Verbose",
		"- item",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "| --- |") {
		t.Error("table separator should be skipped")
	}
}

func TestPrintFormattedManualEmbedded(t *testing.T) {
	out := captureStdout(t, func() { PrintFormattedManual(manualContent) })
	if !strings.Contains(out, "MANUAL") || len(out) < 1000 {
		t.Errorf("embedded manual output too short: %d bytes", len(out))
	}
}
