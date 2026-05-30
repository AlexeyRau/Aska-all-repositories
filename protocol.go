package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
)

// --- Входящие команды ---

type Command struct {
	Cmd   string `json:"command"`
	Query string `json:"query,omitempty"`
}

// --- Исходящие ответы ---

type Response struct {
	Status  string      `json:"status"`
	Command string      `json:"command,omitempty"`
	Data    interface{} `json:"data,omitempty"`
	Message string      `json:"message,omitempty"`
}

type SearchData struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

type SummarizeData struct {
	Query       string         `json:"query"`
	Results     []SearchResult `json:"results"`
	Description string         `json:"description"`
}

type SummarizeDoneData struct {
	Query   string         `json:"query"`
	Results []SearchResult `json:"results"`
}

type ChunkData struct {
	Query string `json:"query"`
	Chunk string `json:"chunk"`
}

type SearchResult struct {
	ID      int               `json:"id"`
	Score   float64           `json:"score"`
	Payload map[string]string `json:"payload"`
}

// --- Ввод/Вывод ---

type ProtocolIO struct {
	scanner *bufio.Scanner
	writer  io.Writer
}

func NewProtocolIO() *ProtocolIO {
	scanner := bufio.NewScanner(os.Stdin)
	// Увеличиваем буфер на случай больших запросов
	scanner.Buffer(make([]byte, 0, 1024*1024), 1024*1024)
	return &ProtocolIO{
		scanner: scanner,
		writer:  os.Stdout,
	}
}

func (p *ProtocolIO) ReadCommand() (*Command, error) {
	if !p.scanner.Scan() {
		if err := p.scanner.Err(); err != nil {
			return nil, fmt.Errorf("ошибка чтения stdin: %w", err)
		}
		return nil, io.EOF
	}

	line := p.scanner.Bytes()
	var cmd Command
	if err := json.Unmarshal(line, &cmd); err != nil {
		return nil, fmt.Errorf("ошибка парсинга JSON: %w", err)
	}

	return &cmd, nil
}

func (p *ProtocolIO) WriteResponse(resp Response) {
	data, err := json.Marshal(resp)
	if err != nil {
		log.Printf("Ошибка сериализации ответа: %v", err)
		return
	}
	fmt.Fprintf(p.writer, "%s\n", data)
}

func (p *ProtocolIO) SendStatus(message string) {
	p.WriteResponse(Response{
		Status:  "status",
		Message: message,
	})
}

func (p *ProtocolIO) SendChunk(query, chunk string) {
	p.WriteResponse(Response{
		Status:  "chunk",
		Command: "summarize",
		Data:    ChunkData{Query: query, Chunk: chunk},
	})
}

func (p *ProtocolIO) SendDone(query string, results []SearchResult) {
	p.WriteResponse(Response{
		Status:  "done",
		Command: "summarize",
		Data:    SummarizeDoneData{Query: query, Results: results},
	})
}

func (p *ProtocolIO) SendOK(command string, data interface{}) {
	p.WriteResponse(Response{
		Status:  "ok",
		Command: command,
		Data:    data,
	})
}

func (p *ProtocolIO) SendError(message string) {
	p.WriteResponse(Response{
		Status:  "error",
		Message: message,
	})
}

func (p *ProtocolIO) SendReady() {
	p.WriteResponse(Response{
		Status: "ready",
	})
}
