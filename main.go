package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

var httpClient = &http.Client{Timeout: 10 * time.Second}

var artistsAPIURL = "https://groupietrackers.01edu.ai/api/artists"

const cacheDuration = 5 * time.Minute

var (
	artistsCache     []Artist
	artistsCacheTime time.Time
	artistsCacheURL  string
	cacheMutex       sync.Mutex
	cacheGate        = make(chan struct{}, 1)
	templates        *template.Template
	templatesOnce    sync.Once
	templatesErr     error
)

type Artist struct {
	ID           int      `json:"id"`
	Image        string   `json:"image"`
	Name         string   `json:"name"`
	Members      []string `json:"members"`
	CreationDate int      `json:"creationDate"`
	FirstAlbum   string   `json:"firstAlbum"`
	Locations    string   `json:"locations"`
	ConcertDates string   `json:"concertDates"`
	Relations    string   `json:"relations"`
}

type Location struct {
	ID        int      `json:"id"`
	Locations []string `json:"locations"`
	Dates     string   `json:"dates"`
}

type Date struct {
	ID    int      `json:"id"`
	Dates []string `json:"dates"`
}

type Relation struct {
	ID             int                 `json:"id"`
	DatesLocations map[string][]string `json:"datesLocations"`
}

type ArtistDetails struct {
	Artist   Artist
	Location Location
	Date     Date
	Relation Relation
}

type HomePage struct {
	Artists []Artist
	Query   string
	Count   int
}

type ErrorPage struct {
	Code    int
	Title   string
	Message string
}

func loadTemplates() error {
	templatesOnce.Do(func() {
		templates, templatesErr = template.New("").Funcs(template.FuncMap{
			"formatLocation": formatLocation,
			"formatDate":     formatDate,
		}).ParseFiles(
			"templates/index.html",
			"templates/artist.html",
			"templates/error.html",
		)
	})
	return templatesErr
}

func cachedArtists() ([]Artist, bool) {
	cacheMutex.Lock()
	defer cacheMutex.Unlock()

	valid := artistsCache != nil &&
		artistsCacheURL == artistsAPIURL &&
		time.Since(artistsCacheTime) < cacheDuration

	return artistsCache, valid
}

func fetchArtists() ([]Artist, error) {
	return fetchArtistsContext(context.Background())
}

func fetchArtistsContext(ctx context.Context) ([]Artist, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if artists, valid := cachedArtists(); valid {
		return artists, nil
	}

	select {
	case cacheGate <- struct{}{}:
		defer func() { <-cacheGate }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}

	if artists, valid := cachedArtists(); valid {
		return artists, nil
	}

	cacheMutex.Lock()
	url := artistsAPIURL
	cacheMutex.Unlock()

	var artists []Artist
	if err := fetchDataContext(ctx, url, &artists); err != nil {
		return nil, err
	}

	cacheMutex.Lock()
	artistsCache = artists
	artistsCacheTime = time.Now()
	artistsCacheURL = url
	cacheMutex.Unlock()

	return artists, nil
}

func fetchData(url string, target interface{}) error {
	return fetchDataContext(context.Background(), url, target)
}

func fetchDataContext(ctx context.Context, url string, target interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("API returned status: %d", resp.StatusCode)
	}

	return json.NewDecoder(resp.Body).Decode(target)
}

func searchArtists(artists []Artist, query string) []Artist {
	query = strings.ToLower(strings.TrimSpace(query))

	if query == "" {
		return artists
	}

	var results []Artist

	for _, artist := range artists {
		if strings.Contains(strings.ToLower(artist.Name), query) {
			results = append(results, artist)
		}
	}

	return results
}

func formatLocation(location string) string {
	parts := strings.SplitN(location, "-", 2)
	city := capitalizeWords(strings.ReplaceAll(parts[0], "_", " "))

	if len(parts) == 1 {
		return city
	}

	country := strings.ReplaceAll(parts[1], "_", " ")

	switch strings.ToLower(country) {
	case "usa", "uk":
		country = strings.ToUpper(country)
	default:
		country = capitalizeWords(country)
	}

	return city + ", " + country
}

func capitalizeWords(value string) string {
	words := strings.Fields(value)

	for i, word := range words {
		letters := []rune(word)
		if len(letters) > 0 {
			words[i] = strings.ToUpper(string(letters[0])) + string(letters[1:])
		}
	}
	return strings.Join(words, " ")
}

