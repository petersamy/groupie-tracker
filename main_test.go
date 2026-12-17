package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func mockArtistsAPI(t *testing.T, url string) {
	t.Helper()

	cacheMutex.Lock()

	oldURL := artistsAPIURL
	oldCache := artistsCache
	oldTime := artistsCacheTime
	oldCacheURL := artistsCacheURL

	artistsAPIURL = url
	artistsCache = nil
	artistsCacheTime = time.Time{}
	artistsCacheURL = ""

	cacheMutex.Unlock()

	t.Cleanup(func() {
		cacheMutex.Lock()
		defer cacheMutex.Unlock()

		artistsAPIURL = oldURL
		artistsCache = oldCache
		artistsCacheTime = oldTime
		artistsCacheURL = oldCacheURL
	})
}

func TestInvalidArtistID(t *testing.T) {
	paths := []string{
		"/artist?id=abc",
		"/artist?id=-1",
		"/artist?id=0",
		"/artist",
	}

	for _, path := range paths {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			rec := httptest.NewRecorder()

			artistHandler(rec, req)

			if rec.Code != http.StatusBadRequest {
				t.Errorf("Expected 400, got %d", rec.Code)
			}
		})
	}
}

func TestInvalidPage(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	rec := httptest.NewRecorder()

	homeHandler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected 404, got %d", rec.Code)
	}
}

func TestInvalidMethod(t *testing.T) {
	tests := []struct {
		path    string
		handler http.HandlerFunc
	}{
		{"/", homeHandler},
		{"/artist?id=1", artistHandler},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, tt.path, nil)
			rec := httptest.NewRecorder()

			tt.handler(rec, req)

			if rec.Code != http.StatusMethodNotAllowed {
				t.Errorf("Expected 405, got %d", rec.Code)
			}

			if rec.Header().Get("Allow") != http.MethodGet {
				t.Error("Expected Allow header to contain GET")
			}
		})
	}
}

func TestFetchData(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantError bool
	}{
		{
			"Valid JSON",
			http.StatusOK,
			`{"id":1,"name":"Queen"}`,
			false,
		},
		{
			"API Error",
			http.StatusInternalServerError,
			`Internal Server Error`,
			true,
		},
		{
			"Invalid JSON",
			http.StatusOK,
			`invalid json`,
			true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.WriteHeader(tt.status)
					fmt.Fprint(w, tt.body)
				}),
			)
			defer server.Close()

			var artist Artist

			err := fetchData(server.URL, &artist)

			if (err != nil) != tt.wantError {
				t.Errorf("Unexpected error result: %v", err)
			}

			if !tt.wantError && err == nil {
				if artist.ID != 1 || artist.Name != "Queen" {
					t.Errorf("Unexpected artist: %+v", artist)
				}
			}
		})
	}
}

func TestHandlerAPIFailure(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusInternalServerError)
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL)

	tests := []struct {
		path    string
		handler http.HandlerFunc
	}{
		{"/", homeHandler},
		{"/artist?id=1", artistHandler},
	}

	for _, tt := range tests {
		t.Run(tt.path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.path, nil)
			rec := httptest.NewRecorder()

			tt.handler(rec, req)

			if rec.Code != http.StatusBadGateway {
				t.Errorf("Expected 502, got %d", rec.Code)
			}
		})
	}
}

func TestSearchArtists(t *testing.T) {
	artists := []Artist{
		{
			Name:         "Queen",
			Members:      []string{"Freddie Mercury", "Brian May"},
			CreationDate: 1970,
			FirstAlbum:   "13-07-1973",
		},
		{
			Name:         "Gorillaz",
			CreationDate: 1998,
			FirstAlbum:   "26-03-2001",
		},
	}

	tests := []struct {
		query string
		want  int
	}{
		{"Queen", 1},
		{"queen", 1},
		{"QUEEN", 1},
		{" Queen ", 1},
		{"Que", 1},
		{"Gorillaz", 1},
		{"Freddie Mercury", 0},
		{"Brian May", 0},
		{"1970", 0},
		{"26-03-2001", 0},
		{"unknown", 0},
		{"", 2},
		{"   ", 2},
	}

	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			results := searchArtists(artists, tt.query)

			if len(results) != tt.want {
				t.Errorf("Expected %d results, got %d", tt.want, len(results))
			}
		})
	}
}

