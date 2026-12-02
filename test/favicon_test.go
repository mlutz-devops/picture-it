package test

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"michaellutz.org/picture-it/internal/config"
	"michaellutz.org/picture-it/internal/server"
)

func TestFavicons(t *testing.T) {
	t.Chdir("..")
	app := server.BuildApp(config.Config{})

	for _, tc := range []struct {
		url         string
		file        string
		contentType string
	}{
		{"/favicon.ico", "static/images/favicon.ico", "image/"},
		{"/static/images/favicon.svg", "static/images/favicon.svg", "image/svg+xml"},
	} {
		t.Run(tc.url, func(t *testing.T) {
			response, err := app.Test(httptest.NewRequest("GET", tc.url, nil))
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != 200 {
				t.Fatalf("status = %d, want 200", response.StatusCode)
			}
			if got := response.Header.Get("Content-Type"); !strings.HasPrefix(got, tc.contentType) {
				t.Errorf("Content-Type = %q, want prefix %q", got, tc.contentType)
			}
			body, err := io.ReadAll(response.Body)
			if err != nil {
				t.Fatal(err)
			}
			want, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(body, want) {
				t.Error("response does not match favicon file")
			}
		})
	}
}
