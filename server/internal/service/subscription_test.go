package service

import (
	"context"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"v2ray-server/internal/constants"
	"v2ray-server/internal/database"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestParseAndNormalizeSubscriptionURLs(t *testing.T) {
	raw := "  https://a.example/sub \r\n\n https://b.example/sub\nhttps://a.example/sub \n  "
	got := parseSubscriptionURLs(raw)
	want := []string{"https://a.example/sub", "https://b.example/sub"}
	if !slices.Equal(got, want) {
		t.Fatalf("parseSubscriptionURLs = %v, want %v", got, want)
	}

	norm, err := normalizeSubscriptionURL(raw)
	if err != nil {
		t.Fatalf("normalizeSubscriptionURL error: %v", err)
	}
	if norm != "https://a.example/sub\nhttps://b.example/sub" {
		t.Fatalf("normalizeSubscriptionURL = %q", norm)
	}

	if _, err := normalizeSubscriptionURL(" \r\n\t "); err == nil {
		t.Fatalf("expected error for blank URLs")
	}
}

func TestFetchWithFallback(t *testing.T) {
	db, err := database.Init(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("db init: %v", err)
	}
	defer database.Close(db)
	logSvc := NewLogService(db)
	defer logSvc.Close()

	var seenIfNoneMatch []string
	svc := &SubscriptionService{
		logger: logSvc.NewTaggedLogger(constants.TagSubscription),
		client: &http.Client{
			Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
				seenIfNoneMatch = append(seenIfNoneMatch, req.Header.Get("If-None-Match"))
				switch req.URL.String() {
				case "https://m1.example/sub":
					return nil, errors.New("connection reset by peer")
				case "https://m2.example/sub":
					return &http.Response{
						StatusCode: http.StatusOK,
						Header:     http.Header{"Etag": []string{`"v2"`}},
						Body:       io.NopCloser(strings.NewReader("vless://node")),
					}, nil
				default:
					return &http.Response{
						StatusCode: http.StatusBadGateway,
						Body:       io.NopCloser(strings.NewReader("")),
					}, nil
				}
			}),
		},
	}

	body, etag, notMod, err := svc.fetchWithFallback(
		context.Background(), 1,
		[]string{"https://m1.example/sub", "https://m2.example/sub"},
		`"v1"`,
	)
	if err != nil {
		t.Fatalf("expected fallback success, got %v", err)
	}
	if notMod || string(body) != "vless://node" || etag != "" {
		t.Fatalf("unexpected result: body=%q etag=%q notMod=%v", string(body), etag, notMod)
	}
	// 仅首地址携带 If-None-Match，备用镜像不带旧 ETag
	if !slices.Equal(seenIfNoneMatch, []string{`"v1"`, ""}) {
		t.Fatalf("expected If-None-Match [%q, %q], got %v", `"v1"`, "", seenIfNoneMatch)
	}

	// 全部失败时返回聚合提示
	_, _, _, err = svc.fetchWithFallback(
		context.Background(), 1,
		[]string{"https://m1.example/sub", "https://m3.example/sub"},
		"",
	)
	if err == nil || !strings.Contains(err.Error(), "全部 2 个镜像拉取失败") {
		t.Fatalf("expected all-mirrors-failed error, got %v", err)
	}
}
