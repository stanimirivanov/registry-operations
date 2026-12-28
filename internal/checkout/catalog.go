package checkout

import (
	"bytes"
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
	var meta strictjson.Fields
	if err := strictjson.Decode(body, &meta); err != nil {
		return inventory{}, err
	}
	var id int64
	var count int
	var owner strictjson.Fields
	var login, pkgName, kind, visibility string
	if !meta.Read("id", &id) || id <= 0 || !meta.Read("name", &pkgName) || pkgName != name ||
		!meta.Read("owner", &owner) || !owner.Read("login", &login) || login != "stanimirivanov" ||
		!meta.Read("package_type", &kind) || kind != "container" || !meta.Read("visibility", &visibility) {
		return inventory{}, errors.New("wrong package identity")
	}
	if !meta.Read("version_count", &count) || count < 0 {
		return inventory{}, errors.New("invalid package inventory count")
	}
	raw, exit = get("api", "--paginate", "--slurp", path+"/versions?state=active&per_page=100")
	var pages [][]strictjson.Fields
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
			var metadata, container strictjson.Fields
			if !row.Read("name", &version.Digest) || !row.Read("metadata", &metadata) || !metadata.Read("container", &container) || !container.Read("tags", &version.Tags) {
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