func TestFormatLocation(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"santiago-chile", "Santiago, Chile"},
		{"sao_paulo-brasil", "Sao Paulo, Brasil"},
		{"los_angeles-usa", "Los Angeles, USA"},
		{"london-uk", "London, UK"},
		{"dunedin-new_zealand", "Dunedin, New Zealand"},
		{"paris", "Paris"},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := formatLocation(tt.input)

			if result != tt.expected {
				t.Errorf("Expected %q, got %q",
					tt.expected, result)
			}
		})
	}
}

func TestFormatDate(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"*23-08-2019", "23-08-2019"},
		{"10-02-2020", "10-02-2020"},
		{"", ""},
	}

	for _, tt := range tests {
		t.Run(tt.input, func(t *testing.T) {
			result := formatDate(tt.input)

			if result != tt.expected {
				t.Errorf("Expected %q, got %q",
					tt.expected, result)
			}
		})
	}
}

func TestArtistsCache(t *testing.T) {
	var requests int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&requests, 1)

			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
			})
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL)

	for i := 0; i < 3; i++ {
		artists, err := fetchArtists()

		if err != nil {
			t.Fatal(err)
		}

		if len(artists) != 1 || artists[0].Name != "Queen" {
			t.Fatal("Unexpected artists data")
		}
	}

	if atomic.LoadInt32(&requests) != 1 {
		t.Errorf("Expected 1 API request, got %d",
			atomic.LoadInt32(&requests))
	}
}

func TestCacheExpiration(t *testing.T) {
	var requests int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&requests, 1)

			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
			})
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL)

	if _, err := fetchArtists(); err != nil {
		t.Fatal(err)
	}

	cacheMutex.Lock()
	artistsCacheTime = time.Now().Add(-cacheDuration - time.Second)
	cacheMutex.Unlock()

	if _, err := fetchArtists(); err != nil {
		t.Fatal(err)
	}

	if atomic.LoadInt32(&requests) != 2 {
		t.Errorf("Expected 2 API requests, got %d",
			atomic.LoadInt32(&requests))
	}
}

func TestHomeHandlerSuccess(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
				{ID: 2, Name: "Gorillaz"},
			})
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()

	homeHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()

	if !strings.Contains(body, "Queen") {
		t.Error("Queen was not found in the response")
	}

	if !strings.Contains(body, "Gorillaz") {
		t.Error("Gorillaz was not found in the response")
	}
}

func TestHomeHandlerSearch(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
				{ID: 2, Name: "Gorillaz"},
			})
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL)

	req := httptest.NewRequest(http.MethodGet, "/?q=queen", nil)
	rec := httptest.NewRecorder()

	homeHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()

	if !strings.Contains(body, "Queen") {
		t.Error("Expected Queen in search results")
	}

	if strings.Contains(body, "Gorillaz") {
		t.Error("Unexpected Gorillaz in search results")
	}
}

func TestArtistNotFound(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
			})
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL)

	req := httptest.NewRequest(http.MethodGet, "/artist?id=999", nil)
	rec := httptest.NewRecorder()

	artistHandler(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Errorf("Expected 404, got %d", rec.Code)
	}
}

