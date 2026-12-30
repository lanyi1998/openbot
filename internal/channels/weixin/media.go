package weixin

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/md5"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"project/internal/attachments"
	"project/internal/channels"
)

const cdnBase = "https://novac2c.cdn.weixin.qq.com/c2c"

type mediaRef struct {
	Param string `json:"encrypt_query_param"`
	Key   string `json:"aes_key"`
	URL   string `json:"full_url"`
}

type mediaItem struct {
	Media mediaRef `json:"media"`
	Key   string   `json:"aeskey"`
	Name  string   `json:"file_name"`
}

func (p *Plugin) attachment(item mediaItem, fallback string, plainImage bool) channels.Attachment {
	name := item.Name
	if name == "" {
		name = fallback
	}
	return channels.Attachment{Name: name, Fetch: func(ctx context.Context) ([]byte, error) {
		return p.download(ctx, item, plainImage)
	}}
}

// The CDN uses separate, pre-authorized URLs. Never forward the bot token
// or follow a user-supplied URL outside the Weixin CDN.
func (p *Plugin) transfer(ctx context.Context, endpoint string, body []byte) (*http.Response, error) {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || !strings.HasSuffix(u.Hostname(), ".cdn.weixin.qq.com") {
		return nil, attachments.ErrInvalid
	}
	var reader io.Reader
	method := http.MethodGet
	if body != nil {
		reader = bytes.NewReader(body)
		method = http.MethodPost
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, attachments.ErrInvalid
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/octet-stream")
	}
	res, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errors.New("Weixin CDN transfer failed")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		if res.StatusCode >= 400 && res.StatusCode < 500 && res.StatusCode != 429 {
			return nil, attachments.ErrInvalid
		}
		return nil, fmt.Errorf("Weixin CDN HTTP %d", res.StatusCode)
	}
	return res, nil
}

func (p *Plugin) download(ctx context.Context, item mediaItem, plainImage bool) ([]byte, error) {
	m := item.Media
	endpoint := m.URL
	if endpoint == "" {
		if m.Param == "" {
			return nil, attachments.ErrInvalid
		}
		endpoint = cdnBase + "/download?encrypted_query_param=" + url.QueryEscape(m.Param)
	}
	var key []byte
	var err error
	switch {
	case item.Key != "":
		key, err = hex.DecodeString(item.Key)
	case m.Key != "":
		key, err = base64.StdEncoding.DecodeString(m.Key)
		if err == nil && len(key) == 32 {
			key, err = hex.DecodeString(string(key))
		}
	case !plainImage:
		return nil, attachments.ErrInvalid
	}
	if err != nil || (key != nil && len(key) != aes.BlockSize) {
		return nil, attachments.ErrInvalid
	}
	res, err := p.transfer(ctx, endpoint, nil)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	const maxCipher = attachments.MaxFileSize + aes.BlockSize
	if res.ContentLength > maxCipher {
		return nil, attachments.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, maxCipher+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxCipher || len(data) == 0 {
		return nil, attachments.ErrInvalid
	}
	if key != nil {
		data, err = decryptMedia(data, key)
	}
	if len(data) > attachments.MaxFileSize {
		return nil, attachments.ErrInvalid
	}
	return data, err
}

// iLink encrypts original media in independent AES-128 blocks with PKCS#7 padding.
func decryptMedia(data, key []byte) ([]byte, error) {
	if len(data) == 0 || len(data)%aes.BlockSize != 0 || len(key) != aes.BlockSize {
		return nil, attachments.ErrInvalid
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	for i := 0; i < len(data); i += aes.BlockSize {
		block.Decrypt(data[i:], data[i:])
	}
	n := int(data[len(data)-1])
	if n < 1 || n > aes.BlockSize || !bytes.Equal(data[len(data)-n:], bytes.Repeat([]byte{byte(n)}, n)) {
		return nil, attachments.ErrInvalid
	}
	return data[:len(data)-n], nil
}

func encryptMedia(data, key []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	pad := aes.BlockSize - len(data)%aes.BlockSize
	buf := make([]byte, len(data)+pad)
	copy(buf, data)
	copy(buf[len(data):], bytes.Repeat([]byte{byte(pad)}, pad))
	for i := 0; i < len(buf); i += aes.BlockSize {
		block.Encrypt(buf[i:], buf[i:])
	}
	return buf, nil
}

func (p *Plugin) SendFile(ctx context.Context, state, route, id, name, mime string, data []byte) error {
	var s session
	if err := json.Unmarshal([]byte(state), &s); err != nil || s.Token == "" || s.Owner == "" {
		return channels.ErrExpired
	}
	if len(data) > attachments.MaxFileSize {
		return attachments.ErrInvalid
	}
	kind := 3
	if attachments.IsImage(mime) {
		kind = 1
	} else if strings.HasPrefix(mime, "video/") || (mime == "application/octet-stream" && strings.EqualFold(filepath.Ext(name), ".mp4")) {
		kind = 2
	}
	var random [32]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	fileID := hex.EncodeToString(random[:16])
	key := random[16:]
	rawSize := len(data)
	sum := md5.Sum(data) // Required by getuploadurl for the original payload.
	cipher, err := encryptMedia(data, key)
	if err != nil {
		return err
	}
	r, err := p.call(ctx, s, "getuploadurl", map[string]any{
		"filekey": fileID, "media_type": kind, "to_user_id": s.Owner, "rawsize": rawSize, "rawfilemd5": hex.EncodeToString(sum[:]),
		"filesize": len(cipher), "no_need_thumb": true, "aeskey": hex.EncodeToString(key),
	})
	if err != nil {
		return err
	}
	endpoint := r.UploadURL
	if endpoint == "" {
		if r.UploadParam == "" {
			return errors.New("missing Weixin upload URL")
		}
		endpoint = cdnBase + "/upload?encrypted_query_param=" + url.QueryEscape(r.UploadParam) + "&filekey=" + fileID
	}
	res, err := p.transfer(ctx, endpoint, cipher)
	if err != nil {
		return err
	}
	res.Body.Close()
	param := res.Header.Get("X-Encrypted-Param")
	if param == "" {
		return errors.New("missing Weixin download parameter")
	}
	ref := map[string]any{"encrypt_query_param": param, "aes_key": base64.StdEncoding.EncodeToString([]byte(hex.EncodeToString(key))), "encrypt_type": 1}
	var item map[string]any
	switch kind {
	case 1:
		item = map[string]any{"type": 2, "image_item": map[string]any{"media": ref, "mid_size": len(cipher)}}
	case 2:
		item = map[string]any{"type": 5, "video_item": map[string]any{"media": ref, "video_size": len(cipher)}}
	default:
		item = map[string]any{"type": 4, "file_item": map[string]any{"media": ref, "file_name": name, "len": strconv.Itoa(rawSize)}}
	}
	return p.sendItem(ctx, s, route, id, item)
}
