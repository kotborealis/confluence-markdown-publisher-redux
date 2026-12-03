package main

import (
	"encoding/json"
	"os"

	"obsidian-publish-confluence/internal/convert"
)

type attachment struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

type result struct {
	Body        string       `json:"body"`
	Attachments []attachment `json:"attachments"`
}

func main() {
	if len(os.Args) != 2 {
		os.Exit(2)
	}

	converted, err := convert.Convert(os.Args[1])
	if err != nil {
		// Avoid printing errors: paths or other sensitive values must not escape.
		os.Exit(1)
	}

	output := result{Body: converted.Body}
	for _, item := range converted.Attachments {
		output.Attachments = append(output.Attachments, attachment{
			Name: item.Name,
			Data: item.Data,
		})
	}
	if err := json.NewEncoder(os.Stdout).Encode(output); err != nil {
		os.Exit(1)
	}
}