func formatDate(date string) string {
	return strings.TrimPrefix(date, "*")
}

func executeTemplate(file string, data interface{}) (*bytes.Buffer, error) {
	if err := loadTemplates(); err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	if err := templates.ExecuteTemplate(&buf, file, data); err != nil {
		return nil, err
	}
	return &buf, nil
}

func writeHTML(w http.ResponseWriter, code int, buf *bytes.Buffer) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(code)
	buf.WriteTo(w)
}

func renderTemplate(w http.ResponseWriter, file string, data interface{}) {
	if err := loadTemplates(); err != nil {
		fmt.Println("Template loading error:", err)
		renderError(w, http.StatusInternalServerError, "Template error")
		return
	}

	buf, err := executeTemplate(file, data)
	if err != nil {
		fmt.Println("Template execution error:", err)
		renderError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	writeHTML(w, http.StatusOK, buf)
}

func renderError(w http.ResponseWriter, code int, message string) {
	data := ErrorPage{
		Code:    code,
		Title:   http.StatusText(code),
		Message: message,
	}

	buf, err := executeTemplate("error.html", data)
	if err != nil {
		http.Error(w, message, code)
		return
	}

	writeHTML(w, code, buf)
}

func requireGET(w http.ResponseWriter, r *http.Request) bool {
	if r.Method == http.MethodGet {
		return true
	}

	w.Header().Set("Allow", http.MethodGet)
	renderError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
	return false
}

func requestArtists(w http.ResponseWriter, ctx context.Context) ([]Artist, bool) {
	artists, err := fetchArtistsContext(ctx)
	if err != nil {
		if ctx.Err() == nil {
			renderError(w, http.StatusBadGateway, "Failed to fetch artists")
		}
		return nil, false
	}
	return artists, true
}

func homeHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		renderError(w, http.StatusNotFound, "Page not found")
		return
	}

	if !requireGET(w, r) {
		return
	}

	artists, ok := requestArtists(w, r.Context())
	if !ok {
		return
	}

	query := strings.TrimSpace(r.URL.Query().Get("q"))
	results := searchArtists(artists, query)

	renderTemplate(w, "index.html", HomePage{
		Artists: results,
		Query:   query,
		Count:   len(results),
	})
}

func findArtist(artists []Artist, id int) (Artist, bool) {
	for _, artist := range artists {
		if artist.ID == id {
			return artist, true
		}
	}
	return Artist{}, false
}

func fetchConcertData(ctx context.Context, details *ArtistDetails) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	errorsChan := make(chan error, 3)

	go func() {
		errorsChan <- fetchDataContext(ctx, details.Artist.Locations, &details.Location)
	}()

	go func() {
		errorsChan <- fetchDataContext(ctx, details.Artist.ConcertDates, &details.Date)
	}()

	go func() {
		errorsChan <- fetchDataContext(ctx, details.Artist.Relations, &details.Relation)
	}()

	var fetchErr error

	for i := 0; i < 3; i++ {
		if err := <-errorsChan; err != nil && fetchErr == nil {
			fetchErr = err
			cancel()
		}
	}

	close(errorsChan)
	return fetchErr
}

func artistHandler(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r) {
		return
	}

	id, err := strconv.Atoi(r.URL.Query().Get("id"))
	if err != nil || id < 1 {
		renderError(w, http.StatusBadRequest, "Invalid artist ID")
		return
	}

	artists, ok := requestArtists(w, r.Context())
	if !ok {
		return
	}

	artist, found := findArtist(artists, id)
	if !found {
		renderError(w, http.StatusNotFound, "Artist not found")
		return
	}

	details := ArtistDetails{Artist: artist}
	err = fetchConcertData(r.Context(), &details)

	if r.Context().Err() != nil {
		return
	}

	if err != nil {
		fmt.Println("API Error:", err)
		renderError(w, http.StatusBadGateway, "Failed to fetch concert data")
		return
	}

	renderTemplate(w, "artist.html", details)
}

func main() {
	if err := loadTemplates(); err != nil {
		fmt.Println("Failed to load templates:", err)
		return
	}

	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))
	http.HandleFunc("/", homeHandler)
	http.HandleFunc("/artist", artistHandler)

	server := &http.Server{
		Addr:              ":8080",
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	fmt.Println("Templates loaded successfully")
	fmt.Println("Server running on http://localhost:8080")

	if err := server.ListenAndServe(); err != nil {
		fmt.Println("Server Error:", err)
	}
}