func TestArtistHandlerConcurrentRequests(t *testing.T) {
	var active int32
	var completed int32

	release := make(chan struct{})

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/artists" {
				baseURL := "http://" + r.Host

				json.NewEncoder(w).Encode([]Artist{
					{
						ID:           1,
						Name:         "Queen",
						Members:      []string{"Freddie Mercury"},
						CreationDate: 1970,
						FirstAlbum:   "13-07-1973",
						Locations:    baseURL + "/locations",
						ConcertDates: baseURL + "/dates",
						Relations:    baseURL + "/relations",
					},
				})

				return
			}

			if atomic.AddInt32(&active, 1) == 3 {
				close(release)
			}

			select {
			case <-release:
			case <-time.After(3 * time.Second):
				http.Error(w, "Concurrency timeout", 500)
				return
			}

			switch r.URL.Path {
			case "/locations":
				json.NewEncoder(w).Encode(Location{
					ID:        1,
					Locations: []string{"london-uk"},
				})

			case "/dates":
				json.NewEncoder(w).Encode(Date{
					ID:    1,
					Dates: []string{"*10-02-2020"},
				})

			case "/relations":
				json.NewEncoder(w).Encode(Relation{
					ID: 1,
					DatesLocations: map[string][]string{
						"london-uk": {"10-02-2020"},
					},
				})

			default:
				http.NotFound(w, r)
				return
			}

			atomic.AddInt32(&completed, 1)
		}),
	)
	defer server.Close()

	mockArtistsAPI(t, server.URL+"/artists")

	req := httptest.NewRequest(http.MethodGet, "/artist?id=1", nil)
	rec := httptest.NewRecorder()

	artistHandler(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("Expected 200, got %d", rec.Code)
	}

	if atomic.LoadInt32(&completed) != 3 {
		t.Error("Expected all three API requests to complete")
	}

	body := rec.Body.String()

	expected := []string{
		"Queen",
		"Freddie Mercury",
		"London, UK",
		"10-02-2020",
		"Concert Locations",
		"Concert Dates",
	}

	for _, value := range expected {
		if !strings.Contains(body, value) {
			t.Errorf("Missing expected content: %s", value)
		}
	}
}

func TestConcertAPIFailure(t *testing.T) {
	paths := []string{
		"/locations",
		"/dates",
		"/relations",
	}

	for _, failedPath := range paths {
		t.Run(failedPath, func(t *testing.T) {
			server := httptest.NewServer(
				http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if r.URL.Path == "/artists" {
						baseURL := "http://" + r.Host

						json.NewEncoder(w).Encode([]Artist{
							{
								ID:           1,
								Name:         "Queen",
								Locations:    baseURL + "/locations",
								ConcertDates: baseURL + "/dates",
								Relations:    baseURL + "/relations",
							},
						})

						return
					}

					if r.URL.Path == failedPath {
						w.WriteHeader(http.StatusInternalServerError)
						return
					}

					fmt.Fprint(w, `{"id":1}`)
				}),
			)
			defer server.Close()

			mockArtistsAPI(t, server.URL+"/artists")

			req := httptest.NewRequest(http.MethodGet, "/artist?id=1", nil)
			rec := httptest.NewRecorder()

			artistHandler(rec, req)

			if rec.Code != http.StatusBadGateway {
				t.Errorf("Expected 502, got %d", rec.Code)
			}
		})
	}
}

func TestInternalServerError(t *testing.T) {
	rec := httptest.NewRecorder()

	renderTemplate(rec, "missing-template.html", nil)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("Expected 500, got %d", rec.Code)
	}
}

func TestErrorPages(t *testing.T) {
	codes := []int{
		http.StatusBadRequest,
		http.StatusNotFound,
		http.StatusMethodNotAllowed,
		http.StatusInternalServerError,
		http.StatusBadGateway,
	}

	for _, code := range codes {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			rec := httptest.NewRecorder()

			renderError(rec, code, "Test error message")

			if rec.Code != code {
				t.Errorf("Expected %d, got %d", code, rec.Code)
			}

			if !strings.Contains(rec.Body.String(), "Test error message") {
				t.Error("Error message was not found")
			}

			if !strings.Contains(
				rec.Header().Get("Content-Type"), "text/html",
			) {
				t.Error("Expected HTML error page")
			}
		})
	}
}

