package clusterconfig

import (
	"k8s-install/pkg/cmddef"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestBinaryResource_PreValidate(t *testing.T) {
	cc := &ClusterConfig{}
	t.Run("01 ERROR# Not given required flag", func(t *testing.T) {
		binaries := BinaryResource{}
		err := binaries.PreValidate(cc, cmddef.ImportArtifact)
		assert.NotNil(t, err)
		assert.Equal(t, "flag type cmddef.CommonFlags missing", err.Error())
	})
}

func TestBinaryResource_Validate(t *testing.T) {
	cc := &ClusterConfig{}
	t.Run("01 ERROR# Give unknown access type", func(t *testing.T) {
		binary := BinaryResource{}
		binary.AccessType = "unknown"
		err := binary.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be one of")
	})

	t.Run("02 ERROR# Give username but password not", func(t *testing.T) {
		binary := BinaryResource{}
		binary.AccessType = External
		binary.RepoEndpoint = "httsp://example.com"
		binary.RepoUsername = "username"
		err := binary.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be set")
	})

	t.Run("03 ERROR# Give password but username not", func(t *testing.T) {
		binary := BinaryResource{}
		binary.AccessType = External
		binary.RepoEndpoint = "httsp://example.com"
		binary.RepoPassword = "password"
		err := binary.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
		assert.Contains(t, err.Error(), "must be set")
	})
}

func TestBinaryResource_PostValidate(t *testing.T) {
	cc := &ClusterConfig{}
	cc.Spec.BootstrapNode = "127.0.0.1"
	cc.Spec.TinderKind.MinioServerPort = 9000

	t.Run("01 PASS# Get the correct repo endpoint when access type is builtin", func(t *testing.T) {
		binary := BinaryResource{}
		binary.AccessType = Builtin
		err := binary.PostValidate(cc, cmddef.ClusterCreate)
		assert.Nil(t, err)
		assert.Equal(t, "http://127.0.0.1:9000/kubean", binary.RepoEndpoint)
	})

	t.Run("02 PASS# Get the correct repo endpoint when access type is external", func(t *testing.T) {
		binary := BinaryResource{}
		binary.AccessType = External
		binary.RepoUsername = "username"
		binary.RepoEndpoint = "http://example.com"
		err := binary.PostValidate(cc, cmddef.ClusterCreate)
		assert.Nil(t, err)
		assert.Equal(t, "http://example.com/kubean", binary.RepoEndpoint)
	})
}
