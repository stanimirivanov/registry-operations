package checkout

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func TestCatalogPages(t *testing.T) {
	for _, count := range []int{2, 3} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			calls := 0
			get := func(args ...string) ([]byte, int) {
				calls++
				const path = "/users/stanimirivanov/packages/container/perfeng-deploy%2Fargo"
				if calls == 1 {
					if !reflect.DeepEqual(args, []string{"api", "--include", path}) {
						t.Fatal(args)
					}
					return []byte(fmt.Sprintf("HTTP/2.0 200 OK\r\n\r\n"+`{"name":"perfeng-deploy/argo","owner":{"login":"stanimirivanov"},"id":1,"visibility":"private","package_type":"container","version_count":%d}`, count)), 0
				}
				if !reflect.DeepEqual(args, []string{"api", "--paginate", "--slurp", path + "/versions?state=active&per_page=100"}) {
					t.Fatal(args)
				}
				return []byte(`[[{"name":"a","metadata":{"container":{"tags":["a"]}}}],[{"name":"b","metadata":{"container":{"tags":[]}}}]]`), 0
			}
			got, err := catalog(fixtureArgo, get)
			if count == 3 {
				if err == nil || !strings.Contains(err.Error(), "inventory") {
					t.Fatal("accepted incomplete inventory", err)
				}
				return
			}
			want := inventory{"1", "private", []Version{{"a", []string{"a"}}, {"b", []string{}}}}
			if calls != 2 || err != nil || !reflect.DeepEqual(got, want) {
				t.Fatal(calls, got, err)
			}
		})
	}
}

func TestCatalogHTTP(t *testing.T) {
	for _, status := range []int{404, 403, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			got, err := catalog(fixtureArgo, func(args ...string) ([]byte, int) {
				calls++
				return []byte(fmt.Sprintf("HTTP/2.0 %d Error\n\n{}", status)), 1
			})
			if calls != 1 || got.id != "" || len(got.rows) != 0 || (err == nil) != (status == 404) {
				t.Fatal(calls, got, err)
			}
		})
	}
}

func TestCatalogCanonicalFields(t *testing.T) {
	const meta = `{"id":1,"name":"perfeng-deploy/argo","visibility":"private","owner":{"login":"stanimirivanov","avatar_url":"extension"},"package_type":"container","version_count":1,"extra":{"ID":7}}`
	const pages = `[[{"name":"digest","metadata":{"container":{"tags":["ok"],"extension":1},"other":2},"id":3}]]`
	read := func(metadata, versions string) (inventory, error) {
		return catalog(fixtureArgo, func(args ...string) ([]byte, int) {
			if args[1] == "--include" {
				return []byte("HTTP/2.0 200 OK\r\n\r\n" + metadata), 0
			}
			return []byte(versions), 0
		})
	}
	for _, tc := range []struct {
		name, field, other string
		page               bool
	}{
		{"id", `"id":1`, `"ID":2`, false},
		{"duplicate", `"id":1`, `"id":2`, false},
		{"owner", `"owner":{"login":"stanimirivanov","avatar_url":"extension"}`, `"Owner":{}`, false},
		{"login", `"login":"stanimirivanov"`, `"Login":"other"`, false},
		{"visibility", `"visibility":"private"`, `"Visibility":"public"`, false},
		{"type", `"package_type":"container"`, `"PACKAGE_TYPE":"other"`, false},
		{"count", `"version_count":1`, `"Version_Count":2`, false},
		{"package name", `"name":"perfeng-deploy/argo"`, `"NAME":"other"`, false},
		{"version name", `"name":"digest"`, `"NAME":"other"`, true},
		{"metadata", `"metadata":{"container":{"tags":["ok"],"extension":1},"other":2}`, `"Metadata":{}`, true},
		{"container", `"container":{"tags":["ok"],"extension":1}`, `"Container":{}`, true},
		{"tags", `"tags":["ok"]`, `"TAGS":[]`, true},
		{"duplicate tags", `"tags":["ok"]`, `"tags":[]`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, replacement := range []string{tc.other + "," + tc.field, tc.field + "," + tc.other, tc.other} {
				if strings.HasPrefix(tc.name, "duplicate") && replacement == tc.other {
					continue
				}
				m, p := meta, pages
				if tc.page {
					p = strings.Replace(p, tc.field, replacement, 1)
				} else {
					m = strings.Replace(m, tc.field, replacement, 1)
				}
				if _, err := read(m, p); err == nil {
					t.Errorf("accepted %s", replacement)
				}
			}
		})
	}
	for _, pair := range []string{`"id":2,"ID":1`, `"ID":1,"id":2`} {
		if _, err := read(strings.Replace(meta, `"id":1`, pair, 1), pages); err == nil {
			t.Errorf("accepted %s", pair)
		}
	}
	got, err := read(meta, pages)
	if err != nil || !reflect.DeepEqual(got, inventory{"1", "private", []Version{{"digest", []string{"ok"}}}}) {
		t.Fatal(got, err)
	}
}
