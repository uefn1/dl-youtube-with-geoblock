package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"net"
	"net/http"
	"net/url"
	"encoding/json"
	"io"
	"golang.org/x/net/proxy"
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

	proxyAttempt := 0
	for {
		proxyAttempt++
		if err := verifyProxy(proxyURL); err == nil {
			break
		} else {
			fmt.Fprintf(os.Stderr, "Proxy verification attempt #%d failed: %v. Retrying immediately (0-second delay)...\n", proxyAttempt, err)
			time.Sleep(0)
		}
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
		"--retries", "infinite",
		"--fragment-retries", "infinite",
		"--extractor-retries", "infinite",
		"--file-access-retries", "infinite",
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
			fmt.Printf("yt-dlp attempt #%d failed (exit code: %d). Retrying immediately (0-second delay)...\n", attempt, exitErr.ExitCode())
		} else {
			fmt.Printf("Could not start yt-dlp on attempt #%d: %v. Retrying immediately (0-second delay)...\n", attempt, err)
		}

		select {
		case <-done:
			os.Exit(130)
		case <-done:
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

func verifyProxy(rawProxyURL string) error {
	fmt.Println("Proxy verification: using native Go networking (no curl)")
	parsed, err := url.Parse(rawProxyURL)
	if err != nil {
		return fmt.Errorf("invalid proxy URL: %w", err)
	}

	transport := &http.Transport{}
	switch strings.ToLower(parsed.Scheme) {
	case "socks5", "socks5h":
		var auth *proxy.Auth
		if parsed.User != nil {
			password, _ := parsed.User.Password()
			auth = &proxy.Auth{User: parsed.User.Username(), Password: password}
		}
		dialer, err := proxy.SOCKS5("tcp", parsed.Host, auth, proxy.Direct)
		if err != nil {
			return fmt.Errorf("create SOCKS5 dialer: %w", err)
		}
		if contextDialer, ok := dialer.(proxy.ContextDialer); ok {
			transport.DialContext = contextDialer.DialContext
		} else {
			transport.Dial = dialer.Dial
		}
	case "http", "https":
		transport.Proxy = http.ProxyURL(parsed)
	default:
		return fmt.Errorf("unsupported proxy scheme %q", parsed.Scheme)
	}
	defer transport.CloseIdleConnections()

	client := &http.Client{Transport: transport}
	fmt.Println("--- Connecting through proxy and retrieving exit IP ---")
	ip, err := getText(client, "https://api.ipify.org")
	if err != nil {
		return fmt.Errorf("retrieve exit IP through proxy: %w", err)
	}
	ip = strings.TrimSpace(ip)
	if net.ParseIP(ip) == nil {
		return fmt.Errorf("proxy returned an invalid IP address: %q", ip)
	}
	fmt.Printf("Proxy exit IP: %s\n", ip)

	fmt.Println("--- Looking up country through the same proxy (best effort) ---")
	body, err := getText(client, "https://ipinfo.io/"+url.PathEscape(ip)+"/json")
	if err != nil {
		fmt.Printf("WARNING: country lookup failed; continuing with verified exit IP: %v\n", err)
		return nil
	}
	var info struct {
		IP      string `json:"ip"`
		Country string `json:"country"`
		Org     string `json:"org"`
	}
	if err := json.Unmarshal([]byte(body), &info); err != nil {
		fmt.Printf("WARNING: could not parse country lookup response; continuing: %v\n", err)
		return nil
	}
	if info.IP != "" && info.IP != ip {
		fmt.Printf("WARNING: IP lookup mismatch: expected %s, received %s\n", ip, info.IP)
		return nil
	}
	fmt.Printf("Verified proxy IP: %s | Country: %s | Org: %s\n", ip, info.Country, info.Org)
	if info.Country != "BR" {
		fmt.Println("WARNING: Exit country is not Brazil; BR-restricted videos may not be accessible.")
	}
	return nil
}

func getText(client *http.Client, target string) (string, error) {
	req, err := http.NewRequest(http.MethodGet, target, nil)
	if err != nil {
		return "", err
	}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return "", fmt.Errorf("HTTP status %s", resp.Status)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
