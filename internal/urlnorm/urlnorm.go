package urlnorm

import (
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Proto represents the detected protocol style of a Git remote URL.
type Proto string

const (
	ProtoSSH    Proto = "ssh"     // SCP-style: git@github.com:owner/repo.git
	ProtoSSHURL Proto = "ssh_url" // ssh://git@github.com[:port]/owner/repo.git
	ProtoHTTPS  Proto = "https"   // https://[user@]host[:port]/owner/repo.git
	ProtoHTTP   Proto = "http"    // http://[user@]host[:port]/owner/repo.git
	ProtoLocal  Proto = "local"   // local path or file:// URL
)

// ParsedURL holds normalized components of a Git remote URL.
type ParsedURL struct {
	Proto Proto
	Auth  string // authority or SCP host part (preserves user@ and :port)
	Host  string // hostname without user@ or :port
	Slug  string // owner/repo (trimmed of leading/trailing '/' and '.git') or local path
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func isWindowsDrivePath(s string) bool {
	return len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':' && (len(s) == 2 || s[2] == '\\' || s[2] == '/')
}

func cleanSlug(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimLeft(s, "/")
	s = strings.TrimRight(s, "/")
	s = strings.TrimSuffix(s, ".git")
	s = strings.TrimRight(s, "/")
	return s
}

func extractHost(auth string) string {
	h := auth
	if idx := strings.LastIndex(h, "@"); idx >= 0 {
		h = h[idx+1:]
	}
	if strings.HasPrefix(h, "[") {
		if end := strings.Index(h, "]"); end >= 0 {
			return h[1:end]
		}
	}
	if idx := strings.Index(h, ":"); idx >= 0 {
		h = h[:idx]
	}
	return h
}

// Parse parses a Git remote URL into protocol, authority, host, and slug.
func Parse(raw string) ParsedURL {
	s := strings.TrimSpace(raw)
	switch {
	case strings.HasPrefix(s, "https://"), strings.HasPrefix(s, "http://"):
		proto := ProtoHTTPS
		rest := strings.TrimPrefix(s, "https://")
		if strings.HasPrefix(s, "http://") {
			proto = ProtoHTTP
			rest = strings.TrimPrefix(s, "http://")
		}
		auth, p, _ := strings.Cut(rest, "/")
		return ParsedURL{
			Proto: proto,
			Auth:  auth,
			Host:  extractHost(auth),
			Slug:  cleanSlug(p),
		}

	case strings.HasPrefix(s, "ssh://"):
		rest := strings.TrimPrefix(s, "ssh://")
		auth, p, _ := strings.Cut(rest, "/")
		return ParsedURL{
			Proto: ProtoSSHURL,
			Auth:  auth,
			Host:  extractHost(auth),
			Slug:  cleanSlug(p),
		}

	case strings.HasPrefix(s, "file://"):
		return ParsedURL{
			Proto: ProtoLocal,
			Slug:  strings.TrimPrefix(s, "file://"),
		}
	}

	// SCP-style SSH: [user@]host:owner/repo[.git]
	// Exclude Windows drive paths (C:\...), absolute Unix paths (/...), and explicit schemes (://).
	if !strings.Contains(s, "://") && !strings.HasPrefix(s, "/") && !isWindowsDrivePath(s) {
		if auth, p, ok := strings.Cut(s, ":"); ok && auth != "" && p != "" && (strings.HasPrefix(auth, "git@") || strings.Contains(p, "/")) {
			return ParsedURL{
				Proto: ProtoSSH,
				Auth:  auth,
				Host:  extractHost(auth),
				Slug:  cleanSlug(p),
			}
		}
	}

	return ParsedURL{
		Proto: ProtoLocal,
		Slug:  s,
	}
}

// BuildFromSlug constructs a full remote URL for rawSlug inheriting protocol and host from templateURL.
func BuildFromSlug(rawSlug, templateURL string) string {
	slug := cleanSlug(rawSlug)
	tpl := Parse(templateURL)
	switch tpl.Proto {
	case ProtoSSH:
		return tpl.Auth + ":" + slug + ".git"
	case ProtoSSHURL:
		return "ssh://" + tpl.Auth + "/" + slug + ".git"
	case ProtoHTTPS, ProtoHTTP:
		return string(tpl.Proto) + "://" + tpl.Auth + "/" + slug + ".git"
	default:
		return "https://github.com/" + slug + ".git"
	}
}

// IsExplicitLocalPath reports whether input looks like a local filesystem path.
func IsExplicitLocalPath(input string) bool {
	if input == "." || input == ".." {
		return true
	}
	if strings.HasPrefix(input, "/") || strings.HasPrefix(input, "./") || strings.HasPrefix(input, "../") ||
		strings.HasPrefix(input, `\`) || strings.HasPrefix(input, `.\`) || strings.HasPrefix(input, `..\`) ||
		isWindowsDrivePath(input) {
		return true
	}
	return false
}

// ResolveRepoURL normalizes user input (full URL, local path, or owner/repo shorthand) into a remote URL.
func ResolveRepoURL(input, templateURL string) string {
	s := strings.TrimSpace(input)
	if strings.Contains(s, "://") {
		return strings.TrimRight(s, "/")
	}
	if IsExplicitLocalPath(s) {
		return s
	}
	if st, err := os.Stat(s); err == nil && st.IsDir() {
		return s
	}
	parsed := Parse(s)
	if parsed.Proto == ProtoSSH {
		return strings.TrimRight(s, "/")
	}
	return BuildFromSlug(s, templateURL)
}

// NormalizeRepoID returns a canonical identifier for comparing whether two URLs refer to the same repository.
func NormalizeRepoID(raw string) string {
	p := Parse(raw)
	if p.Proto == ProtoLocal {
		cleaned := filepath.Clean(p.Slug)
		if abs, err := filepath.Abs(cleaned); err == nil {
			cleaned = abs
		}
		if eval, err := filepath.EvalSymlinks(cleaned); err == nil {
			cleaned = eval
		}
		return filepath.ToSlash(cleaned)
	}
	return strings.ToLower(p.Host) + "/" + strings.ToLower(p.Slug)
}

// RepoNameFromSlug returns the final path segment (repository name) of a slug.
func RepoNameFromSlug(slug string) string {
	s := cleanSlug(strings.ReplaceAll(slug, `\`, "/"))
	if s == "" {
		return ""
	}
	return path.Base(s)
}
