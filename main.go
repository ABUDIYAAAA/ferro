package main

import (
	"flag"
	"log"

	"github.com/ABUDIYAAAA/ferro/internal/config"
	"github.com/ABUDIYAAAA/ferro/internal/server"
)

func setupFlags() *config.Config {
	newConfig := config.NewConfig()
	flag.StringVar(&newConfig.Host, "host", "0.0.0.0", "host for the dice server")
	flag.IntVar(&newConfig.Port, "port", 7379, "port for the dice server")
	flag.Parse()

	return newConfig
}

func main() {
	config := setupFlags()
	log.Println("Starting ferro....")
	server.StartServer(config)
}
