package checkout

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"github.com/stanimirivanov/registry-operations/internal/strictjson"
)

// catalog reads the gh API response and paginated active versions through
// an injected transport. Absence and unavailable evidence are distinct.
func catalog(pkg string, get func(...string) ([]byte, int)) (inventory, error) {
	if pkg != argo && pkg != releases {
		return inventory{}, errors.New("unenrolled package")
	}
	name := strings.TrimPrefix(pkg, "ghcr.io/stanimirivanov/")
	path := "/users/stanimirivanov/packages/container/" + url.PathEscape(name)
	raw, exit := get("api", "--include", path)
	header, body, ok := bytes.Cut(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")), []byte("\n\n"))
	line, _, _ := strings.Cut(string(header), "\n")
	status := strings.Fields(line)
	if !ok || len(status) < 2 || !strings.HasPrefix(status[0], "HTTP/") {
		return inventory{}, errors.New("package metadata unavailable")
	}
	if exit == 1 && status[1] == "404" {
		return inventory{}, nil
	}
	if exit != 0 || status[1] != "200" {
		return inventory{}, errors.New("package metadata lookup failed")
	}
	var meta fields
	if err := strictjson.Decode(body, &meta); err != nil {
		return inventory{}, err
	}
	var id int64
	var count int
	var owner fields
	var login, pkgName, kind, visibility string
	if !meta.read("id", &id) || id <= 0 || !meta.read("name", &pkgName) || pkgName != name ||
		!meta.read("owner", &owner) || !owner.read("login", &login) || login != "stanimirivanov" ||
		!meta.read("package_type", &kind) || kind != "container" || !meta.read("visibility", &visibility) {
		return inventory{}, errors.New("wrong package identity")
	}
	if !meta.read("version_count", &count) || count < 0 {
		return inventory{}, errors.New("invalid package inventory count")
	}
	raw, exit = get("api", "--paginate", "--slurp", path+"/versions?state=active&per_page=100")
	var pages [][]fields
	if exit != 0 || strictjson.Decode(raw, &pages) != nil || len(pages) == 0 {
		return inventory{}, errors.New("invalid version pages")
	}
	inv := inventory{id: strconv.FormatInt(id, 10), visibility: visibility}
	for _, page := range pages {
		if page == nil {
			return inventory{}, errors.New("invalid version pages")
		}
		for _, row := range page {
			var version Version
			var metadata, container fields
			if !row.read("name", &version.Digest) || !row.read("metadata", &metadata) || !metadata.read("container", &container) || !container.read("tags", &version.Tags) {
				return inventory{}, errors.New("invalid catalog version")
			}
			inv.rows = append(inv.rows, version)
		}
	}
	if len(inv.rows) != count {
		return inventory{}, errors.New("incomplete or changing package inventory")
	}
	return inv, nil
}

// Decode the exact wire key. Struct decoding would merge case variants.
// The enclosing strict decoder has already rejected identical keys.
type fields map[string]json.RawMessage

func (f fields) read(key string, dst any) bool {
	for name := range f {
		if name != key && strings.EqualFold(name, key) {
			return false
		}
	}
	raw, ok := f[key]
	return ok && !bytes.Equal(raw, []byte("null")) && json.Unmarshal(raw, dst) == nil
}
