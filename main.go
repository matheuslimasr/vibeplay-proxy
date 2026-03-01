package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/kkdai/youtube/v2"
)

type Response struct {
	Title        string `json:"title"`
	Author       string `json:"author"`
	ChannelID    string `json:"channel_id"`
	Duration     string `json:"duration"`
	DurationSecs int    `json:"duration_secs"`
	Views        string `json:"views"`
	ThumbnailURL string `json:"thumbnail_url"`
	PublishedAt  string `json:"published_at"`
	ProxyURL     string `json:"proxy_url"`
}

type ErrorResponse struct {
	Error string `json:"error"`
}

var client = youtube.Client{}

func main() {
	http.HandleFunc("/proxy", handleProxy)

	fmt.Println("🚀 Servidor rodando em http://localhost:8080")
	fmt.Println("")
	fmt.Println("Endpoints:")
	fmt.Println("  GET /proxy?url=  → stream de áudio direto")
	fmt.Println("")

	log.Fatal(http.ListenAndServe(":8080", nil))
}

func handleProxy(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Access-Control-Allow-Origin", "*")

	rawURL := r.URL.Query().Get("url")
	if rawURL == "" {
		writeError(w, "parâmetro 'url' é obrigatório", http.StatusBadRequest)
		return
	}

	video, err := client.GetVideo(rawURL)
	if err != nil {
		writeError(w, "erro ao buscar vídeo: "+err.Error(), http.StatusBadRequest)
		return
	}

	formats := video.Formats.WithAudioChannels()
	if len(formats) == 0 {
		writeError(w, "nenhum formato de áudio encontrado", http.StatusNotFound)
		return
	}

	best := formats[0]
	for _, f := range formats {
		if f.Bitrate > best.Bitrate {
			best = f
		}
	}

	stream, contentLength, err := client.GetStream(video, &best)
	if err != nil {
		writeError(w, "erro ao obter stream: "+err.Error(), http.StatusInternalServerError)
		return
	}
	defer stream.Close()

	mimeType := best.MimeType
	if idx := strings.Index(mimeType, ";"); idx != -1 {
		mimeType = mimeType[:idx]
	}

	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Accept-Ranges", "bytes")
	if contentLength > 0 {
		w.Header().Set("Content-Length", fmt.Sprintf("%d", contentLength))
	}

	log.Printf("📡 /proxy → %s (%s)", video.Title, formatDuration(int(video.Duration.Seconds())))
	io.Copy(w, stream)
}

type ytScrapedMeta struct {
	Views       string
	Thumbnail   string
	PublishedAt string
}

func scrapeYTPage(videoID string) ytScrapedMeta {
	meta := ytScrapedMeta{
		Thumbnail: fmt.Sprintf("https://img.youtube.com/vi/%s/maxresdefault.jpg", videoID),
	}

	url := fmt.Sprintf("https://www.youtube.com/watch?v=%s", videoID)

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return meta
	}

	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/120.0.0.0 Safari/537.36")
	req.Header.Set("Accept-Language", "pt-BR,pt;q=0.9,en;q=0.8")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")

	httpClient := &http.Client{Timeout: 10 * time.Second}
	resp, err := httpClient.Do(req)
	if err != nil {
		log.Println("⚠️  scraping falhou:", err)
		return meta
	}
	defer resp.Body.Close()

	bodyBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return meta
	}
	body := string(bodyBytes)

	if views := extractRegex(body, `"viewCount":"(\d+)"`); views != "" {
		meta.Views = formatNumber(views)
	}

	if date := extractRegex(body, `"publishDate":"([^"]+)"`); date != "" {
		meta.PublishedAt = date
	}

	if thumb := extractRegex(body, `"url":"(https://i\.ytimg\.com/vi/[^"]+maxresdefault[^"]+)"`); thumb != "" {
		meta.Thumbnail = strings.ReplaceAll(thumb, `\u0026`, "&")
	}

	return meta
}

func formatDuration(totalSecs int) string {
	h := totalSecs / 3600
	m := (totalSecs % 3600) / 60
	s := totalSecs % 60
	if h > 0 {
		return fmt.Sprintf("%d:%02d:%02d", h, m, s)
	}
	return fmt.Sprintf("%d:%02d", m, s)
}

func formatNumber(s string) string {
	n := len(s)
	if n <= 3 {
		return s
	}
	result := ""
	for i, c := range s {
		if i > 0 && (n-i)%3 == 0 {
			result += "."
		}
		result += string(c)
	}
	return result
}

func extractRegex(body, pattern string) string {
	re := regexp.MustCompile(pattern)
	match := re.FindStringSubmatch(body)
	if len(match) < 2 {
		return ""
	}
	return match[1]
}

func writeError(w http.ResponseWriter, msg string, status int) {
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(ErrorResponse{Error: msg})
}
