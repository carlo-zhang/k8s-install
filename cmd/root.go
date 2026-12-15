/*
Copyright © 2022 Kubernetes
*/
package cmd

import (
	"bufio"
	"fmt"
	"k8s-install/pkg/cmddef"
	clusterconfig "k8s-install/pkg/config"
	"k8s-install/pkg/feature"
	"k8s-install/pkg/provision"
	"k8s-install/pkg/scripts"
	"k8s-install/pkg/utils"
	"k8s-install/pkg/version"
	"os"
	"os/signal"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"github.com/spf13/cobra"
)

// Parameter Variables
var (
	provisioner        *provision.Provisioner
	globalArgs         *cmddef.GlobalFlags
	commonArgs         *cmddef.CommonFlags
	installAppArgs     *cmddef.InstallAppFlags
	rollbackAppArgs    *cmddef.RollbackAppFlags
	resetArgs          *cmddef.ClusterResetFlags
	importArtifactArgs *cmddef.ImportArtifactFlags
	importAddonArgs    *cmddef.ImportAddonFlags
	genConfArgs        *clusterconfig.GenConfFlags
)

// ////////////////////////////////////
// rootCmd represents the base command when called without any subcommands
var rootCmd = &cobra.Command{
	Use:   "k8s-install",
	Short: "Install a Kubernetes cluster",
	Long:  "An independent installer for provisioning and validating Kubernetes clusters.",
	//Run: func(cmd *cobra.Command, args []string) {
	//	fmt.Println("action is required. please refer to help document by -h")
	//},
}

// ////////////////////////////////////
var clusterCreateCmd = &cobra.Command{
	Use:   string(cmddef.ClusterCreate),
	Short: "Provision and validate a Kubernetes cluster",
	Long:  "Run only installer steps 1-6. K8s, middleware and infrastructure add-ons are not installed.",
	Run: func(cmd *cobra.Command, args []string) {
		if ShowFeatureGatesHanler(commonArgs.ShowFeatureGates) {
			return
		}
		StepSequenceHandler()
		err := provisioner.Install(cmddef.ClusterCreate, globalArgs, commonArgs, installAppArgs, importArtifactArgs, importAddonArgs)
		if err != nil {
			if globalArgs.IsDebug {
				panic(err)
			} else {
				os.Stderr.WriteString("[Error]:" + err.Error() + "\n")
			}
			os.Exit(1)
		}
	},
}

// ////////////////////////////////////
var clusterResetCmd = &cobra.Command{
	Use:   string(cmddef.ClusterReset),
	Short: "Reset a Kubernetes cluster",
	Long:  "Reset the machine node of master and worker of Kubernetes 5.0 clusters",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Println("[Warn] cluster-reset command will reset the machine node of master and work.")
		fmt.Println("[Warn] Input YES/NO to confirm or quit. Are you sure? Please be careful.")
		reader := bufio.NewReader(os.Stdin)
		confirmText, _ := reader.ReadBytes('\n')
		if strings.ToLower(strings.TrimSpace(string(confirmText))) != "yes" {
			os.Exit(0)
		}

		globalArgs.StepSequence = "6" // for runKubeanOps
		if resetArgs.KindOnly {
			globalArgs.StepSequence = "1" // for kind destroy
		}
		err := provisioner.Install(cmddef.ClusterReset, globalArgs, commonArgs, installAppArgs, importArtifactArgs, importAddonArgs)
		if err != nil {
			if globalArgs.IsDebug {
				panic(err)
			} else {
				os.Stderr.WriteString("[Error]:" + err.Error() + "\n")
			}
			os.Exit(1)
		}
	},
}

// ////////////////////////////////////
// ////////////////////////////////////
// var renderConfigCmd = &cobra.Command{
// 	Use:   "render config yaml",
// 	Short: "render config yaml in web UI, to help generate clusterconfig.yaml",
// 	Long:  "",
// 	Run: func(cmd *cobra.Command, args []string) {
// 		err := provisioner.RenderConfig()
// 		if err != nil {
// 			panic(err)
// 		}
// 	},
// }

// ////////////////////////////////////
var generateConfigCmd = &cobra.Command{
	Use:   "generate-config",
	Short: "Generate configuration template to facilitate the filling of clusterconfig.yaml",
	Long:  "",
	Run: func(cmd *cobra.Command, args []string) {
		err := clusterconfig.GenerateClusterConfig(genConfArgs)
		if err != nil {
			if globalArgs.IsDebug {
				panic(err)
			} else {
				os.Stderr.WriteString("[Error]:" + err.Error() + "\n")
			}
			os.Exit(1)
		}

	},
}

