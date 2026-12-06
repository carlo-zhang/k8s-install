package cmddef

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSelectLogPath(t *testing.T) {
	t.Run("01 PASS# When in upgrdae operation and log path is not set, set log path to DefaultUpgradeLogPath", func(t *testing.T) {
		logPath := SelectLogPath(ClusterCreate, GlobalFlags{LogPath: DefaultLogPath}, CommonFlags{UpgradeSequence: "1,2,3"})
		assert.Equal(t, DefaultUpgradeLogPath, logPath)
	})
}
