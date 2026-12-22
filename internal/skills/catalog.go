package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	bundled "github.com/mudssky/askify/skills"
)

// Tier 描述内置官方 Skill 的定位分级。
type Tier string

const (
	// TierCore 表示必装的核心底座 Skill（随无参 install 默认安装）。
	TierCore Tier = "core"
	// TierOptional 表示按需选装的场景搭档 Skill。
	TierOptional Tier = "optional"
)

const (
	catalogFilename = "catalog.json"
	metaFilename    = ".askify-skill-meta.json"
)

// ErrSkillNotFound 表示请求的 Skill 名称不在官方内置目录中。
var ErrSkillNotFound = errors.New("skill not found in catalog")

// Entry 描述 catalog.json 中单个官方内置 Skill 的元数据。
type Entry struct {
	Name    string `json:"name"`
	Tier    Tier   `json:"tier"`
	Default bool   `json:"default"`
	Summary string `json:"summary"`
}

type catalogFile struct {
	Schema int     `json:"schema"`
	Skills []Entry `json:"skills"`
}

// Bundle 表示从嵌入式文件系统读取出的单个 Skill 运行时文件快照。
type Bundle struct {
	Entry      Entry
	Files      map[string][]byte
	FileHashes map[string]string
	BundleHash string
}

// DefaultFS 返回随当前二进制内嵌的官方 Skill 只读文件系统。
func DefaultFS() fs.FS {
	return bundled.Files
}

// LoadCatalog 从指定 fs.FS 加载并校验官方 Skill 清单。
func LoadCatalog(fsys fs.FS) ([]Entry, error) {
	if fsys == nil {
		fsys = DefaultFS()
	}
	raw, err := fs.ReadFile(fsys, catalogFilename)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", catalogFilename, err)
	}
	var doc catalogFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse %s: %w", catalogFilename, err)
	}
	seen := make(map[string]struct{}, len(doc.Skills))
	out := make([]Entry, 0, len(doc.Skills))
	for _, entry := range doc.Skills {
		name := strings.TrimSpace(entry.Name)
		if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
			return nil, fmt.Errorf("invalid skill name in catalog: %q", entry.Name)
		}
		if _, dup := seen[name]; dup {
			return nil, fmt.Errorf("duplicate skill name in catalog: %q", name)
		}
		if entry.Tier != TierCore && entry.Tier != TierOptional {
			return nil, fmt.Errorf("invalid tier %q for skill %q", entry.Tier, name)
		}
		seen[name] = struct{}{}
		entry.Name = name
		out = append(out, entry)
	}
	return out, nil
}

// LoadBundle 读取单个官方 Skill 的全部运行时文件（自动剔除 tests/ 等开发态产物）并计算内容哈希。
func LoadBundle(fsys fs.FS, entry Entry) (*Bundle, error) {
	if fsys == nil {
		fsys = DefaultFS()
	}
	files := make(map[string][]byte)
	hashes := make(map[string]string)

	err := fs.WalkDir(fsys, entry.Name, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if p == entry.Name {
			return nil
		}
		rel := strings.TrimPrefix(p, entry.Name+"/")
		if isSkippedSkillPath(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			return nil
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return fmt.Errorf("read embedded file %s: %w", p, err)
		}
		files[rel] = data
		hashes[rel] = sha256Hex(data)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk embedded skill %q: %w", entry.Name, err)
	}
	if _, hasSkillMD := files["SKILL.md"]; !hasSkillMD {
		return nil, fmt.Errorf("embedded skill %q missing SKILL.md", entry.Name)
	}

	return &Bundle{
		Entry:      entry,
		Files:      files,
		FileHashes: hashes,
		BundleHash: computeBundleHash(hashes),
	}, nil
}

func isSkippedSkillPath(rel string) bool {
	cleaned := path.Clean(rel)
	if cleaned == "." || cleaned == metaFilename {
		return true
	}
	for seg := range strings.SplitSeq(cleaned, "/") {
		switch seg {
		case "tests", "__pycache__", ".pytest_cache", ".DS_Store":
			return true
		default:
			if strings.HasSuffix(seg, ".pyc") || strings.HasSuffix(seg, ".pyo") {
				return true
			}
		}
	}
	return false
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func computeBundleHash(fileHashes map[string]string) string {
	keys := make([]string, 0, len(fileHashes))
	for k := range fileHashes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	h := sha256.New()
	for _, k := range keys {
		_, _ = h.Write([]byte(k))
		_, _ = h.Write([]byte{':'})
		_, _ = h.Write([]byte(fileHashes[k]))
		_, _ = h.Write([]byte{'\n'})
	}
	return hex.EncodeToString(h.Sum(nil))
}