// ////////////////////////////////////
var importArtifactCmd = &cobra.Command{
	Use:   "import-artifact",
	Short: "Import the artifacts needed for deployment in air-gap scenarios",
	Long:  "",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		type item struct{ flag, path string }
		var batch []item
		for _, flag := range []string{"offline-path", "iso-path", "os-pkgs-path"} {
			paths, err := cmd.Flags().GetStringArray(flag)
			if err != nil {
				return err
			}
			for _, path := range paths {
				info, err := os.Stat(path)
				if err != nil {
					return fmt.Errorf("--%s: %w", flag, err)
				}
				if (flag == "offline-path" && !info.IsDir()) ||
					(flag != "offline-path" && (!info.Mode().IsRegular() || info.Size() == 0)) {
					return fmt.Errorf("--%s: invalid input %q (offline bundles must be extracted directories)", flag, path)
				}
				batch = append(batch, item{flag, path})
			}
		}
		if len(batch) == 0 {
			return fmt.Errorf("provide at least one --offline-path, --iso-path or --os-pkgs-path")
		}
		for i, entry := range batch {
			job := *importArtifactArgs
			job.OfflinePath, job.ISOPath, job.OSPkgsPath = "", "", ""
			flags := *globalArgs
			flags.StepSequence = "3"
			switch entry.flag {
			case "offline-path":
				job.OfflinePath = entry.path
				flags.StepSequence = "3,4,5"
			case "iso-path":
				job.ISOPath = entry.path
			case "os-pkgs-path":
				job.OSPkgsPath = entry.path
			}
			if err := provisioner.Install(cmddef.ImportArtifact, &flags, commonArgs, installAppArgs, &job, importAddonArgs); err != nil {
				return fmt.Errorf("import %q failed after %d/%d successful items: %w", entry.path, i, len(batch), err)
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Imported %d/%d: %s\n", i+1, len(batch), entry.path)
		}
		return nil
	},
}

// ////////////////////////////////////
// ////////////////////////////////////
var printStepCmd = &cobra.Command{
	Use:   "print-steps",
	Short: "print steps sequence(debug purpose)",
	Long:  "Print steps",
	Run: func(cmd *cobra.Command, args []string) {
		provisioner.PrintSteps()
	},
}

// ////////////////////////////////////
var createKeyPairCmd = &cobra.Command{
	Use:   "create-keypair",
	Short: "Create keypair",
	Long:  "Create keypair",
	Run: func(cmd *cobra.Command, args []string) {
		_, publicKeyPath, err := utils.GenerateRSAKeyPairFiles(scripts.K8S_KEY_DIR)
		if err != nil {
			fmt.Println(err.Error())
			os.Exit(1)
		}
		publicKey, err := os.ReadFile(publicKeyPath)
		if err != nil {
			fmt.Println(err.Error())
			os.Exit(1)
		}
		fmt.Printf("Public key:\n%s", publicKey)
	},
}

