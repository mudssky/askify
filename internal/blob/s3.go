package blob

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"
)

// S3Options 配置 S3 兼容对象存储客户端（零第三方 SDK 依赖，纯 Go AWS Signature V4）。
// 默认使用 ForcePathStyle=true，原生适配 RustFS / MinIO；阿里云 OSS 可将 ForcePathStyle 设为 false。
type S3Options struct {
	Endpoint       string
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
	Prefix         string
	ForcePathStyle bool
	DirectUpload   bool
	Client         *http.Client
}

// S3Store 实现基于标准 S3 兼容协议的资产上传与读取后端（支持 RustFS / 阿里云 OSS / R2 / MinIO）。
type S3Store struct {
	endpoint       *url.URL
	publicEndpoint *url.URL
	region         string
	bucket         string
	accessKey      string
	secretKey      string
	prefix         string
	forcePathStyle bool
	directUpload   bool
	client         *http.Client
}

// NewS3Store 校验并初始化 S3 兼容对象存储后端。
func NewS3Store(opts S3Options) (*S3Store, error) {
	ep := strings.TrimSpace(opts.Endpoint)
	if ep == "" {
		return nil, fmt.Errorf("%w: s3 endpoint is required", ErrInvalidBlob)
	}
	if !strings.HasPrefix(ep, "http://") && !strings.HasPrefix(ep, "https://") {
		ep = "http://" + ep
	}
	parsed, err := url.Parse(strings.TrimRight(ep, "/"))
	if err != nil || parsed.Host == "" {
		return nil, fmt.Errorf("%w: invalid s3 endpoint %q", ErrInvalidBlob, opts.Endpoint)
	}
	pubParsed := parsed
	if pub := strings.TrimSpace(opts.PublicEndpoint); pub != "" {
		if !strings.HasPrefix(pub, "http://") && !strings.HasPrefix(pub, "https://") {
			pub = "http://" + pub
		}
		p, pErr := url.Parse(strings.TrimRight(pub, "/"))
		if pErr != nil || p.Host == "" {
			return nil, fmt.Errorf("%w: invalid s3 public_endpoint %q", ErrInvalidBlob, opts.PublicEndpoint)
		}
		pubParsed = p
	}
	bucket := strings.Trim(strings.TrimSpace(opts.Bucket), "/")
	if bucket == "" {
		return nil, fmt.Errorf("%w: s3 bucket is required", ErrInvalidBlob)
	}
	if strings.TrimSpace(opts.AccessKey) == "" || strings.TrimSpace(opts.SecretKey) == "" {
		return nil, fmt.Errorf("%w: s3 access_key and secret_key are required", ErrInvalidBlob)
	}
	region := strings.TrimSpace(opts.Region)
	if region == "" {
		region = "us-east-1"
	}
	prefix := strings.Trim(strings.TrimSpace(opts.Prefix), "/")
	if prefix == "" {
		prefix = "askify"
	}
	client := opts.Client
	if client == nil {
		client = &http.Client{Timeout: 60 * time.Second}
	}

	return &S3Store{
		endpoint:       parsed,
		publicEndpoint: pubParsed,
		region:         region,
		bucket:         bucket,
		accessKey:      strings.TrimSpace(opts.AccessKey),
		secretKey:      strings.TrimSpace(opts.SecretKey),
		prefix:         prefix,
		forcePathStyle: opts.ForcePathStyle,
		directUpload:   opts.DirectUpload,
		client:         client,
	}, nil
}

// Driver 返回 "s3"。
func (s *S3Store) Driver() string {
	return "s3"
}

// DirectUploadEnabled 返回是否启用了 CLI 预签名直传模式。
func (s *S3Store) DirectUploadEnabled() bool {
	return s.directUpload
}

