package clusterconfig

import (
	"k8s-install/pkg/cmddef"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestImageArtifact_Validate(t *testing.T) {
	cc := &ClusterConfig{}
	t.Run("01 ERROR# Given image password but username not", func(t *testing.T) {
		image := ImageArtifact{}
		image.AccessType = External
		image.ImageRepo = "https://example.com"
		image.ImageRepoPassword = "pass"
		err := image.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be set")
	})

	t.Run("02 ERROR# Not give chart repo address", func(t *testing.T) {
		image := ImageArtifact{}
		image.AccessType = External
		image.ImageRepo = "https://example.com"
		image.ImageRepoUsername = "user"
		image.ImageRepoPassword = "pass"
		image.ChartRepoType = "chartmuseum"
		err := image.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be set")
	})

	t.Run("03 ERROR# Given chart repo username but password not", func(t *testing.T) {
		image := ImageArtifact{}
		image.AccessType = External
		image.ImageRepo = "https://example.com"
		image.ImageRepoUsername = "user"
		image.ImageRepoPassword = "pass"
		image.ChartRepoType = "chartmuseum"
		image.ChartRepo = "https://example2.com"
		image.ChartRepoUsername = "user"
		err := image.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be set")
	})

	t.Run("04 ERROR# Given chart repo password but username not", func(t *testing.T) {
		image := ImageArtifact{}
		image.AccessType = External
		image.ImageRepo = "https://example.com"
		image.ImageRepoUsername = "user"
		image.ImageRepoPassword = "pass"
		image.ChartRepoType = "chartmuseum"
		image.ChartRepo = "https://example2.com"
		image.ChartRepoPassword = "pass"
		err := image.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be set")
	})
}

func TestImageArtifact_PostValidate(t *testing.T) {
	cc := &ClusterConfig{}
	cc.Spec.BootstrapNode = "127.0.0.1"
	cc.Spec.TinderKind.RegistryPort = 80
	cc.Spec.TinderKind.ChartmuseumPort = 8080
	t.Run("01 When access type is builtin, it will render correct image repo and chart repo", func(t *testing.T) {
		images := ImageArtifact{}
		images.AccessType = Builtin
		err := images.PostValidate(cc, cmddef.ClusterCreate)
		assert.Nil(t, err)
		assert.Equal(t, "https://127.0.0.1:80", images.ImageRepo)
		assert.Equal(t, "http://127.0.0.1:8080", images.ChartRepo)
	})

	t.Run("02 When access type is builtin and kind registry pod is 443, the port of image repo will be truncated", func(t *testing.T) {
		images := ImageArtifact{}
		images.AccessType = Builtin
		cc.Spec.TinderKind.RegistryPort = 443
		err := images.PostValidate(cc, cmddef.ClusterCreate)
		assert.Nil(t, err)
		assert.Equal(t, "https://127.0.0.1", images.ImageRepo)
	})
}
