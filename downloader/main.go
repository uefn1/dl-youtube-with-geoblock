package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	videoURL := strings.TrimSpace(os.Getenv("VIDEO_URL"))
	proxyURL := strings.TrimSpace(os.Getenv("PROXY_URL"))
	if videoURL == "" {
		fmt.Fprintln(os.Stderr, "ERROR: VIDEO_URL is required")
		os.Exit(2)
	}
	if proxyURL == "" {
		fmt.Fprintln(os.Stderr, "ERROR: PROXY_URL is required")
		os.Exit(2)
	}

	cookieArgs, cleanup, err := prepareCookies(os.Getenv("YOUTUBE_COOKIES"))
	if err != nil {
		fmt.Fprintf(os.Stderr, "ERROR: preparing YouTube cookies: %v\n", err)
		os.Exit(1)
	}
	defer cleanup()

	args := append([]string{}, cookieArgs...)
	args = append(args,
		"--continue",
		"--impersonate", "chrome",
		"--extractor-args", "youtube:player_client=default,-tv,-web_embedded",
		"--remote-components", "ejs:github",
		"--proxy", proxyURL,
		"--geo-bypass-country", "BR",
		"--xff", "BR",
		"--sleep-interval", "5",
		"-f", "bestvideo+bestaudio/best",
		"--merge-output-format", "mp4",
		"--remux-video", "mp4",
		"-o", "%(title)s.%(ext)s",
		videoURL,
	)

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	done := make(chan struct{})
	go func() {
		select {
		case s := <-sig:
			fmt.Fprintf(os.Stderr, "\nReceived %s; stopping downloader.\n", s)
			close(done)
		case <-done:
		}
	}()

	attempt := 0
	for {
		select {
		case <-done:
			os.Exit(130)
		default:
		}

		attempt++
		fmt.Printf("\n===== Go download controller: attempt #%d =====\n", attempt)
		cmd := exec.Command("yt-dlp", args...)
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.Stdin = os.Stdin

		err := cmd.Run()
		if err == nil {
			fmt.Println("Download completed successfully.")
			return
		}

		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			fmt.Printf("yt-dlp attempt #%d failed (exit code: %d). Retrying in 3 seconds...\n", attempt, exitErr.ExitCode())
		} else {
			fmt.Printf("Could not start yt-dlp on attempt #%d: %v. Retrying in 3 seconds...\n", attempt, err)
		}

		select {
		case <-done:
			os.Exit(130)
		case <-time.After(3 * time.Second):
		}
	}
}

func prepareCookies(cookies string) ([]string, func(), error) {
	if strings.TrimSpace(cookies) == "" {
		fmt.Println("YOUTUBE_COOKIES secret is not set; trying without cookies.")
		return nil, func() {}, nil
	}

	dir := os.Getenv("RUNNER_TEMP")
	if dir == "" {
		dir = os.TempDir()
	}
	path := filepath.Join(dir, "youtube-cookies.txt")
	if err := os.WriteFile(path, []byte(cookies), 0600); err != nil {
		return nil, func() {}, err
	}
	fmt.Println("Using YouTube cookies from GitHub Actions secret.")
	return []string{"--cookies", path}, func() { _ = os.Remove(path) }, nil
}
