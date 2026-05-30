package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
)

type QdrantSearchRequest struct {
	Vector      []float64 `json:"vector"`
	Limit       int       `json:"limit"`
	WithPayload bool      `json:"with_payload"`
	VectorName  string    `json:"vector_name"`
}

type QdrantSearchResponse struct {
	Result []SearchResult `json:"result"`
}

func searchQdrant(httpClient *http.Client, qdrantURL string, collection string, vector []float64, limit int) ([]SearchResult, error) {

	searchURL := fmt.Sprintf("%s/collections/%s/points/search", qdrantURL, collection)

	requestBody := QdrantSearchRequest{
		Vector:      vector,
		Limit:       limit,
		WithPayload: true,
		VectorName:  "vector",
	}

	bodyBytes, err := json.Marshal(requestBody)
	if err != nil {
		return nil, fmt.Errorf("ошибка сериализации тела запроса Qdrant: %w", err)
	}

	resp, err := httpClient.Post(searchURL, "application/json", bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, fmt.Errorf("ошибка HTTP-запроса к Qdrant (%s): %w", qdrantURL, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Qdrant вернул статус %d", resp.StatusCode)
	}

	var qdrantResponse QdrantSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&qdrantResponse); err != nil {
		return nil, fmt.Errorf("ошибка десериализации ответа от Qdrant: %w", err)
	}

	return qdrantResponse.Result, nil
}
