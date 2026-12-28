package checkout

import (
	"errors"
	"strings"
)

const (
	argo     = Package + "/argo"
	releases = Package + "/releases"
)

// Each prior installer selects a distinct, immutable four-role mapping.
var prior = [...]struct{ installer, provenance, enrollment, workload string }{
	{"sha256:ebf9d514baea58e4ff5f0d28ca627d3bedebc07a06bf9a751f78e6912ac4a518", "sha256:63ae47b3bbace37a8214085bb4121cea013d6cde1bb8d63e3669f7634d29f759", "sha256:742efc483d16e5cca527336df401ff6efc70bfbb703a4a944135f8b5037938ef", "sha256:f7c84f3e3425d1df188b05b418e61f83179a5ca0c0786e01f133846c5ef99411"},
	{"sha256:65f89d98cb1b97e5cbdb5d02efdef8e872539d783a3713aa816235d6b8befe78", "sha256:e4c11cce20c7a7db450d12b4661f2a521364035c30b5692618a7aaf0eb4be7cc", "sha256:f52e94b44397532a1ad4933d6edd99aae99832f353049c1842d36fd8f01f2d48", "sha256:32f48e29179a670283309fe9945d7593ddfe6588f8e8cb6d2d380ae19e12b3af"},
	{"sha256:41c93b3eb07b75bef0bb7e450e0ccb459fd9a3b42727373667335cb70bb2c1df", "sha256:3d7fbc4b426b8cb83aa80c1626bc9202a76af0fc8efd14dc10cf37b65e2afe3c", "sha256:00ebd801e27f7d05bfe8e82e6aeeee56971aecfe570b9b56392e0ee1e4f1f328", "sha256:5fcc554d63c51548ee6b7d2079bb8cef5f709eac0746f5f83f30bb06d770d859"},
}

func history(pkg string) map[string]string {
	tags := map[string]string{}
	for _, r := range prior {
		prefix := strings.ReplaceAll(r.installer, ":", "-")
		switch pkg {
		case argo:
			tags[r.enrollment] = prefix + "-enrollment"
			tags[r.workload] = prefix + "-workload"
		case releases:
			tags[r.installer] = prefix + "-installer"
			tags[r.provenance] = prefix + "-provenance"
		}
	}
	return tags
}
func checkHistory(pkg string, rows []Version) error {
	required := history(pkg)
	for _, row := range rows {
		if tag, ok := required[row.Digest]; ok && len(row.Tags) == 1 && row.Tags[0] == tag {
			delete(required, row.Digest)
		}
	}
	if len(required) != 0 {
		return errors.New("prior release incomplete")
	}
	return nil
}
