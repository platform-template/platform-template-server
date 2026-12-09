//go:build e2e

package e2e

import (
	"os"
	"testing"

	"e2e/internal/helpers"
)

var suite *helpers.Suite

func TestMain(m *testing.M) {
	os.Exit(helpers.Run("compose.yaml", func(s *helpers.Suite) int {
		suite = s
		return m.Run()
	}))
}
