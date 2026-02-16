package handlers

import (
	"fmt"
	"time"

	restate "github.com/restatedev/sdk-go"
)

type Greeter struct{}

func (g *Greeter) Greet(ctx restate.Context, name string) (string, error) {
	timestamp, err := restate.Run(ctx, func(ctx restate.RunContext) (string, error) {
		return time.Now().Format(time.RFC3339), nil
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("Hello, %s! Greeting generated at %s", name, timestamp), nil
}