// PresignPutFile 签发 AWS SigV4 Query String 预签名 PUT URL，供 CLI 跳过服务端直接将文件上传至 RustFS/OSS。
func (s *S3Store) PresignPutFile(id, contentType string, ttlSeconds int) (*PresignResult, error) {
	if err := ValidateBlobID(id); err != nil {
		return nil, err
	}
	if ttlSeconds <= 0 || ttlSeconds > 3600 {
		ttlSeconds = 600
	}

	key := s.objectKey(id, "payload")
	rawBase, canonicalURI, hostHeader := s.buildRequestURLWithEndpoint(s.publicEndpoint, key)
	now := time.Now().UTC()
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")
	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)

	// Query 参数按字典序构造规范查询串（AWS SigV4 规范要求）。
	queryPairs := [][2]string{
		{"X-Amz-Algorithm", "AWS4-HMAC-SHA256"},
		{"X-Amz-Credential", s.accessKey + "/" + credentialScope},
		{"X-Amz-Date", amzDate},
		{"X-Amz-Expires", fmt.Sprintf("%d", ttlSeconds)},
		{"X-Amz-SignedHeaders", "host"},
	}
	var qParts []string
	for _, kv := range queryPairs {
		qParts = append(qParts, awsURIEscape(kv[0])+"="+awsURIEscape(kv[1]))
	}
	canonicalQuery := strings.Join(qParts, "&")

	canonicalHeaders := fmt.Sprintf("host:%s\n", hostHeader)
	canonicalRequest := strings.Join([]string{
		http.MethodPut,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		"host",
		"UNSIGNED-PAYLOAD",
	}, "\n")

	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	uploadURL := rawBase + "?" + canonicalQuery + "&X-Amz-Signature=" + signature
	headers := map[string]string{}
	if ct := strings.TrimSpace(contentType); ct != "" {
		headers["Content-Type"] = ct
	}
	return &PresignResult{
		BlobID:    id,
		Method:    http.MethodPut,
		UploadURL: uploadURL,
		Headers:   headers,
		ExpiresAt: now.Add(time.Duration(ttlSeconds) * time.Second).Format(time.RFC3339),
	}, nil
}

// CompleteFileUpload 在 CLI 直传 payload 完成后，验证对象已落桶并写入 meta.json 正式完成登记。
func (s *S3Store) CompleteFileUpload(ctx context.Context, meta *Meta) (*Meta, error) {
	if meta == nil {
		return nil, fmt.Errorf("%w: meta is required", ErrInvalidBlob)
	}
	if err := ValidateBlobID(meta.ID); err != nil {
		return nil, err
	}
	// 用 HEAD/GET 确认对象确实已直传成功，防止脏元数据。
	size, err := s.headObject(ctx, s.objectKey(meta.ID, "payload"))
	if err != nil {
		return nil, err
	}
	cleanName := SanitizeFilename(meta.Filename)
	ct := strings.TrimSpace(meta.ContentType)
	if ct == "" || ct == "application/octet-stream" {
		ct = DetectContentType(cleanName, nil)
	}
	finalSize := meta.Size
	if size >= 0 {
		finalSize = size
	}
	finalMeta := &Meta{
		ID:          meta.ID,
		Kind:        KindFile,
		Filename:    cleanName,
		ContentType: ct,
		Size:        finalSize,
	}
	raw, err := json.Marshal(finalMeta)
	if err != nil {
		return nil, err
	}
	if err := s.putObject(ctx, s.objectKey(finalMeta.ID, "meta.json"), "application/json", raw); err != nil {
		return nil, err
	}
	return finalMeta, nil
}

// PutFile 将单文件按 SHA-256 去重上传到 S3 兼容对象存储。
func (s *S3Store) PutFile(ctx context.Context, filename, contentType string, r io.Reader, maxBytes int64) (*Meta, error) {
	cleanName := SanitizeFilename(filename)
	var reader io.Reader = r
	if maxBytes > 0 {
		reader = io.LimitReader(r, maxBytes+1)
	}
	data, err := io.ReadAll(reader)
	if err != nil {
		return nil, fmt.Errorf("read upload file: %w", err)
	}
	if maxBytes > 0 && int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("%w: file exceeds %d bytes", ErrTooLarge, maxBytes)
	}

	sum := sha256.Sum256(data)
	id := "f-" + hex.EncodeToString(sum[:16])

	ct := strings.TrimSpace(contentType)
	if ct == "" || ct == "application/octet-stream" {
		ct = DetectContentType(cleanName, data)
	}

	if err := s.putObject(ctx, s.objectKey(id, "payload"), ct, data); err != nil {
		return nil, err
	}

	meta := &Meta{
		ID:          id,
		Kind:        KindFile,
		Filename:    cleanName,
		ContentType: ct,
		Size:        int64(len(data)),
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	if err := s.putObject(ctx, s.objectKey(id, "meta.json"), "application/json", metaBytes); err != nil {
		return nil, err
	}
	return meta, nil
}

