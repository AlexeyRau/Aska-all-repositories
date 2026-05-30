package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

type embedRequest struct {
	Inputs []string `json:"inputs"`
}

func getEmbedding(httpClient *http.Client, embeddingURL string, query string) ([]float64, error) {

	body, err := json.Marshal(embedRequest{Inputs: []string{query}})
	if err != nil {
		return nil, fmt.Errorf("ошибка сериализации: %w", err)
	}

	resp, err := httpClient.Post(embeddingURL, "application/json", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("ошибка HTTP-запроса к сервису векторизации (%s): %w", embeddingURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("сервис векторизации вернул статус %d", resp.StatusCode)
	}

	var result [][]float64
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("ошибка десериализации ответа: %w", err)
	}

	if len(result) == 0 || len(result[0]) == 0 {
		return nil, fmt.Errorf("сервис векторизации вернул пустой эмбеддинг")
	}

	return result[0], nil
}
