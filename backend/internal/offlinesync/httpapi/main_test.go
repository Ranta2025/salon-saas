package httpapi

import (
	"os"
	"testing"

	"salon-saas/internal/testutil/itdb"
)

func TestMain(m *testing.M) { os.Exit(itdb.Run(m)) }
