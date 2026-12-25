package main

import (
	"axe-cr/core/compile"
	"axe-cr/core/config"
	"axe-cr/core/execute"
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
		Use:           "axe",
		Short:         "A toolchain for AXE program.",
		Long:          "A toolchain for the AXE Smart Contract Programming Language.",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	rootCmd.SetArgs(args)
	rootCmd.SetOut(out)
	rootCmd.SetErr(io.Discard)

	rootCmd.AddCommand(compileCmd())
	rootCmd.AddCommand(executeCmd())
	rootCmd.AddCommand(verifyCmd())
	rootCmd.AddCommand(sceCompileCmd())
	rootCmd.AddCommand(sceExecuteCmd())
	rootCmd.AddCommand(sceVerifyCmd())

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
	)

	cmd := &cobra.Command{
		Use:     "compile",
		Short:   "compile your function to executable files.",
		Long:    "compile a supported function to executable files.",
		Example: "axe compile --fnpath ./my_func -w ./workdir",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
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

	return cmd
}

func executeCmd() *cobra.Command {
	var (
		cwkdir       string
		functionPath string
		inputPath    string
		wkdir        string
	)

	cmd := &cobra.Command{
		Use:     "execute",
		Short:   "execute function in local.",
		Long:    "execute function in local, this should be used by worker nodes, or test builder.",
		Example: "axe execute --cwkdir ./compile_workdir --fnpath ./my_func -i ./input.bin -w ./workdir",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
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

	return cmd
}

func verifyCmd() *cobra.Command {
	var (
		cwkdir       string
		ewkdir       string
		functionPath string
	)

	cmd := &cobra.Command{
		Use:     "verify",
		Short:   "verify function execute result.",
		Long:    "verify function execute result, this should be used by verify nodes, or caller.",
		Example: "axe verify --cwkdir ./compile_workdir --ewkdir ./execute_workdir --fnpath ./my_func",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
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

	return cmd
}

func sceCompileCmd() *cobra.Command {
	var (
		programPath string
		wkdir       string
	)

	cmd := &cobra.Command{
		Use:     "compile-sce",
		Short:   "compile supported functions in an SCE program.",
		Long:    "compile the supported functions in an SCE program; entry compilation is not implemented.",
		Example: "axe compile-sce -p ./my_program -w ./sce_compile_workdir",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			projectDir, err := absolutePath(programPath)
			if err != nil {
				return err
			}
			outputDir, err := absolutePath(wkdir)
			if err != nil {
				return err
			}
			if err := compile.SceFunctions(projectDir, outputDir); err != nil {
				return fmt.Errorf("failed to compile inside functions: %w", err)
			}
			return writeOutput(cmd.OutOrStdout(), "success", "compile successfully!", nil)
		},
	}

	cmd.Flags().StringVarP(&programPath, "path", "p", "./my_program", "path to your sce program")
	cmd.Flags().StringVarP(&wkdir, "wkdir", "w", "./sce_compile_workdir", "path to workdir to save compile result")

	return cmd
}

func sceExecuteCmd() *cobra.Command {
	return &cobra.Command{
		Use:     "execute-sce",
		Short:   "execute the whole sce program.",
		Long:    "execute the whole sce program; this workflow is not implemented yet.",
		Example: "axe execute-sce",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("execute-sce is not implemented")
		},
	}
}

func sceVerifyCmd() *cobra.Command {
	var (
		programPath  string
		programName  string
		targetVerify string
	)

	cmd := &cobra.Command{
		Use:     "verify-sce",
		Short:   "verify the whole sce program.",
		Long:    "verify the whole sce program; this workflow is not implemented yet.",
		Example: "axe verify-sce",
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return fmt.Errorf("verify-sce is not implemented")
		},
	}

	cmd.Flags().StringVarP(&programPath, "path", "p", "", "path to your sce program")
	cmd.Flags().StringVarP(&programName, "name", "n", "", "your program name")
	cmd.Flags().StringVar(&targetVerify, "targetvrf", "", "target platform for verification")

	return cmd
}
