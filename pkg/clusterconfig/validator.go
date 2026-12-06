package clusterconfig

import (
	"fmt"
	"k8s-install/pkg/cmddef"
	"k8s-install/pkg/utils"
)

type Validator interface {
	// PreValidate do things like initializations before Validate.
	PreValidate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error
	// Validate validate the configuration.
	Validate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error
	// PostValidate do things like post-initializations or cleanups after Validate.
	PostValidate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error
}

type ValidatorChain []Validator

func (chain ValidatorChain) Validate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	for _, validator := range chain {
		if err := validator.PreValidate(clusterconfig, cmd, flags...); err != nil {
			return err
		}
	}
	// skip validate if no clusterconfig specified
	if commonFlags, err := utils.ExtractFlags[cmddef.CommonFlags](flags); err != nil || commonFlags.ClusterConf == "" {
		return nil
	}
	for _, validator := range chain {
		if err := validator.Validate(clusterconfig, cmd, flags...); err != nil {
			return fmt.Errorf("[Error] invalid ClusterConfig: %w", err)
		}
	}
	for _, validator := range chain {
		if err := validator.PostValidate(clusterconfig, cmd, flags...); err != nil {
			return err
		}
	}
	return nil
}

type GenericValidator struct{}

func (validator GenericValidator) PreValidate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	return nil
}

func (validator GenericValidator) PostValidate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	return nil
}

func (validator GenericValidator) Validate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	return nil
}
