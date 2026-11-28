package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"

	"github.com/danielgtaylor/huma/v2"
)

const giphyTrendingURL = "https://api.giphy.com/v1/gifs/trending"

// This is the public key embedded in giphy.com's own web client. It keeps the
// demo working without a private key; GIPHY_API_KEY overrides it.
const giphyWebAPIKey = "Gc7131jiJuvI7IdN0HZ1D7nh0ow5BU6g"

var curatedGiphyGifs = []MemeGif{
	{ID: "mTPjPA6SSXgTsnZ1Dh", Title: "My code isn't working…", URL: "https://media.giphy.com/media/mTPjPA6SSXgTsnZ1Dh/giphy.gif", Preview: "https://media.giphy.com/media/mTPjPA6SSXgTsnZ1Dh/200w.gif"},
	{ID: "1m4ukmk9Lu90At2FGu", Title: "When the code finally works", URL: "https://media.giphy.com/media/1m4ukmk9Lu90At2FGu/giphy.gif", Preview: "https://media.giphy.com/media/1m4ukmk9Lu90At2FGu/200w.gif"},
	{ID: "nEFaVNgFGGRQdWbmRq", Title: "In the matrix", URL: "https://media.giphy.com/media/nEFaVNgFGGRQdWbmRq/giphy.gif", Preview: "https://media.giphy.com/media/nEFaVNgFGGRQdWbmRq/200w.gif"},
	{ID: "O7x8QN7gMcsAxX8v2z", Title: "DevOps", URL: "https://media.giphy.com/media/O7x8QN7gMcsAxX8v2z/giphy.gif", Preview: "https://media.giphy.com/media/O7x8QN7gMcsAxX8v2z/200w.gif"},
}

// MemeGif is one trending Giphy result.
type MemeGif struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	URL     string `json:"url"`
	Preview string `json:"preview"`
}

// MemeResponse is the optional trending-meme payload.
type MemeResponse struct {
	Available bool      `json:"available"`
	Error     string    `json:"error,omitempty"`
	GIFs      []MemeGif `json:"gifs" nullable:"false"`
}

type memeOutput struct {
	Body MemeResponse
}

type memeCache struct {
	mu        sync.Mutex
	fetchedAt time.Time
	response  MemeResponse
}

const giphyTTL = 10 * time.Minute

func newMemeCache() *memeCache {
	return &memeCache{response: MemeResponse{GIFs: []MemeGif{}}}
}

func (m *memeCache) fallback(reason string) *memeOutput {
	m.response = MemeResponse{
		Available: true,
		Error:     reason + "; using curated Giphy GIFs",
		GIFs:      curatedGiphyGifs,
	}
	return &memeOutput{Body: m.response}
}

func (m *memeCache) get(ctx context.Context, _ *struct{}) (*memeOutput, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if time.Since(m.fetchedAt) < giphyTTL {
		return &memeOutput{Body: m.response}, nil
	}
	m.fetchedAt = time.Now()

	key := os.Getenv("GIPHY_API_KEY")
	if key == "" {
		key = giphyWebAPIKey
	}

	query := url.Values{}
	query.Set("api_key", key)
	query.Set("limit", "100")
	query.Set("rating", "pg-13")
	query.Set("lang", "en")

	requestCtx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(requestCtx, http.MethodGet, giphyTrendingURL+"?"+query.Encode(), nil)
	if err != nil {
		return m.fallback(err.Error()), nil
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return m.fallback("Giphy request failed"), nil
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return m.fallback(fmt.Sprintf("Giphy returned %s", resp.Status)), nil
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return m.fallback("Giphy response could not be read"), nil
	}

	var payload struct {
		Data []struct {
			ID     string `json:"id"`
			Title  string `json:"title"`
			Images struct {
				Preview struct {
					URL string `json:"url"`
				} `json:"fixed_height_small"`
				Full struct {
					URL string `json:"url"`
				} `json:"fixed_height"`
			} `json:"images"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		m.response = MemeResponse{Error: "could not decode Giphy response", GIFs: []MemeGif{}}
		return &memeOutput{Body: m.response}, nil
	}

	gifs := make([]MemeGif, 0, len(payload.Data))
	for _, item := range payload.Data {
		if item.Images.Full.URL == "" {
			continue
		}
		preview := item.Images.Preview.URL
		if preview == "" {
			preview = item.Images.Full.URL
		}
		gifs = append(gifs, MemeGif{
			ID:      item.ID,
			Title:   item.Title,
			URL:     item.Images.Full.URL,
			Preview: preview,
		})
	}
	m.response = MemeResponse{Available: len(gifs) > 0, GIFs: gifs}
	if !m.response.Available {
		m.response.Error = "Giphy returned no trending GIFs"
	}
	return &memeOutput{Body: m.response}, nil
}

func registerMemes(api huma.API, cache *memeCache) {
	huma.Register(api, huma.Operation{
		OperationID: "trending-memes",
		Method:      http.MethodGet,
		Path:        "/api/memes",
		Summary:     "Get trending Giphy GIFs for the progress screen",
		Tags:        []string{"meta"},
	}, cache.get)
}
