package azure

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob"
	"github.com/Azure/azure-sdk-for-go/sdk/storage/azblob/blockblob"
)

func TestUploadBlockSizeAndLimit(t *testing.T) {
	tests := []struct {
		name string
		size int64
		want int64
	}{
		{"unknown", -1, maxBlockSize},
		{"small", 1, minBlockSize},
		{"over minimum capacity", minBlockSize*int64(blockblob.MaxBlocks) + 1, minBlockSize + 1},
		{"maximum", maxUploadSize, maxBlockSize},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := uploadBlockSize(tt.size)
			if err != nil || got != tt.want {
				t.Fatalf("uploadBlockSize(%d) = %d, %v; want %d", tt.size, got, err, tt.want)
			}
		})
	}
	if _, err := uploadBlockSize(maxUploadSize + 1); !errors.Is(err, errUploadTooLarge) {
		t.Fatalf("oversized upload error = %v", err)
	}
}

func TestUploadLimitReaderRejectsOverflow(t *testing.T) {
	r := &uploadLimitReader{r: strings.NewReader("abcd"), remaining: 3}
	data, err := io.ReadAll(r)
	if string(data) != "abc" || !errors.Is(err, errUploadTooLarge) {
		t.Fatalf("data=%q err=%v", data, err)
	}
}

func TestConditionalUploadAndSizeFailure(t *testing.T) {
	attempts := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts++
		io.Copy(io.Discard, r.Body)
		if r.Header.Get("If-None-Match") != "*" {
			t.Error("conditional commit missing")
		}
		w.Header().Set("x-ms-error-code", "ConditionNotMet")
		w.WriteHeader(412)
	}))
	defer server.Close()
	client, e := azblob.NewClientWithNoCredential(server.URL, nil)
	if e != nil {
		t.Fatal(e)
	}
	p := &Provider{Client: client, Container: "container"}
	if e = p.Put(context.Background(), "archive.dump", strings.NewReader("payload"), 7); e == nil {
		t.Fatal("conditional rejection lost")
	}
	if attempts != 1 {
		t.Fatal("unexpected commit attempts", attempts)
	}
	if e = p.Put(context.Background(), "bad-size.dump", strings.NewReader("payload"), 8); e == nil {
		t.Fatal("size mismatch accepted")
	}
	if attempts != 1 {
		t.Fatal("size failure reached commit")
	}
	if e = p.Put(context.Background(), "too-large.dump", strings.NewReader("payload"), maxUploadSize+1); !errors.Is(e, errUploadTooLarge) {
		t.Fatal("oversized object was not rejected", e)
	}
}
