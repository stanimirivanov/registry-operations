package checkout

import (
	"context"
	"os"
	"strconv"
	"testing"
	"time"
)

func TestRegistryBlobReadback(t *testing.T) {
	port, err := strconv.ParseUint(os.Getenv("PERFENG_TEST_REGISTRY_PORT"), 10, 16)
	if err != nil || port == 0 {
		t.Fatal("missing disposable loopback registry port")
	}
	t.Setenv("DOCKER_CONFIG", t.TempDir())
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	if err := CopyBlob(ctx, "127.0.0.1:"+strconv.Itoa(int(port))+"/ro40/test", []byte("independent loopback fixture"), "--plain-http"); err != nil {
		t.Fatal(err)
	}
}
