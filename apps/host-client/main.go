package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/restatedev/sdk-go/encoding"
	"github.com/restatedev/sdk-go/ingress"
)

func main() {
	baseURL := "http://localhost:8080"
	if u := os.Getenv("RESTATE_INGRESS_URL"); u != "" {
		baseURL = u
	}

	client := ingress.NewClient(baseURL)
	ctx := context.Background()

	// 1. Call Greeter/Greet service
	fmt.Println("=== Calling Greeter/Greet ===")
	greeter := ingress.Service[string, string](client, "Greeter", "Greet")
	greeting, err := greeter.Request(ctx, "Restate Developer")
	if err != nil {
		log.Printf("ERROR calling Greeter/Greet: %v", err)
	} else {
		fmt.Printf("Greeting: %s\n", greeting)
	}

	// 2. Call Counter/my-counter/Add virtual object
	fmt.Println("\n=== Calling Counter/my-counter/Add ===")
	counter := ingress.Object[int64, int64](client, "Counter", "my-counter", "Add")
	count, err := counter.Request(ctx, int64(1))
	if err != nil {
		log.Printf("ERROR calling Counter/Add: %v", err)
	} else {
		fmt.Printf("Counter value: %d\n", count)
	}

	// 3. Call Counter/my-counter/Get
	fmt.Println("\n=== Calling Counter/my-counter/Get ===")
	counterGet := ingress.Object[encoding.Void, int64](client, "Counter", "my-counter", "Get")
	currentCount, err := counterGet.Request(ctx, encoding.Void{})
	if err != nil {
		log.Printf("ERROR calling Counter/Get: %v", err)
	} else {
		fmt.Printf("Current counter value: %d\n", currentCount)
	}

	// 4. Start DataProcessing workflow with unique ID
	jobID := fmt.Sprintf("job-%d", time.Now().UnixMilli())
	fmt.Printf("\n=== Starting DataProcessing/%s/Run workflow ===\n", jobID)
	workflow := ingress.Workflow[map[string]string, string](client, "DataProcessing", jobID, "Run")
	result, err := workflow.Request(ctx, map[string]string{
		"source": "sensor-data",
		"format": "json",
		"action": "aggregate",
	})
	if err != nil {
		log.Printf("ERROR running DataProcessing workflow: %v", err)
	} else {
		fmt.Printf("Workflow result: %s\n", result)
	}

	fmt.Println("\n=== All calls completed ===")
}
