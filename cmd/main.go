package main

import (
	"axe-cr/core/compile"
	"axe-cr/core/config"
	"axe-cr/core/execute"
	"axe-cr/core/project"
	"axe-cr/core/verify"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// Output represents a unified JSON output structure for all commands.
type Output struct {
	Status  string      `json:"status"`
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}

func writeOutput(w io.Writer, status, message string, data interface{}) error {
	if err := json.NewEncoder(w).Encode(Output{
		Status:  status,
		Message: message,
		Data:    data,
	}); err != nil {
		return fmt.Errorf("write JSON output: %w", err)
	}
	return nil
}

func main() {
	if err := runCLI(os.Args[1:], os.Stdout); err != nil {
		os.Exit(1)
	}
}

func runCLI(args []string, out io.Writer) error {
	rootCmd := &cobra.Command{
		Use:           "puprivm",
		Short:         "Compile, execute, and verify PuPriVM programs.",
		Long:          "A self-designed VM with execution traces and SP1-backed verification.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	rootCmd.SetArgs(args)
	rootCmd.SetOut(out)
	rootCmd.SetErr(io.Discard)

	rootCmd.AddCommand(compileCmd())
	rootCmd.AddCommand(executeCmd())
	rootCmd.AddCommand(verifyCmd())

	if err := rootCmd.Execute(); err != nil {
		if outputErr := writeOutput(out, "error", err.Error(), nil); outputErr != nil {
			return fmt.Errorf("%w (also failed to encode command error: %v)", err, outputErr)
		}
		return err
	}
	return nil
}

func absolutePath(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	absPath, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve path %q: %w", path, err)
	}
	return absPath, nil
}

func loadSupportedFunctionConfig(functionPath string) (*config.AxeFunctionConfig, error) {
	fcfg, err := config.LoadFunctionConfig(functionPath)
	if err != nil {
		return nil, fmt.Errorf("failed to load function config: %w", err)
	}
	if fcfg.SourceLanguage != "rs" {
		return nil, fmt.Errorf("unsupported source language: %s", fcfg.SourceLanguage)
	}
	if fcfg.TargetVerify != "sp1only" {
		return nil, fmt.Errorf("unsupported target verify: %s", fcfg.TargetVerify)
	}
	return fcfg, nil
}

func compileCmd() *cobra.Command {
	var (
		functionPath string
		workDir      string
		vmSource     string
		functionsDir string
	)

	cmd := &cobra.Command{
		Use:   "compile",
		Short: "compile a VM project or standalone SP1 function.",
		Long:  "Compile VM assembly and all SP1 functions in project mode, or one standalone SP1 function.",
		Example: "puprivm compile --vm-source ./project/main.vm --functions-dir ./project/src/functions -w ./compile_workdir\n" +
			"puprivm compile --fnpath ./my_func -w ./compile_workdir",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if vmSource != "" || functionsDir != "" {
				if cmd.Flags().Changed("fnpath") {
					return fmt.Errorf("--fnpath cannot be combined with --vm-source or --functions-dir")
				}
				if vmSource == "" || functionsDir == "" {
					return fmt.Errorf("--vm-source and --functions-dir must be provided together")
				}
				sourcePath, err := absolutePath(vmSource)
				if err != nil {
					return err
				}
				sourceFunctionsDir, err := absolutePath(functionsDir)
				if err != nil {
					return err
				}
				outputDir, err := absolutePath(workDir)
				if err != nil {
					return err
				}
				programPath, err := project.Compile(sourcePath, sourceFunctionsDir, outputDir)
				if err != nil {
					return err
				}
				return writeOutput(cmd.OutOrStdout(), "success", "VM and SP1 functions compiled", map[string]string{
					"program_path": programPath,
				})
			}
			fnPath, err := absolutePath(functionPath)
			if err != nil {
				return err
			}
			outputDir, err := absolutePath(workDir)
			if err != nil {
				return err
			}
			if _, err := loadSupportedFunctionConfig(fnPath); err != nil {
				return err
			}
			if err := compile.Rs2Sp1Target(fnPath, outputDir); err != nil {
				return fmt.Errorf("compile rs to sp1 target failed: %w", err)
			}
			return writeOutput(cmd.OutOrStdout(), "success", "compile successfully!", nil)
		},
	}

	cmd.Flags().StringVar(&functionPath, "fnpath", "./my_func", "path to the function")
	cmd.Flags().StringVarP(&workDir, "wkdir", "w", "./compile_workdir", "path to the workdir to save results")
	cmd.Flags().StringVar(&vmSource, "vm-source", "", "path to the VM assembly source")
	cmd.Flags().StringVar(&functionsDir, "functions-dir", "", "directory containing Rust/SP1 function projects")

	return cmd
}

