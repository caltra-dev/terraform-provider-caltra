// Command release is the typed release resolver used by GitHub Actions.
//
//	release pr --base SHA --head SHA --body-file FILE
//	release push --before SHA --after SHA
//	release dispatch --head SHA --mode fast|full
//
// It prints the result as step outputs and appends them to $GITHUB_OUTPUT.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/caltra-dev/terraform-provider-caltra/internal/release"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "::error title=Release-Mode::%v\n", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: release pr|push|dispatch [flags]")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	base := flags.String("base", "", "pull request base commit")
	head := flags.String("head", "", "candidate commit")
	bodyFile := flags.String("body-file", "", "file holding the pull request description")
	before := flags.String("before", "", "commit before the push")
	after := flags.String("after", "", "commit after the push")
	mode := flags.String("mode", "", "manual release mode")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	git := release.Git{Dir: "."}
	var result release.Result
	var err error
	switch args[0] {
	case "pr":
		body, readErr := os.ReadFile(*bodyFile)
		if readErr != nil {
			return readErr
		}
		result, err = git.PullRequest(*base, *head, string(body))
	case "push":
		result, err = git.Push(*before, *after)
	case "dispatch":
		result, err = git.Dispatch(*head, *mode)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
	if err != nil {
		return err
	}
	out := result.Outputs()
	fmt.Print(out)
	if path := os.Getenv("GITHUB_OUTPUT"); path != "" {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY|os.O_CREATE, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.WriteString(out)
		return err
	}
	return nil
}
