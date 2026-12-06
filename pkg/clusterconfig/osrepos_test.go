package clusterconfig

import (
	"k8s-install/pkg/cmddef"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestRepoConfig_Validate(t *testing.T) {
	cc := &ClusterConfig{}

	t.Run("01 When not given common flags, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		err := osRepo.Validate(cc, cmddef.ClusterCreate)
		assert.NotNil(t, err)
	})

	t.Run("02 When not given repo username, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/path/to/packages"
		osRepo.IsoPath = "/path/to/iso"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoPassword = "password"
		err := osRepo.Validate(cc, cmddef.ClusterCreate, cmddef.CommonFlags{})
		assert.NotNil(t, err)
	})

	t.Run("03 When not given repo username, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/path/to/packages"
		osRepo.IsoPath = "/path/to/iso"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoUsername = "username"
		err := osRepo.Validate(cc, cmddef.ClusterCreate, cmddef.CommonFlags{})
		assert.NotNil(t, err)
	})

	t.Run("04 When iso path is nonexistent, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/path/to/packages"
		osRepo.IsoPath = "/path/to/iso"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoUsername = "username"
		osRepo.RepoPassword = "password"
		err := osRepo.Validate(cc, cmddef.ClusterCreate, cmddef.CommonFlags{})
		assert.NotNil(t, err)
	})

	t.Run("05 When iso path is dir, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/path/to/packages"
		osRepo.IsoPath = "/tmp"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoUsername = "username"
		osRepo.RepoPassword = "password"
		err := osRepo.Validate(cc, cmddef.ClusterCreate, cmddef.CommonFlags{})
		assert.NotNil(t, err)
	})

	t.Run("06 When ospkg path is nonexistent, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/path/to/packages"
		osRepo.IsoPath = "/etc/hosts"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoUsername = "username"
		osRepo.RepoPassword = "password"
		err := osRepo.Validate(cc, cmddef.ClusterCreate, cmddef.CommonFlags{})
		assert.NotNil(t, err)
	})

	t.Run("07 When ospkg path is dir, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/tmp"
		osRepo.IsoPath = "/etc/hosts"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoUsername = "username"
		osRepo.RepoPassword = "password"
		err := osRepo.Validate(cc, cmddef.ClusterCreate, cmddef.CommonFlags{})
		assert.NotNil(t, err)
	})
}

func TestRepoConfig_PostValidate(t *testing.T) {
	cc := &ClusterConfig{}
	t.Run("01 When ospkg is not exist, it should throw error", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/tmp"
		osRepo.IsoPath = "/etc/hosts"
		osRepo.RepoEndpoint = "https://example.com"
		osRepo.RepoUsername = "username"
		osRepo.RepoPassword = "password"
		err := osRepo.PostValidate(cc, cmddef.ClusterCreate)
		assert.Contains(t, err.Error(), "may nonexistent or broken")
	})
	t.Run("01 When ospkg is not uploaded in external mode, it should skip this", func(t *testing.T) {
		osRepo := RepoConfig{}
		cc.Spec.OSRepos = osRepo
		osRepo.AccessType = External
		osRepo.OSPackagePath = "/tmp"
		osRepo.IsoPath = "/etc/hosts"
		osRepo.RepoEndpoint = ""
		err := osRepo.PostValidate(cc, cmddef.ClusterCreate)
		assert.Nil(t, err)
	})
}