func executeCmd() *cobra.Command {
	var (
		cwkdir       string
		functionPath string
		inputPath    string
		wkdir        string
		programPath  string
	)

	cmd := &cobra.Command{
		Use:   "execute",
		Short: "execute a VM project or standalone SP1 function.",
		Long:  "Run a compiled VM project and save its trace, or execute one standalone SP1 function.",
		Example: "puprivm execute --program ./compile_workdir --in ./input.json -w ./execute_workdir\n" +
			"puprivm execute --cwkdir ./compile_workdir --fnpath ./my_func -i ./input.bin -w ./execute_workdir",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if programPath != "" {
				if cmd.Flags().Changed("fnpath") || cmd.Flags().Changed("cwkdir") {
					return fmt.Errorf("--program cannot be combined with --fnpath or --cwkdir")
				}
				compiledProgram, err := absolutePath(programPath)
				if err != nil {
					return err
				}
				inputFile, err := absolutePath(inputPath)
				if err != nil {
					return err
				}
				outputDir, err := absolutePath(wkdir)
				if err != nil {
					return err
				}
				result, err := project.Execute(compiledProgram, inputFile, outputDir)
				if err != nil {
					return err
				}
				return writeOutput(cmd.OutOrStdout(), "success", "VM execution completed", map[string]interface{}{
					"trace_path": result.TracePath,
					"vm_steps":   result.Steps,
				})
			}
			fnPath, err := absolutePath(functionPath)
			if err != nil {
				return err
			}
			compileDir, err := absolutePath(cwkdir)
			if err != nil {
				return err
			}
			inputFile, err := absolutePath(inputPath)
			if err != nil {
				return err
			}
			outputDir, err := absolutePath(wkdir)
			if err != nil {
				return err
			}
			fcfg, err := loadSupportedFunctionConfig(fnPath)
			if err != nil {
				return err
			}

			res, err := execute.RsSp1only(compileDir, fcfg.FunctionName, inputFile, fcfg.ProveType, outputDir)
			if err != nil {
				return fmt.Errorf("execute rs sp1 failed: %w", err)
			}
			data := map[string]string{
				"public_values_path": res.PvPath,
				"report_path":        res.RpPath,
				"proof_path":         res.PfPath,
				"vkey_path":          res.VkeyPath,
			}
			return writeOutput(cmd.OutOrStdout(), "success", "execution completed", data)
		},
	}

	cmd.Flags().StringVar(&cwkdir, "cwkdir", "./compile_workdir", "path to the workdir to compile results")
	cmd.Flags().StringVar(&functionPath, "fnpath", "./my_func", "path to the function")
	cmd.Flags().StringVarP(&inputPath, "in", "i", "", "optional path to input file")
	cmd.Flags().StringVarP(&wkdir, "wkdir", "w", "./execute_workdir", "path to the workdir to save results")
	cmd.Flags().StringVar(&programPath, "program", "", "compiled VM project directory or program.json")

	return cmd
}

func verifyCmd() *cobra.Command {
	var (
		cwkdir       string
		ewkdir       string
		functionPath string
		programPath  string
	)

	cmd := &cobra.Command{
		Use:   "verify",
		Short: "verify a VM trace and its SP1 proofs or a standalone SP1 result.",
		Long:  "Replay and verify every reached SP1 call in project mode, or verify one standalone SP1 result.",
		Example: "puprivm verify --program ./compile_workdir --ewkdir ./execute_workdir\n" +
			"puprivm verify --cwkdir ./compile_workdir --ewkdir ./execute_workdir --fnpath ./my_func",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if programPath != "" {
				if cmd.Flags().Changed("fnpath") || cmd.Flags().Changed("cwkdir") {
					return fmt.Errorf("--program cannot be combined with --fnpath or --cwkdir")
				}
				compiledProgram, err := absolutePath(programPath)
				if err != nil {
					return err
				}
				executionDir, err := absolutePath(ewkdir)
				if err != nil {
					return err
				}
				if err := project.Verify(compiledProgram, executionDir); err != nil {
					return err
				}
				return writeOutput(cmd.OutOrStdout(), "success", "VM trace and SP1 proofs verified", nil)
			}
			fnPath, err := absolutePath(functionPath)
			if err != nil {
				return err
			}
			compileDir, err := absolutePath(cwkdir)
			if err != nil {
				return err
			}
			executionDir, err := absolutePath(ewkdir)
			if err != nil {
				return err
			}
			fcfg, err := loadSupportedFunctionConfig(fnPath)
			if err != nil {
				return err
			}
			if err := verify.RsSp1only(compileDir, executionDir, fcfg.FunctionName); err != nil {
				return fmt.Errorf("verify rs sp1 only failed: %w", err)
			}
			return writeOutput(cmd.OutOrStdout(), "success", "verify successful", nil)
		},
	}

	cmd.Flags().StringVar(&cwkdir, "cwkdir", "./compile_workdir", "path to workdir to compile result")
	cmd.Flags().StringVar(&ewkdir, "ewkdir", "./execute_workdir", "path to workdir to execute result")
	cmd.Flags().StringVar(&functionPath, "fnpath", "./my_func", "path to the function")
	cmd.Flags().StringVar(&programPath, "program", "", "compiled VM project directory or program.json")

	return cmd
}