// ////////////////////////////////////
var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "Print version",
	Long:  "Print version",
	Run: func(cmd *cobra.Command, args []string) {
		fmt.Printf("%s", version.InstallerVersion)
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
// This is called by main.main(). It only needs to happen once to the rootCmd.
func Execute() {
	err := rootCmd.Execute()
	if err != nil {
		os.Exit(1)
	}
}

func init() {
	var err error
	provisioner, err = provision.NewProvisioner()
	if err != nil {
		panic(err)
	}
	globalArgs = &cmddef.GlobalFlags{}
	commonArgs = &cmddef.CommonFlags{}
	installAppArgs = &cmddef.InstallAppFlags{}
	rollbackAppArgs = &cmddef.RollbackAppFlags{}
	resetArgs = &cmddef.ClusterResetFlags{}
	genConfArgs = &clusterconfig.GenConfFlags{}
	importArtifactArgs = &cmddef.ImportArtifactFlags{}
	importAddonArgs = &cmddef.ImportAddonFlags{}

	rootCmd.AddCommand(clusterCreateCmd)
	rootCmd.AddCommand(clusterResetCmd)
	rootCmd.AddCommand(printStepCmd)
	rootCmd.AddCommand(generateConfigCmd)
	rootCmd.AddCommand(importArtifactCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(createKeyPairCmd)

	rootCmd.PersistentFlags().StringVarP(&globalArgs.LogPath, "logfile", "l", cmddef.DefaultLogPath, "The installation log to be dump")
	rootCmd.PersistentFlags().StringVarP(&globalArgs.CustomShellPath, "customized-script", "s", "", "(Optional)Your override script path")
	rootCmd.PersistentFlags().StringVarP(&globalArgs.TinderHostIP, "tinder-host-ip", "t", "", "(Optional)The desired host IP on tinder node if it is not on default route.")
	rootCmd.PersistentFlags().StringVarP(&globalArgs.StepSequence, "steps", "j", "1+", "Optional step range within 1-6 (examples: 2+, 1,2,4, 3)")
	rootCmd.PersistentFlags().BoolVarP(&globalArgs.IsDebug, "debug", "d", false, "Enable debug output")
	rootCmd.PersistentFlags().BoolVarP(&globalArgs.IsMiniReplicas, "minimized-replicas", "z", false, "Minimize bootstrap service replicas for small environments.")

	for _, c := range []*cobra.Command{clusterCreateCmd, importArtifactCmd, clusterResetCmd} {
		c.Flags().StringVarP(&commonArgs.ClusterConf, "clusterConfig", "c", "", "The cluster config file")
		c.Flags().BoolVarP(&commonArgs.IsDryRun, "dry-run", "y", false, "Dump installer scripts only")
		c.Flags().BoolVar(&commonArgs.IsSerial, "serial", false, "Disable concurrent run")
		c.Flags().IntVar(&commonArgs.MaxTasks, "max-tasks", 4, "Controls the maximum number of concurrent tasks. Must be positive number.")
		c.Flags().BoolVar(&commonArgs.ShowFeatureGates, "show-feature-gates", false, "Show feature gates")
	}

	clusterCreateCmd.Flags().BoolVar(&commonArgs.IsMultiArch, "multi-arch", false, "Whether to use the multi-arch image import mode.")
	clusterCreateCmd.Flags().BoolVar(&commonArgs.UseOriginalRepo, "use-original-repo", true, "Use upstream resource addresses (images and files).")
	clusterCreateCmd.Flags().BoolVar(&commonArgs.UpdateGlobalKubeconf, "update-global-kubeconf", false, "Whether to fetch and update the global cluster kubeconfig file immediately.")
	clusterCreateCmd.Flags().BoolVar(&commonArgs.UpdateKindCerts, "update-kind-certs", false, "Whether to update the kind cluster certs immediately.")

	for _, c := range []*cobra.Command{clusterCreateCmd} {
		c.Flags().StringVarP(&commonArgs.UpgradeSequence, "upgrade", "u", "", "Choose the component which you want to upgrade, for example  tinder,cluster,infrastructure,hwameistor,middleware,gproduct,addon .")
	}

	for _, c := range []*cobra.Command{clusterCreateCmd} {
		if err := c.MarkFlagRequired("clusterConfig"); err != nil {
			panic(fmt.Sprintf("Failed to mark flag required: %v", err))
		}
	}

	generateConfigCmd.Flags().StringVar((*string)(unsafe.Pointer(&genConfArgs.InstallMode)), "install-mode", string(cmddef.ClusterCreate), "Installation mode; only cluster-create is supported.")
	generateConfigCmd.Flags().StringVar(&genConfArgs.AccessType, "access-type", "builtin", "Resource access type; only builtin is supported.")
	generateConfigCmd.Flags().Int16Var(&genConfArgs.MasterCount, "master", 0, "number of master node (only cluster-create mode)")
	generateConfigCmd.Flags().Int16Var(&genConfArgs.WorkerCount, "worker", 0, "number of worker node (only cluster-create mode)")
	generateConfigCmd.Flags().StringVarP(&genConfArgs.OutputPath, "output", "o", "", "the path to generating cluster config")

	importArtifactCmd.Flags().StringArray("offline-path", nil, "Extracted offline bundle directory (repeatable)")
	importArtifactCmd.Flags().StringArray("iso-path", nil, "OS ISO file (repeatable)")
	importArtifactCmd.Flags().StringArray("os-pkgs-path", nil, "Kubean OS package file (repeatable)")

	clusterResetCmd.Flags().BoolVar(&resetArgs.KindOnly, "kind-only", false, "Whether to reset kind cluster and cluster data")

	// Cobra also supports local flags, which will only run
	// when this action is called directly.
	//rootCmd.Flags().BoolP("toggle", "t", false, "Help message for toggle")

	// Clean Up
	c := make(chan os.Signal, 1)
	signal.Notify(c, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-c
		fmt.Print(string("\033[0m")) // clean cli color
		time.Sleep(time.Second * 3)
		os.Exit(1)
	}()
}

type StepSequence struct {
	InstallSequence string
	UpgradeSequence string
}

func (s *StepSequence) verifySequence() error {
	if strings.Contains(s.InstallSequence, ",") {
		// 或者 1,2,3,4
		numberRegex := regexp.MustCompile("[0-9]")
		if strings.ReplaceAll(numberRegex.ReplaceAllString(s.InstallSequence, ""), ",", "") != "" {
			return fmt.Errorf("wrong format stepSequence args: %s", s.InstallSequence)
		}
	} else if len(s.InstallSequence) != 0 { // check stepSequence
		// 1 12 12+ 或者 1+
		if !regexp.MustCompile(`\d+[+]?`).Match([]byte(s.InstallSequence)) {
			return fmt.Errorf("wrong format stepSequence arg: %s", s.InstallSequence)
		}
		stepSequenceNum, err := strconv.ParseInt(strings.Trim(s.InstallSequence, "+"), 10, 64)
		if err != nil {
			return err
		}
		if stepSequenceNum <= 0 { // stepSequenceNum should start with at least 1
			return fmt.Errorf("wrong stepSequence arg: %s", s.InstallSequence)
		}
		if int(stepSequenceNum) > len(provision.TotalStepArray) {
			return fmt.Errorf("stepSequence arg: %s out of stepSequence Array. Current Support StepSequence: 1~%d (format such as: 2+;  1,2,4; 3)", s.InstallSequence, len(provision.TotalStepArray))
		}
	}

	if len(s.UpgradeSequence) != 0 {
		// "infrastructure,gproduct" or "1,2,3" or "gproduct,2"
		for _, stepAlias := range strings.Split(s.UpgradeSequence, ",") {
			if _, err := strconv.Atoi(stepAlias); err != nil {
				if _, exist := provision.StepAlias[stepAlias]; !exist {
					return fmt.Errorf("not found stepAlias %s", stepAlias)
				}
			} else {
				// number
				step, err := strconv.Atoi(stepAlias)
				if err != nil {
					return fmt.Errorf("can not parse %s", stepAlias)
				}
				if step > len(provision.TotalStepArray) {
					return fmt.Errorf("can not support step:%d", step)
				}
				if step <= 0 {
					return fmt.Errorf("can not support step:%d", step)
				}
			}
		}
	}
	return nil
}

func (s *StepSequence) processSequence() string {
	if (strings.Contains(strings.Join(os.Args, " "), " -u ") || strings.Contains(strings.Join(os.Args, " "), " -upgrade ")) && s.UpgradeSequence == "" {
		//fix the default value for upgrade action
		s.UpgradeSequence = "gproduct"
	}
	if len(s.UpgradeSequence) == 0 && len(s.InstallSequence) == 0 {
		return ""
	}
	seq := s.InstallSequence
	if len(s.UpgradeSequence) != 0 {
		seq = s.UpgradeSequence
	}
	// "infrastructure,gproduct,1,2,3"
	stepSet := make(map[string]struct{}, 0) // Set , remove the duplication of steps.
	for _, stepAlias := range strings.Split(seq, ",") {
		// Determine if the value is a number
		if _, err := strconv.Atoi(stepAlias); err != nil {
			// not number
			if strings.ContainsAny(stepAlias, "+") {
				// like "1+"
				stepAlias = strings.Trim(stepAlias, "+")
				step, _ := strconv.Atoi(stepAlias)
				for i := step; i <= len(provision.TotalStepArray); i++ {
					stepSet[strconv.Itoa(i)] = struct{}{}
				}
				continue
			}
			for _, step := range provision.StepAlias[stepAlias] {
				stepSet[strconv.Itoa(step)] = struct{}{}
			}
		} else {
			// number
			stepSet[stepAlias] = struct{}{}
		}
	}
	steps := make([]string, 0)
	for step := range stepSet {
		steps = append(steps, step)
	}
	sort.Slice(steps, func(i, j int) bool {
		iValue, _ := strconv.Atoi(steps[i])
		jValue, _ := strconv.Atoi(steps[j])
		return iValue < jValue
	})
	return strings.Join(steps, ",")
}

func StepSequenceHandler() {
	sequence := &StepSequence{
		InstallSequence: globalArgs.StepSequence,
		UpgradeSequence: commonArgs.UpgradeSequence,
	}
	if err := sequence.verifySequence(); err != nil {
		fmt.Println(err.Error())
		os.Exit(1)
	}
	if processedUpgradeSequence := sequence.processSequence(); processedUpgradeSequence != "" {
		globalArgs.StepSequence = processedUpgradeSequence // the args of '-u' overrides the args of '-j'
	}
}

func ShowFeatureGatesHanler(showFeatureGates bool) bool {
	if showFeatureGates {
		os.Stdout.WriteString(feature.PrettyPrint() + feature.Hints())
	}
	return showFeatureGates
}