// PutArchive 将多文件静态 HTML 目录安全解包并按前缀写入对象存储，
// 浏览时服务端可按子路径直接流式读取每个 HTML/JS/CSS 文件。
func (s *S3Store) PutArchive(ctx context.Context, name string, r io.Reader, maxBytes int64) (*Meta, error) {
	hashHex, entries, totalSize, err := readSafeArchive(r, maxBytes)
	if err != nil {
		return nil, err
	}

	id := "d-" + hashHex[:32]
	entryFile := ""
	relPaths := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.RelPath == "index.html" {
			entryFile = "index.html"
		}
		relPaths = append(relPaths, entry.RelPath)
		key := s.objectKey(id, path.Join("files", entry.RelPath))
		if err := s.putObject(ctx, key, entry.ContentType, entry.Data); err != nil {
			return nil, fmt.Errorf("upload archive entry %s: %w", entry.RelPath, err)
		}
	}
	slices.Sort(relPaths)
	if entryFile == "" && len(entries) > 0 {
		entryFile = entries[0].RelPath
	}

	meta := &Meta{
		ID:          id,
		Kind:        KindArchive,
		Filename:    SanitizeFilename(name),
		ContentType: "text/html; charset=utf-8",
		Size:        totalSize,
		EntryFile:   entryFile,
		Files:       relPaths,
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return nil, err
	}
	if err := s.putObject(ctx, s.objectKey(id, "meta.json"), "application/json", metaBytes); err != nil {
		return nil, err
	}
	return meta, nil
}

// Stat 从对象存储读取 blob 的 meta.json。
func (s *S3Store) Stat(ctx context.Context, id string) (*Meta, error) {
	if err := ValidateBlobID(id); err != nil {
		return nil, err
	}
	rc, _, _, err := s.getObject(ctx, s.objectKey(id, "meta.json"))
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	var meta Meta
	if err := json.NewDecoder(io.LimitReader(rc, 256*1024)).Decode(&meta); err != nil {
		return nil, fmt.Errorf("decode s3 blob meta: %w", err)
	}
	return &meta, nil
}

// Open 从对象存储流式读取单文件或目录子文件。
func (s *S3Store) Open(ctx context.Context, id, subPath string) (io.ReadCloser, string, int64, error) {
	meta, err := s.Stat(ctx, id)
	if err != nil {
		return nil, "", 0, err
	}
	cleanSub, err := CleanSubPath(subPath)
	if err != nil {
		return nil, "", 0, err
	}

	if meta.Kind == KindFile {
		if cleanSub != "" && cleanSub != meta.Filename {
			return nil, "", 0, ErrNotFound
		}
		rc, ct, sz, err := s.getObject(ctx, s.objectKey(id, "payload"))
		if err != nil {
			return nil, "", 0, err
		}
		if meta.ContentType != "" {
			ct = meta.ContentType
		}
		return rc, ct, sz, nil
	}

	if cleanSub == "" {
		cleanSub = meta.EntryFile
		if cleanSub == "" {
			cleanSub = "index.html"
		}
	}
	rc, ct, sz, err := s.getObject(ctx, s.objectKey(id, path.Join("files", cleanSub)))
	if err != nil {
		return nil, "", 0, err
	}
	if ct == "" || ct == "application/octet-stream" {
		ct = DetectContentType(cleanSub, nil)
	}
	return rc, ct, sz, nil
}

// ListArchiveFiles 返回归档型 Blob 内部全部有序相对路径（优先读取 meta.Files，兼容存量归档调用 S3 ListObjectsV2）。
func (s *S3Store) ListArchiveFiles(ctx context.Context, id string) ([]string, error) {
	meta, err := s.Stat(ctx, id)
	if err != nil {
		return nil, err
	}
	if meta.Kind != KindArchive {
		return nil, fmt.Errorf("%w: blob %s is not an archive", ErrInvalidBlob, id)
	}
	if len(meta.Files) > 0 {
		out := slices.Clone(meta.Files)
		slices.Sort(out)
		return out, nil
	}

	prefix := strings.TrimPrefix(s.objectKey(id, "files"), "/") + "/"
	keys, err := s.listObjectsV2(ctx, prefix)
	if err != nil {
		return nil, err
	}
	rels := make([]string, 0, len(keys))
	for _, key := range keys {
		rel, ok := strings.CutPrefix(strings.TrimPrefix(key, "/"), prefix)
		if !ok || rel == "" || strings.HasSuffix(rel, "/") {
			continue
		}
		cleanRel, cleanErr := CleanSubPath(rel)
		if cleanErr != nil || cleanRel == "" {
			continue
		}
		rels = append(rels, cleanRel)
	}
	slices.Sort(rels)
	return rels, nil
}

