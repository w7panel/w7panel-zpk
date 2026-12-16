package main

import (
	"os"
	"os/exec"
	"testing"
)

func TestCLIExitStatus(t *testing.T) {
	for _, test := range []struct {
		name string
		arg  string
		code int
	}{
		{name: "help", arg: "--help", code: 0},
		{name: "missing manifest", arg: "missing-manifest", code: 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			command := exec.Command(os.Args[0], "-test.run=^TestCLIProcess$")
			command.Dir = t.TempDir()
			command.Env = append(os.Environ(), "ZPK_TEST_CLI_ARG="+test.arg)
			output, err := command.CombinedOutput()
			code := 0
			if err != nil {
				exit, ok := err.(*exec.ExitError)
				if !ok {
					t.Fatal(err)
				}
				code = exit.ExitCode()
			}
			if code != test.code {
				t.Fatalf("exit code = %d, want %d: %s", code, test.code, output)
			}
		})
	}
}

func TestCLIProcess(t *testing.T) {
	argument := os.Getenv("ZPK_TEST_CLI_ARG")
	if argument == "" {
		return
	}
	os.Args = []string{"zpk", argument}
	if argument == "missing-manifest" {
		os.Args = []string{"zpk", "app", "update", "manifest", "--app=w7-zpkdocument", "--patch={}"}
	}
	main()
}
