package main

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

var (
	ansiColorRe  = regexp.MustCompile(`\x1B\[[0-9;]*[A-Za-z]`)
	ansiOscRe    = regexp.MustCompile(`\x1B\][^\x07]*\x07`)
	ansiSingleRe = regexp.MustCompile(`\x1B[^\[\]][^\x1B]?`)
	statsRe      = regexp.MustCompile(`(?m)\[\s*(Prompt|Generation|t/s).*\]`)
)

const promptMarker = "> "

func stripAnsi(s string) string {
	s = ansiColorRe.ReplaceAllString(s, "")
	s = ansiOscRe.ReplaceAllString(s, "")
	s = ansiSingleRe.ReplaceAllString(s, "")
	s = strings.ReplaceAll(s, "\r", "")
	s = strings.ReplaceAll(s, "\x07", "")
	return s
}

type LlamaBackend struct {
	cfg      Config
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	stdout   io.ReadCloser
	stderr   io.ReadCloser
	mu       sync.Mutex
	ready    bool
	running  bool
	outputCh chan string
	doneCh   chan struct{}
	cancelCh chan struct{}
}

func NewLlamaBackend(cfg Config) *LlamaBackend {
	return &LlamaBackend{
		cfg:      cfg,
		outputCh: make(chan string, 1024),
		doneCh:   make(chan struct{}),
		cancelCh: make(chan struct{}, 1),
	}
}

func (lb *LlamaBackend) Start() error {
	if _, err := os.Stat(lb.cfg.ModelPath); os.IsNotExist(err) {
		return fmt.Errorf("модель не найдена: %s", lb.cfg.ModelPath)
	}

	args := []string{
		"-m", lb.cfg.ModelPath,
		"--no-display-prompt",
		"-t", strconv.Itoa(lb.cfg.Threads),
		"--simple-io",
		"--log-disable",
		"-c", strconv.Itoa(lb.cfg.ContextSize),
		"--temp", "0.1",
		"--repeat-penalty", "1.1",
		"--top-p", "0.9",
		"-n", strconv.Itoa(lb.cfg.MaxTokens),
		"--mmap",
	}

	lb.cmd = exec.Command(lb.cfg.LlamaBin, args...)
	lb.cmd.Env = append(os.Environ(), "TERM=dumb", "NO_COLOR=1")

	var err error
	if lb.stdin, err = lb.cmd.StdinPipe(); err != nil {
		return err
	}
	if lb.stdout, err = lb.cmd.StdoutPipe(); err != nil {
		return err
	}
	if lb.stderr, err = lb.cmd.StderrPipe(); err != nil {
		return err
	}

	if err := lb.cmd.Start(); err != nil {
		return err
	}

	lb.running = true
	go lb.readStderr()
	go lb.readStdout()
	go lb.waitProcess()

	return nil
}

func (lb *LlamaBackend) WaitReady(timeout time.Duration) error {
	log.Println("Ожидание готовности llama-cli...")
	deadline := time.After(timeout)
	var fullOutput strings.Builder

	for {
		select {
		case <-deadline:
			log.Printf("Таймаут. Вывод llama-cli:\n%s", fullOutput.String())
			return fmt.Errorf("таймаут готовности")
		case <-lb.doneCh:
			log.Printf("Процесс завершился. Вывод:\n%s", fullOutput.String())
			return fmt.Errorf("процесс завершился")
		case chunk, ok := <-lb.outputCh:
			if !ok {
				return fmt.Errorf("канал закрыт")
			}
			fullOutput.WriteString(chunk)
			log.Printf("[llama-stdout] %q", chunk)
			if strings.Contains(fullOutput.String(), promptMarker) {
				lb.mu.Lock()
				lb.ready = true
				lb.mu.Unlock()
				return nil
			}
		}
	}
}

func (lb *LlamaBackend) Generate(prompt string, timeout time.Duration) (string, error) {
	lb.mu.Lock()
	if !lb.ready || !lb.running {
		lb.mu.Unlock()
		return "", fmt.Errorf("llama-cli не готов")
	}
	lb.mu.Unlock()

	lb.drainOutput()

	cleanPrompt := strings.ReplaceAll(prompt, "\n", "\\n")
	if _, err := fmt.Fprint(lb.stdin, cleanPrompt+"\n"); err != nil {
		return "", fmt.Errorf("ошибка записи: %w", err)
	}

	var buf strings.Builder
	deadline := time.After(timeout)
	for {
		select {
		case <-deadline:
			lb.sendInterrupt()
			return "", fmt.Errorf("таймаут генерации (%v)", timeout)
		case <-lb.doneCh:
			return "", fmt.Errorf("llama-cli упал")
		case chunk, ok := <-lb.outputCh:
			if !ok {
				return "", fmt.Errorf("канал закрыт")
			}

			buf.WriteString(chunk)

			current := buf.String()
			if isResponseFinished(current) {
				return cleanFinalResponse(current), nil
			}
		}
	}
}

