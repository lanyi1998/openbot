package weixin

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"project/internal/attachments"
)

func TestMediaRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		name, kind, wantName string
		upload, item         int
	}{
		{"photo.png", "image/png", "", 1, 2}, {"记录.pdf", "application/pdf", "记录.pdf", 3, 4}, {"clip.mp4", "video/mp4", "video.mp4", 2, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			p := New()
			data := []byte("payload-16-bytes")
			var key string
			var encoded []byte
			var item json.RawMessage
			p.client.Transport = transport(func(r *http.Request) (*http.Response, error) {
				res := &http.Response{StatusCode: 200, Header: http.Header{}}
				var body []byte
				if r.URL.Hostname() == "novac2c.cdn.weixin.qq.com" && r.Header.Get("Authorization") != "" {
					t.Fatal("leaked account token to CDN")
				}
				switch r.URL.Path {
				case "/ilink/bot/getuploadurl":
					var meta struct {
						Type int    `json:"media_type"`
						Key  string `json:"aeskey"`
						Size int    `json:"filesize"`
						Raw  int    `json:"rawsize"`
					}
					if err := json.NewDecoder(r.Body).Decode(&meta); err != nil || meta.Type != tc.upload || meta.Size != 32 || meta.Raw != 16 {
						t.Fatal(meta, err)
					}
					key = meta.Key
					body = []byte(`{"upload_param":"a+b"}`)
				case "/c2c/upload":
					if r.URL.Query().Get("encrypted_query_param") != "a+b" || r.URL.Query().Get("filekey") == "" || r.Method != "POST" {
						t.Fatal(r.URL)
					}
					var err error
					encoded, err = io.ReadAll(r.Body)
					if err != nil || len(encoded) != 32 || bytes.HasPrefix(encoded, data) {
						t.Fatal("invalid upload", err)
					}
					res.Header.Set("X-Encrypted-Param", "reference")
				case "/ilink/bot/sendmessage":
					var request struct {
						Msg struct {
							Items []json.RawMessage `json:"item_list"`
							Route string            `json:"context_token"`
						}
					}
					if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Msg.Route != "route" || len(request.Msg.Items) != 1 {
						t.Fatal(err)
					}
					item = request.Msg.Items[0]
					if !strings.Contains(string(item), fmt.Sprintf(`"type":%d`, tc.item)) || !strings.Contains(string(item), base64.StdEncoding.EncodeToString([]byte(key))) || !strings.Contains(string(item), "reference") {
						t.Fatal(string(item))
					}
					body = []byte(`{"ret":0}`)
				case "/ilink/bot/getupdates":
					body = []byte(`{"msgs":[{"message_id":42,"message_type":1,"from_user_id":"me","context_token":"route","item_list":[` + string(item) + `]}]}`)
				case "/c2c/download":
					if r.URL.Query().Get("encrypted_query_param") != "reference" {
						t.Fatal(r.URL)
					}
					body = encoded
				default:
					t.Fatal(r.URL)
				}
				res.Body = io.NopCloser(bytes.NewReader(body))
				return res, nil
			})
			state, err := json.Marshal(session{Base: origin, Owner: "me", Token: "token"})
			if err != nil {
				t.Fatal(err)
			}
			if err = p.SendFile(ctx, string(state), "route", "id", tc.name, tc.kind, bytes.Clone(data)); err != nil {
				t.Fatal(err)
			}
			events, _, err := p.Receive(ctx, string(state), "")
			if err != nil || len(events) != 1 || len(events[0].Files) != 1 || events[0].Files[0].Name != tc.wantName {
				t.Fatal(events, err)
			}
			got, err := events[0].Files[0].Fetch(ctx)
			if err != nil || !bytes.Equal(got, data) {
				t.Fatal(string(got), err)
			}
			raw, err := hex.DecodeString(key)
			if err != nil {
				t.Fatal(err)
			}
			direct := mediaItem{Media: mediaRef{Param: "reference", Key: base64.StdEncoding.EncodeToString(raw)}}
			if got, err = p.download(ctx, direct, false); err != nil || !bytes.Equal(got, data) {
				t.Fatal("raw key", err)
			}
		})
	}
}

func TestMediaRejectsInvalidInputs(t *testing.T) {
	p := New()
	p.client.Transport = transport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected request"); return nil, nil })
	for _, endpoint := range []string{"https://example.org/file", "http://novac2c.cdn.weixin.qq.com/a", "https://cdn.weixin.qq.com.example.org/"} {
		if _, err := p.download(context.Background(), mediaItem{Media: mediaRef{URL: endpoint}}, true); !errors.Is(err, attachments.ErrInvalid) {
			t.Fatal(endpoint, err)
		}
	}
	if _, err := decryptMedia([]byte("partial"), make([]byte, 16)); !errors.Is(err, attachments.ErrInvalid) {
		t.Fatal(err)
	}
}
