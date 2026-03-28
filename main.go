package main

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/neovim/go-client/nvim"
)

func main() {
	server := mcp.NewServer(
		&mcp.Implementation{
			Name:    "nvim-mcp",
			Version: "0.1.0",
		},
		nil,
	)

	var client NvimClient

	getClient := func() NvimClient {
		if client != nil {
			return client
		}
		cwd, err := os.Getwd()
		if err != nil {
			log.Printf("error getting cwd: %v", err)
			return nil
		}
		socket, err := discoverSocket(cwd)
		if err != nil {
			log.Printf("error discovering nvim: %v", err)
			return nil
		}
		v, err := nvim.Dial(socket)
		if err != nil {
			log.Printf("error connecting to nvim at %s: %v", socket, err)
			return nil
		}
		client = NewNvimClient(v)
		return client
	}

	registerTools(server, getClient)
	registerResources(server, getClient)

	if err := server.Run(context.Background(), &mcp.StdioTransport{}); err != nil {
		fmt.Fprintf(os.Stderr, "server error: %v\n", err)
		os.Exit(1)
	}
}