func isResponseFinished(s string) bool {
	return strings.HasSuffix(strings.TrimRight(s, " \t"), ">") ||
		strings.Contains(s, "<|im_end|>")
}

func cleanFinalResponse(s string) string {
	if idx := strings.Index(s, "<|im_end|>"); idx >= 0 {
		s = s[:idx]
	}
	s = strings.TrimRight(s, " \t")
	s = strings.TrimSuffix(s, ">")
	s = statsRe.ReplaceAllString(s, "")
	return strings.TrimSpace(s)
}

func (lb *LlamaBackend) readStdout() {
	reader := bufio.NewReader(lb.stdout)
	buf := make([]byte, 1024)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			cleanChunk := stripAnsi(string(buf[:n]))
			lb.outputCh <- cleanChunk
		}
		if err != nil {
			close(lb.outputCh)
			return
		}
	}
}

func (lb *LlamaBackend) drainOutput() {
	for {
		select {
		case <-lb.outputCh:
		default:
			return
		}
	}
}

func (lb *LlamaBackend) readStderr() {
	scanner := bufio.NewScanner(lb.stderr)
	for scanner.Scan() {
		text := scanner.Text()
		if !strings.Contains(text, "slot") {
			log.Printf("[llama-cli] %s", text)
		}
	}
}

func (lb *LlamaBackend) waitProcess() {
	_ = lb.cmd.Wait()
	lb.mu.Lock()
	lb.running = false
	lb.ready = false
	lb.mu.Unlock()
	close(lb.doneCh)
}

func (lb *LlamaBackend) sendInterrupt() {
	if lb.cmd != nil && lb.cmd.Process != nil {
		_ = lb.cmd.Process.Signal(syscall.SIGINT)
	}
}

func (lb *LlamaBackend) Stop() {
	if lb.cmd != nil && lb.cmd.Process != nil {
		_, _ = lb.stdin.Write([]byte("/exit\n"))
		time.Sleep(500 * time.Millisecond)
		_ = lb.cmd.Process.Kill()
	}
}

func (lb *LlamaBackend) Cancel() {
	select {
	case lb.cancelCh <- struct{}{}:
	default:
	}
}

func (lb *LlamaBackend) GenerateStream(
	prompt string,
	timeout time.Duration,
	onChunk func(string),
) error {
	lb.mu.Lock()
	if !lb.ready || !lb.running {
		lb.mu.Unlock()
		return fmt.Errorf("llama-cli не готов")
	}
	lb.mu.Unlock()

	lb.drainOutput()

	cleanPrompt := strings.ReplaceAll(prompt, "\n", "\\n")
	if _, err := fmt.Fprint(lb.stdin, cleanPrompt+"\n"); err != nil {
		return fmt.Errorf("ошибка записи: %w", err)
	}

	var buf strings.Builder
	var sentBytes int
	deadline := time.After(timeout)

	for {
		select {
		case <-lb.cancelCh:
			lb.sendInterrupt()
			lb.drainOutput()
			return fmt.Errorf("отменено")
		case <-deadline:
			lb.sendInterrupt()
			return fmt.Errorf("таймаут генерации (%v)", timeout)
		case <-lb.doneCh:
			return fmt.Errorf("llama-cli упал")
		case chunk, ok := <-lb.outputCh:
			if !ok {
				return fmt.Errorf("канал закрыт")
			}

			buf.WriteString(chunk)
			current := buf.String()

			log.Printf("[gen-chunk] %q", chunk)
			log.Printf("[gen-buf-suffix] %q", current[max(0, len(current)-20):])

			finished := isResponseFinished(current)

			var candidate string
			if finished {
				candidate = cleanFinalResponse(current)
			} else {
				candidate = statsRe.ReplaceAllString(current, "")
			}

			if len(candidate) > sentBytes {
				newPart := candidate[sentBytes:]
				sentBytes = len(candidate)
				if strings.TrimSpace(newPart) != "" {
					onChunk(newPart)
				}
			}

			if finished {
				return nil
			}
		}
	}
}
