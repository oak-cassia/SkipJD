package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"text/template"

	"skipjd/internal/cmdutil"
	"skipjd/internal/config"
)

const launchdLabel = "com.skipjd.crawl"

type launchdTemplateData struct {
	Label      string
	BinaryPath string
	HomeDir    string
	LogPath    string
	Hour       int
	Minute     int
}

var launchdPlistTmpl = template.Must(template.New("launchd_plist").Parse(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>{{.Label}}</string>
  <key>ProgramArguments</key>
  <array>
    <string>{{.BinaryPath}}</string>
    <string>crawl</string>
    <string>--deadline</string>
    <string>2m</string>
  </array>
  <key>EnvironmentVariables</key>
  <dict>
    <key>SKIPJD_HOME</key>
    <string>{{.HomeDir}}</string>
  </dict>
  <key>StartCalendarInterval</key>
  <dict>
    <key>Hour</key>
    <integer>{{.Hour}}</integer>
    <key>Minute</key>
    <integer>{{.Minute}}</integer>
  </dict>
  <key>StandardOutPath</key>
  <string>{{.LogPath}}</string>
  <key>StandardErrorPath</key>
  <string>{{.LogPath}}</string>
  <key>RunAtLoad</key>
  <false/>
</dict>
</plist>
`))

func runSchedule(args []string) error {
	fs := flag.NewFlagSet("schedule", flag.ContinueOnError)
	hour := fs.Int("hour", 8, "daily crawl hour (0..23, local time)")
	minute := fs.Int("minute", 30, "daily crawl minute (0..59)")
	binaryFlag := fs.String("binary", "", "path to skipjd binary (default: auto-detect on PATH or current executable)")
	outFlag := fs.String("out", "", "write plist to this path instead of stdout (e.g. ~/Library/LaunchAgents/com.skipjd.crawl.plist)")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if *hour < 0 || *hour > 23 {
		return errors.New("--hour must be between 0 and 23")
	}
	if *minute < 0 || *minute > 59 {
		return errors.New("--minute must be between 0 and 59")
	}

	_, cancel := cmdutil.SetupContext(0)
	defer cancel()

	homeDir, err := config.DefaultHomeDir()
	if err != nil {
		return err
	}

	binPath, err := resolveBinaryPath(*binaryFlag)
	if err != nil {
		return err
	}

	logPath := filepath.Join(homeDir, "logs", "crawl.log")
	var buf bytes.Buffer
	if err = launchdPlistTmpl.Execute(&buf, launchdTemplateData{
		Label:      launchdLabel,
		BinaryPath: binPath,
		HomeDir:    homeDir,
		LogPath:    logPath,
		Hour:       *hour,
		Minute:     *minute,
	}); err != nil {
		return fmt.Errorf("render launchd plist: %w", err)
	}

	if *outFlag == "" {
		fmt.Print(buf.String())
		return nil
	}

	outPath, err := config.ExpandPath(*outFlag)
	if err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return fmt.Errorf("create plist dir: %w", err)
	}
	if err = os.MkdirAll(filepath.Dir(logPath), 0o755); err != nil {
		return fmt.Errorf("create log dir: %w", err)
	}
	if err = os.WriteFile(outPath, buf.Bytes(), 0o600); err != nil {
		return fmt.Errorf("write plist %s: %w", outPath, err)
	}

	fmt.Printf("wrote launchd plist: %s\n", outPath)
	fmt.Printf("로그 파일: %s\n", logPath)
	fmt.Printf("\n등록 명령:\n  launchctl unload %q 2>/dev/null || true\n  launchctl load %q\n", outPath, outPath)
	return nil
}

func resolveBinaryPath(flagVal string) (string, error) {
	if flagVal != "" {
		return config.ExpandPath(flagVal)
	}
	if p, err := exec.LookPath("skipjd"); err == nil {
		return p, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	return exe, nil
}
