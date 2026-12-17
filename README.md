# Groupie Tracker

## Description

Groupie Tracker is a web application developed using Go that retrieves and displays information about musical artists, bands, concert locations, and concert dates through an external REST API.

## Features

- Display artists and bands with their images.
- Search artists by name.
- View artist details and band members.
- Display creation dates and first album release dates.
- Display concert locations and dates.
- Display relationships between concert locations and dates.
- Responsive and user-friendly interface.
- Concurrent API requests using goroutines and channels.
- Thread-safe API caching.
- HTML template caching.
- HTTP request cancellation and timeouts.
- Custom error pages.

## Technologies

- Go (Golang)
- HTML5
- CSS3
- REST API
- Go Standard Library

## API

The application uses the following API:

https://groupietrackers.01edu.ai/api

Endpoints:

- `/artists`
- `/locations`
- `/dates`
- `/relation`

## Project Structure

```text
groupie-tracker/
├── main.go
├── main_test.go
├── go.mod
├── README.md
├── .gitignore
├── static/
│   └── style.css
└── templates/
    ├── index.html
    ├── artist.html
    └── error.html
```

## Installation and Usage

Make sure Go is installed on your system.

Navigate to the project directory and run:

```bash
go run .
```

Open your browser and visit:

```text
http://localhost:8080
```

## Testing

Run unit tests:

```bash
go test -v ./...
```

Check code coverage:

```bash
go test -cover ./...
```

Run race detection:

```bash
go test -race ./...
```

Race detection requires a supported environment with CGO enabled and a compatible C compiler.

Check code quality:

```bash
go vet ./...
```

Build the application:

```bash
go build ./...
```

## Error Handling

The application handles the following HTTP errors:

- 400 — Bad Request
- 404 — Not Found
- 405 — Method Not Allowed
- 500 — Internal Server Error
- 502 — Bad Gateway

## Performance

The application improves performance by caching artist data for five minutes, caching HTML templates, and fetching concert information concurrently.

## Author

Peter Adeeb

## Project

Groupie Tracker — 01 Edu