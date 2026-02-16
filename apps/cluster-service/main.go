package main

import (
	"context"
	"log"

	"example.com/cluster-service/handlers"
	restate "github.com/restatedev/sdk-go"
	"github.com/restatedev/sdk-go/server"
)

func main() {
	rs := server.NewRestate().
		Bind(restate.Reflect(&handlers.Greeter{})).
		Bind(restate.Reflect(&handlers.Counter{})).
		Bind(restate.Reflect(&handlers.DataProcessing{}))

	if err := rs.Start(context.Background(), ":9080"); err != nil {
		log.Fatalf("failed to start restate server: %v", err)
	}
}
