package handlers

import (
	"fmt"
	"strings"

	restate "github.com/restatedev/sdk-go"
)

type DataProcessing struct{}

func (d *DataProcessing) Run(ctx restate.WorkflowContext, input map[string]string) (string, error) {
	// Step 1: Validate input
	validated, err := restate.Run(ctx, func(ctx restate.RunContext) (string, error) {
		if len(input) == 0 {
			return "", fmt.Errorf("input data is empty")
		}
		var keys []string
		for k := range input {
			keys = append(keys, k)
		}
		return fmt.Sprintf("validated %d fields: %s", len(input), strings.Join(keys, ", ")), nil
	})
	if err != nil {
		return "", err
	}

	// Step 2: Transform data
	transformed, err := restate.Run(ctx, func(ctx restate.RunContext) (string, error) {
		var parts []string
		for k, v := range input {
			parts = append(parts, fmt.Sprintf("%s=%s", strings.ToUpper(k), v))
		}
		return strings.Join(parts, "; "), nil
	})
	if err != nil {
		return "", err
	}

	// Step 3: Store result
	result, err := restate.Run(ctx, func(ctx restate.RunContext) (string, error) {
		return fmt.Sprintf("stored: [%s]", transformed), nil
	})
	if err != nil {
		return "", err
	}

	return fmt.Sprintf("workflow completed — %s → %s", validated, result), nil
}
