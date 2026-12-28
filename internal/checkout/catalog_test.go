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
			got, err := catalog(argo, get)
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
			got, err := catalog(argo, func(args ...string) ([]byte, int) {
				calls++
				return []byte(fmt.Sprintf("HTTP/2.0 %d Error\n\n{}", status)), 1
			})
			if calls != 1 || got.id != "" || len(got.rows) != 0 || (err == nil) != (status == 404) {
				t.Fatal(calls, got, err)
			}
		})
	}
}
