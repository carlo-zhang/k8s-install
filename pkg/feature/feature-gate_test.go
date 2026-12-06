package feature

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestPrettyPrint(t *testing.T) {
	t.Run("01 PASS# Should return formatted feature gates", func(t *testing.T) {
		result := PrettyPrint()

		// Verify each feature gate is included in the output
		for _, fg := range FeatureGates {
			expectedLine := fmt.Sprintf("* %s: %s (%s, default: %s)",
				fg.Name, fg.Description, fg.Type, fg.Default)
			assert.Contains(t, result, expectedLine)
		}

		// Verify the number of lines matches the number of feature gates
		lines := strings.Split(strings.TrimSpace(result), "\n")
		assert.Equal(t, len(FeatureGates), len(lines))
	})
}

func TestHints(t *testing.T) {
	t.Run("01 PASS# Should return the correct hints message", func(t *testing.T) {
		expected := "\nHints: feature gates are a set of key=value pairs of Environment Variables that describe a specific feature to enable or disable.\n"
		result := Hints()
		assert.Equal(t, expected, result)
	})
}

func TestFeatureGatesContent(t *testing.T) {
	t.Run("01 PASS# Should contain expected feature gates", func(t *testing.T) {
		// Test that specific feature gates exist
		featureGateNames := []string{
			"INSTALLER_COMMON_DB_SHARED",
			"INSTALLER_CUSTOM_CPU_THRESHOLD",
			"INSTALLER_CUSTOM_MEM_THRESHOLD",
			"DOWNGRADE_ALLOWED",
		}

		for _, name := range featureGateNames {
			found := false
			for _, fg := range FeatureGates {
				if fg.Name == name {
					found = true
					break
				}
			}
			assert.True(t, found, "Feature gate %s should exist", name)
		}
	})

	t.Run("02 PASS# Feature gates should have valid types", func(t *testing.T) {
		validTypes := map[string]bool{
			"bool":    true,
			"integer": true,
			"string":  true,
		}

		for _, fg := range FeatureGates {
			assert.True(t, validTypes[fg.Type], "Feature gate %s has invalid type: %s", fg.Name, fg.Type)
		}
	})
}