type s3ListBucketResult struct {
	IsTruncated           bool   `xml:"IsTruncated"`
	NextContinuationToken string `xml:"NextContinuationToken"`
	Contents              []struct {
		Key string `xml:"Key"`
	} `xml:"Contents"`
}

func (s *S3Store) listObjectsV2(ctx context.Context, prefix string) ([]string, error) {
	basePath := strings.TrimRight(s.endpoint.Path, "/")
	normHost := normalizeS3Host(s.endpoint.Scheme, s.endpoint.Host)
	canonicalURI := basePath + "/"
	hostHeader := s.bucket + "." + normHost
	if s.forcePathStyle {
		canonicalURI = basePath + "/" + url.PathEscape(s.bucket)
		hostHeader = normHost
	}

	var keys []string
	token := ""
	for {
		params := [][2]string{
			{"list-type", "2"},
			{"prefix", prefix},
		}
		if token != "" {
			params = append(params, [2]string{"continuation-token", token})
		}
		slices.SortFunc(params, func(a, b [2]string) int {
			return strings.Compare(a[0], b[0])
		})
		parts := make([]string, 0, len(params))
		for _, kv := range params {
			parts = append(parts, awsURIEscape(kv[0])+"="+awsURIEscape(kv[1]))
		}
		canonicalQuery := strings.Join(parts, "&")
		rawURL := fmt.Sprintf("%s://%s%s?%s", s.endpoint.Scheme, hostHeader, canonicalURI, canonicalQuery)

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, http.NoBody)
		if err != nil {
			return nil, err
		}
		req.Host = hostHeader
		s.signV4WithQuery(req, canonicalURI, canonicalQuery, hostHeader, sha256Hex(nil), time.Now().UTC())

		resp, err := s.client.Do(req)
		if err != nil {
			return nil, fmt.Errorf("s3 list %s: %w", prefix, err)
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
		_ = resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("s3 list read %s: %w", prefix, readErr)
		}
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("s3 list %s returned %d: %s", prefix, resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var parsed s3ListBucketResult
		if err := xml.Unmarshal(body, &parsed); err != nil {
			return nil, fmt.Errorf("decode s3 list response: %w", err)
		}
		for _, item := range parsed.Contents {
			if item.Key != "" {
				keys = append(keys, item.Key)
			}
		}
		if !parsed.IsTruncated || parsed.NextContinuationToken == "" {
			break
		}
		token = parsed.NextContinuationToken
	}
	return keys, nil
}

func (s *S3Store) objectKey(id, suffix string) string {
	return path.Join(s.prefix, "blobs", id, suffix)
}

func (s *S3Store) buildRequestURL(key string) (rawURL string, canonicalURI string, hostHeader string) {
	return s.buildRequestURLWithEndpoint(s.endpoint, key)
}

func (s *S3Store) buildRequestURLWithEndpoint(ep *url.URL, key string) (rawURL string, canonicalURI string, hostHeader string) {
	u := *ep
	encodedKey := encodeS3Key(key)
	basePath := strings.TrimRight(u.Path, "/")
	normHost := normalizeS3Host(u.Scheme, u.Host)

	if s.forcePathStyle {
		canonicalURI = basePath + "/" + url.PathEscape(s.bucket) + "/" + encodedKey
		hostHeader = normHost
	} else {
		canonicalURI = basePath + "/" + encodedKey
		hostHeader = s.bucket + "." + normHost
	}
	rawURL = fmt.Sprintf("%s://%s%s", u.Scheme, hostHeader, canonicalURI)
	return rawURL, canonicalURI, hostHeader
}

// normalizeS3Host 去除 http:80 与 https:443 默认端口，避免与 Go http.Client 实际发送的 Host 头不一致导致 SigV4 验签失败。
func normalizeS3Host(scheme, host string) string {
	if strings.EqualFold(scheme, "http") && strings.HasSuffix(host, ":80") {
		return strings.TrimSuffix(host, ":80")
	}
	if strings.EqualFold(scheme, "https") && strings.HasSuffix(host, ":443") {
		return strings.TrimSuffix(host, ":443")
	}
	return host
}

