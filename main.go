package main

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

var httpClient = &http.Client{Timeout: 30 * time.Second}

func buildPrompt(texts []string, query string) string {
	sources := ""
	for i, t := range texts {
		clean := strings.ReplaceAll(t, "\n", " ")
		sources += fmt.Sprintf("<source id=\"%d\">%s</source>", i+1, clean)
	}
	return "<|im_start|>system Ты юридический ассистент. " +
		"Отвечай только на основе приведённых источников, кратко и по существу. " +
		"Если ни один источник не содержит ответа — напиши именно: нет информации.<|im_end|>" +
		"<|im_start|>user <sources>" + sources + "</sources> " +
		"Вопрос: " + query + "<|im_end|>" +
		"<|im_start|>assistant"
}

func expandQuery(query string) string {
	expansions := map[string]string{
		"ремонт":   query + " устранение недостатков товара срок дней соглашение сторон",
		"гарантий": query + " гарантийный срок период дней",
		"вернуть":  query + " возврат денег срок дней предъявление требования",
	}
	q := strings.ToLower(query)
	for keyword, expanded := range expansions {
		if strings.Contains(q, keyword) {
			return expanded
		}
	}
	return query
}

func detectLanguage(query string) string {
	for _, r := range query {
		if r >= 'а' && r <= 'я' || r >= 'А' && r <= 'Я' || r >= 'ё' && r <= 'ё' || r == 'Ё' {
			return "ru"
		}
	}
	return "en"
}

func handleSearch(proto *ProtocolIO, cfg Config, query string) {
	embedding, err := getEmbedding(httpClient, cfg.EmbeddingURL, query)
	if err != nil {
		proto.SendError(fmt.Sprintf("Ошибка векторизации: %s", err))
		return
	}

	results, err := searchQdrant(httpClient, cfg.QdrantURL, cfg.Collection, embedding, 5)
	if err != nil {
		proto.SendError(fmt.Sprintf("Ошибка поиска в Qdrant: %s", err))
		return
	}

	proto.SendOK("search", SearchData{
		Query:   query,
		Results: results,
	})
}

func handleSummarize(proto *ProtocolIO, cfg Config, llama *LlamaBackend, query string) {
	proto.SendStatus("Векторизация запроса...")

	embedding, err := getEmbedding(httpClient, cfg.EmbeddingURL, expandQuery(query))
	if err != nil {
		proto.SendError(fmt.Sprintf("Ошибка векторизации: %s", err))
		return
	}

	proto.SendStatus("Поиск по базе...")

	results, err := searchQdrant(httpClient, cfg.QdrantURL, cfg.Collection, embedding, 3)
	if err != nil {
		proto.SendError(fmt.Sprintf("Ошибка поиска в Qdrant: %s", err))
		return
	}

	var filtered []SearchResult
	for _, r := range results {
		if r.Score >= cfg.MinScore {
			filtered = append(filtered, r)
		}
	}

	if len(filtered) == 0 {
		proto.SendChunk(query, "Вопрос не относится к теме защиты прав потребителей.")
		proto.SendDone(query, results)
		return
	}

	log.Printf("Qdrant [%s]: найдено %d результатов, прошло фильтр %d (порог %.2f)",
		query, len(results), len(filtered), cfg.MinScore)

	for i, r := range results {
		text := r.Payload["text"]
		if len(text) > 80 {
			text = text[:80] + "..."
		}
		log.Printf("  [%d] score=%.3f | %s", i+1, r.Score, text)
	}

	var texts []string
	for _, r := range results {
		if t, ok := r.Payload["text"]; ok {
			texts = append(texts, t)
		}
	}

	proto.SendStatus("Генерация ответа...")

	prompt := buildPrompt(texts, query)
	if cfg.Debug {
		log.Printf("=== ПРОМПТ ===\n%s\n==============", prompt)
	}
	err = llama.GenerateStream(prompt, 3*time.Minute, func(chunk string) {
		proto.SendChunk(query, chunk)
	})
	if err != nil {
		proto.SendError(fmt.Sprintf("Ошибка суммаризации: %s", err))
		return
	}

	proto.SendDone(query, results)
}

func main() {
	log.SetOutput(os.Stderr)
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	cfg := ParseConfig()

	log.Printf("Конфигурация: embedding=%s qdrant=%s collection=%s model=%s",
		cfg.EmbeddingURL, cfg.QdrantURL, cfg.Collection, cfg.ModelPath)

	llama := NewLlamaBackend(cfg)
	if err := llama.Start(); err != nil {
		log.Fatalf("Не удалось запустить llama-cli: %v", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("Получен сигнал %v, завершаем...", sig)
		llama.Stop()
		os.Exit(0)
	}()

	if err := llama.WaitReady(3 * time.Minute); err != nil {
		log.Fatalf("llama-cli не стал готов: %v", err)
	}

	proto := NewProtocolIO()
	proto.SendReady()

	for {
		cmd, err := proto.ReadCommand()
		if err != nil {
			if err == io.EOF {
				log.Println("stdin закрыт, завершаем")
				break
			}
			proto.SendError(fmt.Sprintf("Ошибка чтения команды: %s", err))
			continue
		}

		switch cmd.Cmd {
		case "search":
			if cmd.Query == "" {
				proto.SendError("Поле 'query' не может быть пустым")
				continue
			}
			handleSearch(proto, cfg, cmd.Query)

		case "summarize":
			if cmd.Query == "" {
				proto.SendError("Поле 'query' не может быть пустым")
				continue
			}
			go handleSummarize(proto, cfg, llama, cmd.Query)

		case "cancel":
			log.Println("Получена команда cancel")
			llama.Cancel()
			proto.SendOK("cancel", nil)

		case "exit":
			log.Println("Получена команда exit")
			llama.Stop()
			proto.SendOK("exit", nil)
			return

		default:
			proto.SendError(fmt.Sprintf("Неизвестная команда: %s", cmd.Cmd))
		}
	}

	llama.Stop()
}
