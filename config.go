package main

import (
	"flag"
	"fmt"
	"os"
)

type Config struct {
	EmbeddingURL string
	QdrantURL    string
	Collection   string
	LlamaBin     string
	ModelPath    string
	Threads      int
	Debug        bool
	MinScore     float64
	MaxTokens    int
	ContextSize  int
}

func ParseConfig() Config {
	cfg := Config{}

	flag.StringVar(&cfg.EmbeddingURL, "embedding-url", "http://localhost:8000/v1/embed", "URL сервиса векторизации")
	flag.StringVar(&cfg.QdrantURL, "qdrant-url", "http://localhost:6333", "URL Qdrant")
	flag.StringVar(&cfg.Collection, "collection", "my_collection", "Имя коллекции Qdrant")
	flag.StringVar(&cfg.LlamaBin, "llama-bin", "llama-cli", "Путь к бинарнику llama-cli")
	flag.StringVar(&cfg.ModelPath, "model", "", "Путь к файлу модели (.gguf)")
	flag.IntVar(&cfg.Threads, "threads", 1, "Количество потоков для llama-cli")
	flag.BoolVar(&cfg.Debug, "debug", false, "Подробное логирование промптов")
	flag.Float64Var(&cfg.MinScore, "min-score", 0.82, "Минимальный score релевантности Qdrant")
	flag.IntVar(&cfg.MaxTokens, "max-tokens", 512, "Максимум токенов в ответе модели")
	flag.IntVar(&cfg.ContextSize, "context-size", 4096, "Размер контекстного окна модели")

	flag.Parse()

	if cfg.ModelPath == "" {
		fmt.Fprintln(os.Stderr, "Ошибка: не указан путь к модели (--model)")
		flag.Usage()
		os.Exit(1)
	}

	return cfg
}
