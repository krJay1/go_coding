package main

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/smtp"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	ToEmail         string
	Days            int
	Priority        string
	WorkDir         string
	SMTPHost        string
	SMTPPort        string
	SMTPUsername    string
	SMTPPassword    string
	SMTPFrom        string
	InsecureSkipTLS bool
}

type State struct {
	Service  string `json:"service"`
	Days     int    `json:"days"`
	Priority string `json:"priority"`
}

var redactionPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(bearer\s+)[A-Za-z0-9._\-~+/=]+`),
	regexp.MustCompile(`(?i)((?:token|secret|api_key|apikey|password|authorization)=)[^"&,\s]+`),
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadDotEnv(".env"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("load .env: %w", err)
	}

	cfg, err := loadConfig()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(cfg.WorkDir, 0o700); err != nil {
		return fmt.Errorf("create work dir: %w", err)
	}

	statePath := filepath.Join(cfg.WorkDir, "state.json")
	prevState := loadState(statePath)

	reader := bufio.NewReader(os.Stdin)
	service, days, priority, err := promptWithDefaults(reader, cfg, prevState)
	if err != nil {
		return err
	}

	stamp := time.Now().UTC().Format("20060102-150405")
	safeUnit := sanitizeFilename(service)
	rawPath := filepath.Join(cfg.WorkDir, fmt.Sprintf("%s-%dd.jsonl", safeUnit, days))
	archivePath := filepath.Join(cfg.WorkDir, fmt.Sprintf("%s-%dd-%s.tar.gz", safeUnit, days, stamp))

	defer func() {
		_ = os.Remove(rawPath)
		_ = os.Remove(archivePath)
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	fmt.Printf("Exporting %d days of '%s' logs (%s) from journald...\n", days, service, priority)
	lineCount, err := exportJournalRedacted(ctx, service, days, priority, rawPath)
	if err != nil {
		return err
	}
	if lineCount == 0 {
		return fmt.Errorf("no log entries found for %s in the last %d days", service, days)
	}

	fmt.Printf("Compressing %d log lines into %s...\n", lineCount, filepath.Base(archivePath))
	if err := createTarGz(archivePath, filepath.Base(rawPath), rawPath); err != nil {
		return err
	}

	info, err := os.Stat(archivePath)
	if err != nil {
		return err
	}

	fmt.Printf("Sending archive (%d bytes) to %s...\n", info.Size(), cfg.ToEmail)
	subject := fmt.Sprintf("[FirstDemat Logs] %s (%dd, %s)", service, days, time.Now().UTC().Format("2006-01-02"))
	body := fmt.Sprintf(
		"Attached are the redacted journald logs for %s.\n\nWindow: last %d days\nPriority: %s\nEntries: %d\nArchive: %s\n",
		service, days, priority, lineCount, filepath.Base(archivePath),
	)

	if err := sendEmailWithAttachment(cfg, subject, body, archivePath); err != nil {
		return err
	}

	if err := saveState(statePath, State{
		Service:  service,
		Days:     days,
		Priority: priority,
	}); err != nil {
		fmt.Fprintf(os.Stderr, "warning: sent email, but failed to save state: %v\n", err)
	}

	fmt.Println("Done. Defaults saved and temporary files cleaned up.")
	return nil
}

func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		val = strings.TrimSpace(val)
		val = strings.Trim(val, `"'`)

		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
	return scanner.Err()
}

func loadConfig() (Config, error) {
	days := 7
	if raw := strings.TrimSpace(os.Getenv("LOG_DAYS")); raw != "" {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			return Config{}, fmt.Errorf("invalid LOG_DAYS: %q", raw)
		}
		days = v
	}

	prio := strings.TrimSpace(os.Getenv("LOG_PRIORITY"))
	if prio == "" {
		prio = "err"
	}

	workDir := strings.TrimSpace(os.Getenv("LOG_WORK_DIR"))
	if workDir == "" {
		workDir = "/tmp/logship"
	}

	cfg := Config{
		ToEmail:         strings.TrimSpace(os.Getenv("LOG_TO_EMAIL")),
		Days:            days,
		Priority:        prio,
		WorkDir:         workDir,
		SMTPHost:        strings.TrimSpace(os.Getenv("SMTP_HOST")),
		SMTPPort:        strings.TrimSpace(os.Getenv("SMTP_PORT")),
		SMTPUsername:    strings.TrimSpace(os.Getenv("SMTP_USERNAME")),
		SMTPPassword:    os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:        strings.TrimSpace(os.Getenv("SMTP_FROM")),
		InsecureSkipTLS: strings.EqualFold(strings.TrimSpace(os.Getenv("SMTP_INSECURE_SKIP_VERIFY")), "true"),
	}

	if cfg.ToEmail == "" {
		return Config{}, errors.New("LOG_TO_EMAIL is required in .env")
	}
	if cfg.SMTPHost == "" || cfg.SMTPPort == "" {
		return Config{}, errors.New("SMTP_HOST and SMTP_PORT are required in .env")
	}
	if cfg.SMTPFrom == "" {
		cfg.SMTPFrom = cfg.SMTPUsername
	}
	if cfg.SMTPFrom == "" {
		return Config{}, errors.New("SMTP_FROM is required in .env")
	}
	return cfg, nil
}

func loadState(path string) State {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	var st State
	_ = json.Unmarshal(data, &st)
	return st
}

