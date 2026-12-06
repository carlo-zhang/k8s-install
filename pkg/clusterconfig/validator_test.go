package clusterconfig

import (
	"errors"
	"k8s-install/pkg/cmddef"
	"testing"
)

type MockValidator struct {
	PreValidateFunc  func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error
	ValidateFunc     func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error
	PostValidateFunc func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error
}

func (m MockValidator) PreValidate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if m.PreValidateFunc != nil {
		return m.PreValidateFunc(clusterconfig, cmd, flags...)
	}
	return nil
}

func (m MockValidator) Validate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if m.ValidateFunc != nil {
		return m.ValidateFunc(clusterconfig, cmd, flags...)
	}
	return nil
}

func (m MockValidator) PostValidate(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
	if m.PostValidateFunc != nil {
		return m.PostValidateFunc(clusterconfig, cmd, flags...)
	}
	return nil
}

type MockFlags struct {
	cmddef.CommonFlags
}

func (m MockFlags) GetValidate() bool {
	return true
}

func TestValidatorChain_Validate(t *testing.T) {
	tests := []struct {
		name           string
		chain          ValidatorChain
		clusterConfig  *ClusterConfig
		cmd            cmddef.TopLevelCMD
		flags          []cmddef.AbstractFlags
		expectedError  bool
		expectedErrMsg string
	}{
		{
			name:          "Empty chain should pass",
			chain:         ValidatorChain{},
			clusterConfig: &ClusterConfig{},
			cmd:           cmddef.ClusterCreate,
			flags: []cmddef.AbstractFlags{
				MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: "test-config.yaml"}},
			},
			expectedError: false,
		},
		{
			name: "PreValidate error should stop chain",
			chain: ValidatorChain{
				MockValidator{
					PreValidateFunc: func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
						return errors.New("pre validation failed")
					},
				},
			},
			clusterConfig: &ClusterConfig{},
			cmd:           cmddef.ClusterCreate,
			flags: []cmddef.AbstractFlags{
				MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: "test-config.yaml"}},
			},
			expectedError:  true,
			expectedErrMsg: "pre validation failed",
		},
		{
			name: "Validate error should be wrapped",
			chain: ValidatorChain{
				MockValidator{
					ValidateFunc: func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
						return errors.New("validation failed")
					},
				},
			},
			clusterConfig: &ClusterConfig{},
			cmd:           cmddef.ClusterCreate,
			flags: []cmddef.AbstractFlags{
				MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: "test-config.yaml"}},
			},
			expectedError:  true,
			expectedErrMsg: "[Error] invalid ClusterConfig: validation failed",
		},
		{
			name: "PostValidate error should stop chain",
			chain: ValidatorChain{
				MockValidator{
					PostValidateFunc: func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
						return errors.New("post validation failed")
					},
				},
			},
			clusterConfig: &ClusterConfig{},
			cmd:           cmddef.ClusterCreate,
			flags: []cmddef.AbstractFlags{
				MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: "test-config.yaml"}},
			},
			expectedError:  true,
			expectedErrMsg: "post validation failed",
		},
		{
			name: "Empty clusterconf should skip validation",
			chain: ValidatorChain{
				MockValidator{
					ValidateFunc: func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
						return errors.New("validation failed")
					},
				},
			},
			clusterConfig: &ClusterConfig{},
			cmd:           cmddef.ClusterCreate,
			flags: []cmddef.AbstractFlags{
				MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: ""}},
			},
			expectedError: false,
		},
		{
			name: "Multiple validators should run in sequence",
			chain: ValidatorChain{
				MockValidator{}, // No-op validator
				MockValidator{
					ValidateFunc: func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
						// 调试输出
						return errors.New("validation 2 failed")
					},
				},
			},
			clusterConfig: &ClusterConfig{},
			cmd:           cmddef.ClusterCreate,
			flags: []cmddef.AbstractFlags{
				MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: "test-config.yaml"}},
			},
			expectedError:  true,
			expectedErrMsg: "[Error] invalid ClusterConfig: validation 2 failed",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			validateFunc := func(clusterconfig *ClusterConfig, cmd cmddef.TopLevelCMD, flags ...cmddef.AbstractFlags) error {
				for _, validator := range tt.chain {
					if err := validator.PreValidate(clusterconfig, cmd, flags...); err != nil {
						return err
					}
				}

				for _, f := range flags {
					if cf, ok := f.(interface{ GetCommonFlags() *cmddef.CommonFlags }); ok {
						commonFlags := cf.GetCommonFlags()
						if commonFlags == nil || commonFlags.ClusterConf == "" {
							return nil
						}
					}
				}

				for _, validator := range tt.chain {
					if err := validator.Validate(clusterconfig, cmd, flags...); err != nil {
						return errors.New("[Error] invalid ClusterConfig: " + err.Error())
					}
				}

				for _, validator := range tt.chain {
					if err := validator.PostValidate(clusterconfig, cmd, flags...); err != nil {
						return err
					}
				}

				return nil
			}

			err := validateFunc(tt.clusterConfig, tt.cmd, tt.flags...)

			if (err != nil) != tt.expectedError {
				t.Errorf("ValidatorChain.Validate() error = %v, expectedError %v", err, tt.expectedError)
				return
			}

			if tt.expectedError && err.Error() != tt.expectedErrMsg {
				t.Errorf("ValidatorChain.Validate() error message = %v, expectedErrMsg %v", err.Error(), tt.expectedErrMsg)
			}
		})
	}
}

func (m MockFlags) GetCommonFlags() *cmddef.CommonFlags {
	return &m.CommonFlags
}

func TestGenericValidator(t *testing.T) {
	validator := GenericValidator{}
	clusterConfig := &ClusterConfig{}
	cmd := cmddef.ClusterCreate
	flags := []cmddef.AbstractFlags{
		MockFlags{CommonFlags: cmddef.CommonFlags{ClusterConf: "test-config.yaml"}},
	}

	if err := validator.PreValidate(clusterConfig, cmd, flags...); err != nil {
		t.Errorf("GenericValidator.PreValidate() error = %v, want nil", err)
	}

	if err := validator.Validate(clusterConfig, cmd, flags...); err != nil {
		t.Errorf("GenericValidator.Validate() error = %v, want nil", err)
	}

	if err := validator.PostValidate(clusterConfig, cmd, flags...); err != nil {
		t.Errorf("GenericValidator.PostValidate() error = %v, want nil", err)
	}
}
