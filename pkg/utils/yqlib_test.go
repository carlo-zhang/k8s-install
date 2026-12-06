package utils

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMergeYaml(t *testing.T) {
	type args struct {
		base    string
		overlay string
	}
	tests := []struct {
		name      string
		args      args
		wantErr   bool
		assertFun func(t *testing.T, got string)
	}{
		{
			name: "normal merge with override and addition",
			args: args{
				base:    "a: 1\nb: 2",
				overlay: "b: 3\nc: 4",
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Contains(t, got, "a: 1")
				assert.Contains(t, got, "b: 3")
				assert.Contains(t, got, "c: 4")
			},
		},
		{
			name: "complex structure merge",
			args: args{
				base: `
data:
  name: base
  values:
    x: 1
    y: 2
config:
  enabled: false
`,
				overlay: `
data:
  values:
    y: 3
    z: 4
  version: v1
config:
  enabled: true
`,
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Contains(t, got, "name: base")
				assert.Contains(t, got, "x: 1")
				assert.Contains(t, got, "y: 3")
				assert.Contains(t, got, "z: 4")
				assert.Contains(t, got, "version: v1")
				assert.Contains(t, got, "enabled: true")
			},
		},
		{
			name: "invalid YAML in base",
			args: args{
				base:    "a: [",
				overlay: "b: 3",
			},
			wantErr: true,
		},
		{
			name: "invalid YAML in overlay",
			args: args{
				base:    "a: 1",
				overlay: "b: [",
			},
			wantErr: true,
		},
		{
			name: "empty base",
			args: args{
				base:    "",
				overlay: "b: 3",
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Contains(t, got, "b: 3")
			},
		},
		{
			name: "empty overlay",
			args: args{
				base:    "a: 1",
				overlay: "",
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Contains(t, got, "a: 1")
			},
		},
		{
			name: "both base and overlay are empty",
			args: args{
				base:    "",
				overlay: "",
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Equal(t, "", got)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := MergeYaml(tt.args.base, tt.args.overlay)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				if tt.assertFun != nil {
					tt.assertFun(t, got)
				}
			}
		})
	}
}

func TestEvaluate(t *testing.T) {
	type args struct {
		expression string
		yaml       string
	}
	tests := []struct {
		name      string
		args      args
		wantErr   bool
		assertFun func(t *testing.T, got string)
	}{
		{
			name: "simple expression evaluation",
			args: args{
				expression: ".a + .b",
				yaml:       "a: 1\nb: 2",
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Contains(t, got, "3")
			},
		},
		{
			name: "object handling",
			args: args{
				expression: ".data.values",
				yaml: `
data:
  values:
    x: 1
    y: 2
`,
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Contains(t, got, "x: 1")
				assert.Contains(t, got, "y: 2")
			},
		},
		{
			name: "invalid expression",
			args: args{
				expression: ".a )",
				yaml:       "a: 1",
			},
			wantErr: true,
		},
		{
			name: "invalid YAML",
			args: args{
				expression: ".a",
				yaml:       "a: [",
			},
			wantErr: true,
		},
		{
			name: "empty YAML",
			args: args{
				expression: ".a",
				yaml:       "",
			},
			wantErr: false,
			assertFun: func(t *testing.T, got string) {
				assert.Equal(t, "", got)
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := evaluate(tt.args.expression, tt.args.yaml)
			if tt.wantErr {
				assert.Error(t, err)
			} else {
				assert.NoError(t, err)
				if tt.assertFun != nil {
					tt.assertFun(t, got)
				}
			}
		})
	}
}