func saveState(path string, st State) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func promptWithDefaults(reader *bufio.Reader, cfg Config, st State) (service string, days int, priority string, err error) {
	defService := st.Service
	if defService == "" {
		defService = "trading-api.service"
	}
	defDays := st.Days
	if defDays <= 0 {
		defDays = cfg.Days
	}
	defPrio := st.Priority
	if defPrio == "" {
		defPrio = cfg.Priority
	}

	service, err = promptLine(reader, fmt.Sprintf("Service [%s] (Enter to keep): ", defService), defService)
	if err != nil {
		return "", 0, "", err
	}

	daysStr, err := promptLine(reader, fmt.Sprintf("Days of logs [%d] (Enter to keep): ", defDays), strconv.Itoa(defDays))
	if err != nil {
		return "", 0, "", err
	}
	days, err = strconv.Atoi(strings.TrimSpace(daysStr))
	if err != nil || days <= 0 {
		return "", 0, "", fmt.Errorf("invalid days value: %q", daysStr)
	}

	priority, err = promptLine(reader, fmt.Sprintf("Priority [%s] (Enter to keep): ", defPrio), defPrio)
	if err != nil {
		return "", 0, "", err
	}
	return service, days, priority, nil
}

func promptLine(reader *bufio.Reader, label, fallback string) (string, error) {
	fmt.Print(label)
	line, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	val := strings.TrimSpace(line)
	if val == "" {
		return fallback, nil
	}
	return val, nil
}

func exportJournalRedacted(ctx context.Context, service string, days int, priority, outPath string) (int, error) {
	since := fmt.Sprintf("%d days ago", days)
	args := []string{"-u", service, "--since", since, "-o", "json", "--no-pager"}
	if priority != "" && priority != "all" {
		args = append(args, "-p", priority)
	}

	cmd := exec.CommandContext(ctx, "journalctl", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return 0, err
	}

	var stderrBuf bytes.Buffer
	cmd.Stderr = &stderrBuf

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("start journalctl: %w", err)
	}

	outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		_ = cmd.Wait()
		return 0, err
	}

	writer := bufio.NewWriter(outFile)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	lines := 0
	for scanner.Scan() {
		line := redactLine(scanner.Text())
		if _, err := writer.WriteString(line + "\n"); err != nil {
			_ = outFile.Close()
			_ = cmd.Wait()
			return 0, err
		}
		lines++
	}
	scanErr := scanner.Err()

	if err := writer.Flush(); err != nil {
		_ = outFile.Close()
		_ = cmd.Wait()
		return 0, err
	}
	if err := outFile.Close(); err != nil {
		_ = cmd.Wait()
		return 0, err
	}

	waitErr := cmd.Wait()
	if scanErr != nil {
		return 0, fmt.Errorf("read journalctl output: %w", scanErr)
	}
	if waitErr != nil {
		return 0, fmt.Errorf("journalctl failed: %w (%s)", waitErr, strings.TrimSpace(stderrBuf.String()))
	}
	return lines, nil
}

func redactLine(line string) string {
	out := line
	for _, re := range redactionPatterns {
		out = re.ReplaceAllString(out, `${1}[REDACTED]`)
	}
	return out
}

func createTarGz(archivePath, entryName, srcPath string) error {
	srcFile, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer srcFile.Close()

	info, err := srcFile.Stat()
	if err != nil {
		return err
	}

	outFile, err := os.OpenFile(archivePath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer outFile.Close()

	gzw := gzip.NewWriter(outFile)
	defer gzw.Close()

	tw := tar.NewWriter(gzw)
	defer tw.Close()

	hdr := &tar.Header{
		Name:    entryName,
		Mode:    0o600,
		Size:    info.Size(),
		ModTime: time.Now().UTC(),
	}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.Copy(tw, srcFile)
	return err
}

func sendEmailWithAttachment(cfg Config, subject, body, attachmentPath string) error {
	data, err := os.ReadFile(attachmentPath)
	if err != nil {
		return err
	}

	filename := filepath.Base(attachmentPath)
	boundary := "logship-boundary-7d"

	var msg bytes.Buffer
	msg.WriteString(fmt.Sprintf("From: %s\r\n", cfg.SMTPFrom))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", cfg.ToEmail))
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", subject))
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=%s\r\n\r\n", boundary))

	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n")
	msg.WriteString(body + "\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: application/gzip\r\n")
	msg.WriteString("Content-Transfer-Encoding: base64\r\n")
	msg.WriteString(fmt.Sprintf("Content-Disposition: attachment; filename=\"%s\"\r\n\r\n", filename))

	encoded := base64.StdEncoding.EncodeToString(data)
	for i := 0; i < len(encoded); i += 76 {
		end := i + 76
		if end > len(encoded) {
			end = len(encoded)
		}
		msg.WriteString(encoded[i:end] + "\r\n")
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", boundary))

	addr := net.JoinHostPort(cfg.SMTPHost, cfg.SMTPPort)
	client, err := smtp.Dial(addr)
	if err != nil {
		return fmt.Errorf("smtp dial: %w", err)
	}
	defer client.Close()

	if ok, _ := client.Extension("STARTTLS"); ok {
		tlsCfg := &tls.Config{
			ServerName:         cfg.SMTPHost,
			InsecureSkipVerify: cfg.InsecureSkipTLS,
		}
		if err := client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("smtp starttls: %w", err)
		}
	}

	if cfg.SMTPUsername != "" {
		auth := smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return fmt.Errorf("smtp auth: %w", err)
		}
	}

	if err := client.Mail(cfg.SMTPFrom); err != nil {
		return err
	}
	if err := client.Rcpt(cfg.ToEmail); err != nil {
		return err
	}

	wc, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := wc.Write(msg.Bytes()); err != nil {
		_ = wc.Close()
		return err
	}
	if err := wc.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func sanitizeFilename(name string) string {
	var b strings.Builder
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
