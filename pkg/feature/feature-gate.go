package feature

import (
	"fmt"
)

type FeatureGate struct {
	Name        string
	Description string
	Type        string
	Default     string
}

var FeatureGates = []FeatureGate{
	{
		Name:        "INSTALLER_COMMON_DB_SHARED",
		Description: "Use a common database for all components",
		Type:        "bool",
		Default:     "0",
	},
	{
		Name:        "INSTALLER_CUSTOM_CPU_THRESHOLD",
		Description: "Custom CPU threshold for resource check",
		Type:        "integer",
		Default:     "",
	},
	{
		Name:        "INSTALLER_CUSTOM_MEM_THRESHOLD",
		Description: "Custom Memory threshold for resource check",
		Type:        "integer",
		Default:     "",
	},
	{
		Name:        "DOWNGRADE_ALLOWED",
		Description: "Allow downgrades components, just show warnings",
		Type:        "bool",
		Default:     "0",
	},
	{
		Name:        "SKIP_DEPENDENCY_RESOURCES",
		Description: "Skip importing image and binary dependency resources",
		Type:        "bool",
		Default:     "false",
	},
}

func PrettyPrint() string {
	var s string
	for _, f := range FeatureGates {
		s += fmt.Sprintf("* %s: %s (%s, default: %s)\n", f.Name, f.Description, f.Type, f.Default)
	}
	return s
}

func Hints() string {
	return "\nHints: feature gates are a set of key=value pairs of Environment Variables that describe a specific feature to enable or disable.\n"
}