func (s *S3Store) headObject(ctx context.Context, key string) (int64, error) {
	rawURL, canonicalURI, hostHeader := s.buildRequestURL(key)
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, rawURL, nil)
	if err != nil {
		return -1, err
	}
	req.Host = hostHeader
	s.signV4(req, canonicalURI, hostHeader, sha256Hex(nil), time.Now().UTC())

	resp, err := s.client.Do(req)
	if err != nil {
		return -1, fmt.Errorf("s3 head %s: %w", key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return -1, ErrNotFound
	}
	if resp.StatusCode >= 300 {
		return -1, fmt.Errorf("s3 head %s returned %d", key, resp.StatusCode)
	}
	return resp.ContentLength, nil
}

func (s *S3Store) putObject(ctx context.Context, key, contentType string, data []byte) error {
	rawURL, canonicalURI, hostHeader := s.buildRequestURL(key)
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, rawURL, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Host = hostHeader
	req.ContentLength = int64(len(data))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	s.signV4(req, canonicalURI, hostHeader, sha256Hex(data), time.Now().UTC())

	resp, err := s.client.Do(req)
	if err != nil {
		return fmt.Errorf("s3 put %s: %w", key, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("s3 put %s returned %d: %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return nil
}

func (s *S3Store) getObject(ctx context.Context, key string) (io.ReadCloser, string, int64, error) {
	rawURL, canonicalURI, hostHeader := s.buildRequestURL(key)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Host = hostHeader
	s.signV4(req, canonicalURI, hostHeader, sha256Hex(nil), time.Now().UTC())

	resp, err := s.client.Do(req)
	if err != nil {
		return nil, "", 0, fmt.Errorf("s3 get %s: %w", key, err)
	}
	if resp.StatusCode == http.StatusNotFound {
		_ = resp.Body.Close()
		return nil, "", 0, ErrNotFound
	}
	if resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		_ = resp.Body.Close()
		return nil, "", 0, fmt.Errorf("s3 get %s returned %d: %s", key, resp.StatusCode, strings.TrimSpace(string(msg)))
	}
	return resp.Body, resp.Header.Get("Content-Type"), resp.ContentLength, nil
}

// signV4 实现标准 AWS Signature Version 4 请求签名，零外部依赖即可对接 RustFS / 阿里云 OSS / R2 / MinIO。
func (s *S3Store) signV4(req *http.Request, canonicalURI, hostHeader, payloadHash string, now time.Time) {
	s.signV4WithQuery(req, canonicalURI, "", hostHeader, payloadHash, now)
}

func (s *S3Store) signV4WithQuery(req *http.Request, canonicalURI, canonicalQuery, hostHeader, payloadHash string, now time.Time) {
	amzDate := now.Format("20060102T150405Z")
	dateStamp := now.Format("20060102")

	req.Header.Set("X-Amz-Date", amzDate)
	req.Header.Set("X-Amz-Content-Sha256", payloadHash)

	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n", hostHeader, payloadHash, amzDate)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonicalRequest := strings.Join([]string{
		req.Method,
		canonicalURI,
		canonicalQuery,
		canonicalHeaders,
		signedHeaders,
		payloadHash,
	}, "\n")

	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", dateStamp, s.region)
	stringToSign := strings.Join([]string{
		"AWS4-HMAC-SHA256",
		amzDate,
		credentialScope,
		sha256Hex([]byte(canonicalRequest)),
	}, "\n")

	kDate := hmacSHA256([]byte("AWS4"+s.secretKey), dateStamp)
	kRegion := hmacSHA256(kDate, s.region)
	kService := hmacSHA256(kRegion, "s3")
	kSigning := hmacSHA256(kService, "aws4_request")
	signature := hex.EncodeToString(hmacSHA256(kSigning, stringToSign))

	authHeader := fmt.Sprintf(
		"AWS4-HMAC-SHA256 Credential=%s/%s, SignedHeaders=%s, Signature=%s",
		s.accessKey, credentialScope, signedHeaders, signature,
	)
	req.Header.Set("Authorization", authHeader)
}

func encodeS3Key(key string) string {
	segs := strings.Split(strings.TrimPrefix(key, "/"), "/")
	for i, seg := range segs {
		segs[i] = awsURIEscape(seg)
	}
	return strings.Join(segs, "/")
}

func awsURIEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func hmacSHA256(key []byte, msg string) []byte {
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(msg))
	return mac.Sum(nil)
}

// IsNotFound 判断错误是否为 blob 不存在。
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound)
}