func TestTemplateCaching(t *testing.T) {
	if err := loadTemplates(); err != nil {
		t.Fatal(err)
	}

	first := templates

	for i := 0; i < 10; i++ {
		if err := loadTemplates(); err != nil {
			t.Fatal(err)
		}

		if templates != first {
			t.Fatal("Templates were loaded again")
		}
	}

	files := []string{
		"index.html",
		"artist.html",
		"error.html",
	}

	for _, file := range files {
		if templates.Lookup(file) == nil {
			t.Errorf("Missing template: %s", file)
		}
	}
}

func TestConcurrentTemplateRendering(t *testing.T) {
	var wg sync.WaitGroup

	for i := 0; i < 20; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			rec := httptest.NewRecorder()

			data := HomePage{
				Artists: []Artist{
					{ID: 1, Name: "Queen"},
				},
				Count: 1,
			}

			renderTemplate(rec, "index.html", data)

			if rec.Code != http.StatusOK {
				t.Errorf("Expected 200, got %d", rec.Code)
			}

			if !strings.Contains(rec.Body.String(), "Queen") {
				t.Error("Missing artist in rendered template")
			}
		}()
	}

	wg.Wait()
}

func TestFetchDataContextCancellation(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan struct{})
	release := make(chan struct{})

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)

			select {
			case <-r.Context().Done():
				close(cancelled)
			case <-release:
			}
		}),
	)

	defer server.Close()
	defer close(release)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	result := make(chan error, 1)

	go func() {
		var artist Artist

		result <- fetchDataContext(
			ctx,
			server.URL,
			&artist,
		)
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("API request did not start")
	}

	cancel()

	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Expected context cancellation, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("API request was not cancelled")
	}

	select {
	case <-cancelled:
	case <-time.After(3 * time.Second):
		t.Fatal("Server did not detect cancellation")
	}
}

func TestConcurrentCacheRequests(t *testing.T) {
	var requests int32
	var wg sync.WaitGroup

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&requests, 1)

			time.Sleep(100 * time.Millisecond)

			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
			})
		}),
	)

	defer server.Close()

	mockArtistsAPI(t, server.URL)

	for i := 0; i < 20; i++ {
		wg.Add(1)

		go func() {
			defer wg.Done()

			artists, err := fetchArtistsContext(
				context.Background(),
			)

			if err != nil {
				t.Error(err)
				return
			}

			if len(artists) != 1 {
				t.Error("Unexpected number of artists")
				return
			}

			if artists[0].Name != "Queen" {
				t.Error("Unexpected artist name")
			}
		}()
	}

	wg.Wait()

	if atomic.LoadInt32(&requests) != 1 {
		t.Errorf(
			"Expected 1 API request, got %d",
			atomic.LoadInt32(&requests),
		)
	}
}

func TestCacheWaitingCancellation(t *testing.T) {
	var requests int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&requests, 1)

			json.NewEncoder(w).Encode([]Artist{
				{ID: 1, Name: "Queen"},
			})
		}),
	)

	defer server.Close()

	mockArtistsAPI(t, server.URL)

	cacheGate <- struct{}{}

	defer func() {
		<-cacheGate
	}()

	ctx, cancel := context.WithTimeout(
		context.Background(),
		100*time.Millisecond,
	)

	defer cancel()

	result := make(chan error, 1)

	go func() {
		_, err := fetchArtistsContext(ctx)
		result <- err
	}()

	select {
	case err := <-result:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Expected deadline exceeded, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Cache waiting was not cancelled")
	}

	if atomic.LoadInt32(&requests) != 0 {
		t.Error("Unexpected API request")
	}
}

func TestCancelledContext(t *testing.T) {
	var requests int32

	server := httptest.NewServer(
		http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			atomic.AddInt32(&requests, 1)
		}),
	)

	defer server.Close()

	mockArtistsAPI(t, server.URL)

	ctx, cancel := context.WithCancel(context.Background())

	cancel()

	_, err := fetchArtistsContext(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Errorf("Expected context cancellation, got %v", err)
	}

	if atomic.LoadInt32(&requests) != 0 {
		t.Error("API request should not have been sent")
	}
}
