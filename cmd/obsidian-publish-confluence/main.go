package main

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"

	"obsidian-publish-confluence/internal/publish"
)

func main() { os.Exit(run(os.Args[1:])) }

func flagsBeforeArguments(args []string) []string {
	var flags, positional []string
	valueFlags := map[string]bool{
		"-title": true, "--title": true,
		"-page-url": true, "--page-url": true,
		"-space": true, "--space": true,
		"-parent-id": true, "--parent-id": true,
		"-base-url": true, "--base-url": true,
		"-auth-mode": true, "--auth-mode": true,
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			positional = append(positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			positional = append(positional, arg)
			continue
		}
		flags = append(flags, arg)
		name, _, hasValue := strings.Cut(arg, "=")
		if valueFlags[name] && !hasValue && i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positional...)
}

func run(args []string) int {
	fs := flag.NewFlagSet("obsidian-publish-confluence", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fs.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: obsidian-publish-confluence [options] file")
		fmt.Fprintln(os.Stderr, "Publish Obsidian Markdown to Confluence")
		fs.PrintDefaults()
	}
	title := fs.String("title", "", "Page title")
	pageURL := fs.String("page-url", "", "Existing Confluence page URL")
	space := fs.String("space", "", "Confluence space key")
	parent := fs.String("parent-id", "", "Parent page ID")
	base := fs.String("base-url", "", "Confluence base URL")
	authMode := fs.String("auth-mode", "", "Authentication mode: auto, sspi, ccache, basic, or pat")
	dry := fs.Bool("dry-run", false, "Convert and show actions without publishing")
	if err := fs.Parse(flagsBeforeArguments(args)); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "ERROR: the following arguments are required: file")
		return 1
	}
	cfg := publish.ConfigFromEnv()
	authModeSet := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "auth-mode" {
			authModeSet = true
		}
	})
	if authModeSet {
		if *authMode == "" {
			fmt.Fprintln(os.Stderr, `ERROR: Invalid auth mode "": expected auto, sspi, ccache, basic, or pat`)
			return 1
		}
		cfg.AuthMode = *authMode
	}
	if *space != "" {
		cfg.Space = *space
	}
	if *parent != "" {
		cfg.ParentID = *parent
	}
	if *base != "" {
		cfg.BaseURL = *base
	}
	p := publish.New(cfg)
	result, err := p.Publish(fs.Arg(0), *title, *pageURL, *dry)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ERROR:", err)
		return 1
	}
	fmt.Println()
	if *dry {
		fmt.Println("Done: dry run")
	} else {
		fmt.Println("Done:", result)
	}
	return 0
}
