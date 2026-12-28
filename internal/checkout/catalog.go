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
	fields := strings.Fields(line)
	if !ok || len(fields) < 2 || !strings.HasPrefix(fields[0], "HTTP/") {
		return inventory{}, errors.New("package metadata unavailable")
	}
	if exit == 1 && fields[1] == "404" {
		return inventory{}, nil
	}
	if exit != 0 || fields[1] != "200" {
		return inventory{}, errors.New("package metadata lookup failed")
	}
	var meta struct {
		ID               int64
		Name, Visibility string
		Owner            struct{ Login string }
		Type             string `json:"package_type"`
		Count            *int   `json:"version_count"`
	}
	if err := strictjson.Decode(body, &meta); err != nil {
		return inventory{}, err
	}
	if meta.ID <= 0 || meta.Name != name || meta.Owner.Login != "stanimirivanov" || meta.Type != "container" {
		return inventory{}, errors.New("wrong package identity")
	}
	raw, exit = get("api", "--paginate", "--slurp", path+"/versions?state=active&per_page=100")
	var pages [][]struct {
		Name     string
		Metadata struct{ Container struct{ Tags []string } }
	}
	if exit != 0 || strictjson.Decode(raw, &pages) != nil || len(pages) == 0 {
		return inventory{}, errors.New("invalid version pages")
	}
	inv := inventory{id: strconv.FormatInt(meta.ID, 10), visibility: meta.Visibility}
	for _, page := range pages {
		if page == nil {
			return inventory{}, errors.New("invalid version pages")
		}
		for _, row := range page {
			inv.rows = append(inv.rows, Version{row.Name, row.Metadata.Container.Tags})
		}
	}
	if meta.Count == nil || len(inv.rows) != *meta.Count {
		return inventory{}, errors.New("incomplete or changing package inventory")
	}
	return inv, nil
}
