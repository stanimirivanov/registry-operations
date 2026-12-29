package promotion

import (
	"crypto/sha256"
	"fmt"
)

func hash(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }
